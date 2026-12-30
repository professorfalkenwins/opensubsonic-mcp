package subsonic

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func okJSON(payload string) string {
	if payload == "" {
		return `{"subsonic-response":{"status":"ok","version":"1.16.1","type":"navidrome","serverVersion":"0.55.0","openSubsonic":true}}`
	}
	return `{"subsonic-response":{"status":"ok","version":"1.16.1","type":"navidrome","serverVersion":"0.55.0","openSubsonic":true,` + payload + `}}`
}

func extJSON(exts string) string {
	if exts == "" {
		return okJSON("")
	}
	return okJSON(`"openSubsonicExtensions":` + exts)
}

type repeatingReader struct {
	data []byte
	pos  int
}

func (r *repeatingReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = r.data[r.pos%len(r.data)]
		r.pos++
	}
	return len(p), nil
}

func newTestClient(t *testing.T, opts Options) *Client {
	t.Helper()
	if opts.SaltReader == nil {
		opts.SaltReader = &repeatingReader{data: []byte{1, 2, 3, 4, 5, 6, 7, 8}}
	}
	if opts.Sleep == nil {
		opts.Sleep = func(context.Context, time.Duration) error { return nil }
	}
	if opts.RandFloat == nil {
		opts.RandFloat = func() float64 { return 0.5 } // zero jitter delta
	}
	c, err := NewClient(opts)
	if err != nil {
		t.Fatalf("NewClient() unexpected error: %v", err)
	}
	return c
}

func TestAuthModesAndSubpath(t *testing.T) {
	t.Run("salted MD5 with subpath and fixed 8-byte hex salt", func(t *testing.T) {
		var gotPath string
		var gotQ url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[]`))
				return
			}
			gotPath = r.URL.Path
			gotQ = r.URL.Query()
			_, _ = io.WriteString(w, okJSON(""))
		}))
		defer srv.Close()

		saltBytes := []byte{0xde, 0xad, 0xbe, 0xef, 0x01, 0x02, 0x03, 0x04}
		wantSalt := hex.EncodeToString(saltBytes)
		sum := md5.Sum([]byte("s3cr3t-pw" + wantSalt))
		wantToken := hex.EncodeToString(sum[:])

		c := newTestClient(t, Options{
			BaseURL:    srv.URL + "/music",
			Username:   "alice",
			Password:   "s3cr3t-pw",
			SaltReader: bytes.NewReader(saltBytes),
		})
		if err := c.Ping(context.Background()); err != nil {
			t.Fatalf("Ping() unexpected error: %v", err)
		}
		if gotPath != "/music/rest/ping" {
			t.Fatalf("path = %q, want /music/rest/ping", gotPath)
		}
		if gotQ.Get("v") != "1.16.1" || gotQ.Get("c") != "opensubsonic-mcp" || gotQ.Get("f") != "json" {
			t.Fatalf("common params = %v", gotQ)
		}
		if gotQ.Get("u") != "alice" || gotQ.Get("s") != wantSalt || len(wantSalt) != 16 || gotQ.Get("t") != wantToken {
			t.Fatalf("auth params = %v, want u=alice s=%s t=%s", gotQ, wantSalt, wantToken)
		}
		if gotQ.Has("apiKey") || gotQ.Has("p") {
			t.Fatalf("unexpected apiKey or p in %v", gotQ)
		}
	})

	t.Run("apiKey omits u, s, t", func(t *testing.T) {
		var gotQ url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				if r.URL.Query().Has("apiKey") || r.URL.Query().Has("u") {
					t.Errorf("probe must be unauthenticated, got %v", r.URL.Query())
				}
				_, _ = io.WriteString(w, extJSON(`[{"name":"apiKeyAuthentication","versions":[1]}]`))
				return
			}
			gotQ = r.URL.Query()
			_, _ = io.WriteString(w, okJSON(""))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, APIKey: "k-123"})
		if err := c.Ping(context.Background()); err != nil {
			t.Fatalf("Ping() unexpected error: %v", err)
		}
		if gotQ.Get("apiKey") != "k-123" {
			t.Fatalf("apiKey = %q, want k-123", gotQ.Get("apiKey"))
		}
		if gotQ.Has("u") || gotQ.Has("s") || gotQ.Has("t") || gotQ.Has("p") {
			t.Fatalf("unexpected MD5/legacy params in %v", gotQ)
		}
	})
}

func TestCheckRedirectRejectedWithoutLocationLeak(t *testing.T) {
	for _, code := range []int{301, 302, 307, 308} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
					w.Header().Set("Location", "https://evil.example/?apiKey=leak-token")
					w.WriteHeader(code)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			c := newTestClient(t, Options{BaseURL: srv.URL, APIKey: "leak-token"})
			err := c.Ping(context.Background())
			if !errors.Is(err, ErrRedirect) {
				t.Fatalf("err = %v, want ErrRedirect", err)
			}
			if !strings.Contains(err.Error(), "OPENSUBSONIC_URL") {
				t.Fatalf("err = %q, want OPENSUBSONIC_URL guidance", err.Error())
			}
			if strings.Contains(err.Error(), "evil.example") || strings.Contains(err.Error(), "leak-token") {
				t.Fatalf("err leaked Location or credential: %q", err.Error())
			}
		})
	}
}

func TestCapabilityProbe(t *testing.T) {
	t.Run("merges duplicate entries and checks version 1", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, extJSON(`[
				{"name":"formPost","versions":[2]},
				{"name":"formPost","versions":[1]},
				{"name":"FORMPOST","versions":[1]},
				{"name":"indexBasedQueue","versions":[1]},
				{"name":"apiKeyAuthentication","versions":[0,2]},
				{"name":"topSongsByArtistId","versions":[1]},
				{"name":"TOPSONGSBYARTISTID","versions":[1]},
				{"name":"sonicSimilarity","versions":[2]},
				{"name":"sonicSimilarity","versions":[1]},
				{"name":"SONICSIMILARITY","versions":[1]}
			]`))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
		caps, err := c.Capabilities(context.Background())
		if err != nil {
			t.Fatalf("Capabilities() error: %v", err)
		}
		if !caps.FormPost || !caps.IndexBasedQueue || caps.APIKeyAuthentication || !caps.TopSongsByArtistID || !caps.SonicSimilarity {
			t.Fatalf("caps = %+v, want FormPost=true IndexBasedQueue=true APIKeyAuthentication=false TopSongsByArtistID=true SonicSimilarity=true", caps)
		}
	})

	t.Run("case sensitivity and non-v1 versions rejected for discovery extensions", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, extJSON(`[
				{"name":"TOPSONGSBYARTISTID","versions":[1]},
				{"name":"topSongsByArtistId","versions":[2]},
				{"name":"SONICSIMILARITY","versions":[1]},
				{"name":"sonicSimilarity","versions":[0,2]}
			]`))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
		caps, err := c.Capabilities(context.Background())
		if err != nil {
			t.Fatalf("Capabilities() error: %v", err)
		}
		if caps.TopSongsByArtistID || caps.SonicSimilarity {
			t.Fatalf("caps = %+v, want TopSongsByArtistID=false SonicSimilarity=false", caps)
		}
	})

	t.Run("empty or omitted extensions caches all false", func(t *testing.T) {
		var probeCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			probeCalls.Add(1)
			_, _ = io.WriteString(w, extJSON(""))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
		for range 2 {
			caps, err := c.Capabilities(context.Background())
			if err != nil {
				t.Fatalf("Capabilities() error: %v", err)
			}
			if caps.FormPost || caps.IndexBasedQueue || caps.APIKeyAuthentication {
				t.Fatalf("caps = %+v, want all false", caps)
			}
		}
		if probeCalls.Load() != 1 {
			t.Fatalf("probeCalls = %d, want 1", probeCalls.Load())
		}
	})

	t.Run("direct GetOpenSubsonicExtensions skips lazy probe and primes cache", func(t *testing.T) {
		var probeCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				probeCalls.Add(1)
				_, _ = io.WriteString(w, extJSON(`[{"name":"formPost","versions":[1]}]`))
				return
			}
			_, _ = io.WriteString(w, okJSON(""))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
		exts, err := c.GetOpenSubsonicExtensions(context.Background())
		if err != nil {
			t.Fatalf("GetOpenSubsonicExtensions() error: %v", err)
		}
		if len(exts) != 1 || exts[0].Name != "formPost" {
			t.Fatalf("exts = %+v", exts)
		}
		if err := c.Ping(context.Background()); err != nil {
			t.Fatalf("Ping() error: %v", err)
		}
		if probeCalls.Load() != 1 {
			t.Fatalf("probeCalls = %d, want 1", probeCalls.Load())
		}
	})

	t.Run("concurrent cold-start probe caching and caller cancellation", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(15 * time.Millisecond)
			_, _ = io.WriteString(w, extJSON(`[{"name":"indexBasedQueue","versions":[1]}]`))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				ctx := context.Background()
				if idx == 0 {
					var cancel context.CancelFunc
					ctx, cancel = context.WithCancel(ctx)
					cancel()
					if _, err := c.Capabilities(ctx); err == nil {
						t.Errorf("cancelled caller unexpectedly succeeded")
					}
					return
				}
				caps, err := c.Capabilities(ctx)
				if err != nil {
					t.Errorf("caller %d Capabilities() error: %v", idx, err)
					return
				}
				if !caps.IndexBasedQueue {
					t.Errorf("caller %d IndexBasedQueue = false, want true", idx)
				}
			}(i)
		}
		wg.Wait()
	})

	probeFailureCases := []struct {
		name      string
		status    int
		body      string
		wantErr   error
		wantCode  int
		wantCalls int
	}{
		{name: "401 proxy auth", status: 401, body: "nope", wantErr: ErrProxyAuth, wantCalls: 1},
		{name: "403 proxy auth", status: 403, body: "nope", wantErr: ErrProxyAuth, wantCalls: 1},
		{name: "404 wrong base URL", status: 404, body: "not found", wantErr: ErrInvalidEndpoint, wantCalls: 1},
		{name: "200 non-JSON", status: 200, body: "<html>hello</html>", wantErr: ErrInvalidEndpoint, wantCalls: 1},
		{name: "200 missing subsonic-response", status: 200, body: `{"foo":"bar"}`, wantErr: ErrInvalidEndpoint, wantCalls: 1},
		{name: "500 no retry no cache", status: 500, body: "boom", wantCalls: 1},
		{name: "status failed APIError", status: 200, body: `{"subsonic-response":{"status":"failed","error":{"code":40,"message":"Wrong username or password"}}}`, wantCode: 40, wantCalls: 1},
	}

	for _, tc := range probeFailureCases {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()

			c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
			err := c.Ping(context.Background())
			if err == nil {
				t.Fatalf("Ping() error = nil, want error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("Ping() err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantCode != 0 {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Code != tc.wantCode {
					t.Fatalf("Ping() err = %v, want APIError code %d", err, tc.wantCode)
				}
			}
			if strings.Contains(err.Error(), "boom") || strings.Contains(err.Error(), "<html>") {
				t.Fatalf("raw body leaked in error: %q", err.Error())
			}
			if int(calls.Load()) != tc.wantCalls {
				t.Fatalf("calls = %d, want %d", calls.Load(), tc.wantCalls)
			}
			// Verify nothing was cached (second call probes again).
			_ = c.Ping(context.Background())
			if int(calls.Load()) != tc.wantCalls*2 {
				t.Fatalf("expected uncached retry probe, total calls = %d", calls.Load())
			}
		})
	}

	t.Run("missing apiKeyAuthentication fails before sending credentials", func(t *testing.T) {
		var sawCreds atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Has("apiKey") {
				sawCreds.Store(true)
			}
			_, _ = io.WriteString(w, extJSON(`[{"name":"formPost","versions":[1]}]`))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, APIKey: "secret-api-key"})
		err := c.Ping(context.Background())
		if !errors.Is(err, ErrAPIKeyUnsupported) {
			t.Fatalf("err = %v, want ErrAPIKeyUnsupported", err)
		}
		if sawCreds.Load() {
			t.Fatalf("apiKey was transmitted despite missing apiKeyAuthentication")
		}
	})
}

func TestFormPostAndGETURLLimit(t *testing.T) {
	t.Run("formPost sends auth and params in POST body and never downgrades", func(t *testing.T) {
		var readMethod, writeMethod string
		var readQuery, writeQuery url.Values
		var readForm, writeForm url.Values
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[{"name":"formPost","versions":[1]}]`))
				return
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "/getSong"):
				readMethod = r.Method
				readQuery = r.URL.Query()
				readForm = r.PostForm
				_, _ = io.WriteString(w, okJSON(`"song":{"id":"s1","title":"Song"}`))
			case strings.HasSuffix(r.URL.Path, "/star"):
				writeMethod = r.Method
				writeQuery = r.URL.Query()
				writeForm = r.PostForm
				w.WriteHeader(http.StatusInternalServerError)
			}
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "alice", Password: "pw"})
		if _, err := c.GetSong(context.Background(), "s1"); err != nil {
			t.Fatalf("GetSong error: %v", err)
		}
		if readMethod != http.MethodPost || len(readQuery) != 0 || readForm.Get("u") != "alice" || readForm.Get("id") != "s1" {
			t.Fatalf("read POST wrong: method=%s query=%v form=%v", readMethod, readQuery, readForm)
		}
		if err := c.Star(context.Background(), StarParams{IDs: []string{"s1", "s2"}}); err == nil {
			t.Fatalf("Star expected error on 500")
		}
		if writeMethod != http.MethodPost || len(writeQuery) != 0 || len(writeForm["id"]) != 2 {
			t.Fatalf("write POST wrong: method=%s query=%v form=%v", writeMethod, writeQuery, writeForm)
		}
	})

	t.Run("non-formPost rejects full GET URL > 2048 bytes before sending", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[]`))
				return
			}
			calls.Add(1)
			_, _ = io.WriteString(w, okJSON(""))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "alice", Password: "pw"})
		ids := make([]string, 60)
		for i := range ids {
			ids[i] = strings.Repeat("a", 36)
		}
		err := c.Star(context.Background(), StarParams{IDs: ids})
		if !errors.Is(err, ErrURLTooLong) {
			t.Fatalf("err = %v, want ErrURLTooLong", err)
		}
		if calls.Load() != 0 {
			t.Fatalf("oversized GET was sent (%d calls)", calls.Load())
		}
	})
}

func TestMaxResponseBytes(t *testing.T) {
	t.Run("counting reader returns ErrResponseTooLarge before decode EOF", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[]`))
				return
			}
			calls.Add(1)
			// Omit Content-Length via chunked flush.
			w.WriteHeader(http.StatusOK)
			fl, _ := w.(http.Flusher)
			_, _ = io.WriteString(w, `{"subsonic-response":{"status":"ok","song":{"id":"1","title":"`+strings.Repeat("x", 500)+`"}}}`)
			if fl != nil {
				fl.Flush()
			}
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p", MaxResponseBytes: 256})
		_, err := c.GetSong(context.Background(), "1")
		if !errors.Is(err, ErrResponseTooLarge) {
			t.Fatalf("err = %v, want ErrResponseTooLarge", err)
		}
		if calls.Load() != 1 {
			t.Fatalf("truncation must not retry, calls = %d", calls.Load())
		}
	})

	t.Run("rejects positive Content-Length > maxBytes upfront", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[]`))
				return
			}
			body := okJSON(`"song":{"id":"1","title":"` + strings.Repeat("y", 300) + `"}`)
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = io.WriteString(w, body)
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p", MaxResponseBytes: 256})
		_, err := c.GetSong(context.Background(), "1")
		if !errors.Is(err, ErrResponseTooLarge) {
			t.Fatalf("err = %v, want ErrResponseTooLarge", err)
		}
	})
}

func TestRetriesAndIndeterminateWrites(t *testing.T) {
	t.Run("retrySafe read retries 503 and POST form body recreated", func(t *testing.T) {
		var attempts atomic.Int32
		var bodies []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[{"name":"formPost","versions":[1]}]`))
				return
			}
			b, _ := io.ReadAll(r.Body)
			bodies = append(bodies, string(b))
			if attempts.Add(1) < 3 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, okJSON(`"song":{"id":"s1"}`))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
		song, err := c.GetSong(context.Background(), "s1")
		if err != nil {
			t.Fatalf("GetSong() unexpected error: %v", err)
		}
		if song.ID != "s1" || attempts.Load() != 3 {
			t.Fatalf("song=%+v attempts=%d, want s1 and 3", song, attempts.Load())
		}
		for i, b := range bodies {
			if !strings.Contains(b, "id=s1") {
				t.Fatalf("attempt %d body missing id=s1: %q", i, b)
			}
		}
	})

	t.Run("429 Retry-After delta-seconds, HTTP-date, unparseable, and exceeding deadline", func(t *testing.T) {
		now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
		futureDate := now.Add(2 * time.Second).UTC().Format(http.TimeFormat)
		pastDate := now.Add(-5 * time.Second).UTC().Format(http.TimeFormat)

		cases := []struct {
			name        string
			header      string
			callTimeout time.Duration
			wantSleeps  []time.Duration
			wantErr     bool
		}{
			{name: "delta seconds", header: "2", callTimeout: 30 * time.Second, wantSleeps: []time.Duration{2 * time.Second}},
			{name: "HTTP date", header: futureDate, callTimeout: 30 * time.Second, wantSleeps: []time.Duration{2 * time.Second}},
			{name: "past HTTP date clamped to zero", header: pastDate, callTimeout: 30 * time.Second, wantSleeps: []time.Duration{0}},
			{name: "unparseable falls back to default backoff", header: "later", callTimeout: 30 * time.Second, wantSleeps: []time.Duration{200 * time.Millisecond}},
			{name: "exceeds remaining deadline fails immediately", header: "60", callTimeout: 5 * time.Second, wantErr: true},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
						_, _ = io.WriteString(w, extJSON(`[]`))
						return
					}
					if calls.Add(1) == 1 {
						w.Header().Set("Retry-After", tc.header)
						w.WriteHeader(http.StatusTooManyRequests)
						return
					}
					_, _ = io.WriteString(w, okJSON(""))
				}))
				defer srv.Close()

				var sleeps []time.Duration
				c := newTestClient(t, Options{
					BaseURL:     srv.URL,
					Username:    "u",
					Password:    "p",
					CallTimeout: tc.callTimeout,
					Now:         func() time.Time { return now },
					Sleep: func(_ context.Context, d time.Duration) error {
						sleeps = append(sleeps, d)
						return nil
					},
				})
				err := c.Ping(context.Background())
				if tc.wantErr {
					if err == nil {
						t.Fatalf("expected error, got nil")
					}
					if len(sleeps) != 0 {
						t.Fatalf("must not sleep when Retry-After exceeds deadline, slept %v", sleeps)
					}
					return
				}
				if err != nil {
					t.Fatalf("Ping() unexpected error: %v", err)
				}
				if len(sleeps) != len(tc.wantSleeps) || sleeps[0] != tc.wantSleeps[0] {
					t.Fatalf("sleeps = %v, want %v", sleeps, tc.wantSleeps)
				}
			})
		}
	})

	t.Run("writes never retry and 502/504/timeout are indeterminate while 429/503 are not", func(t *testing.T) {
		cases := []struct {
			name              string
			status            int
			delay             time.Duration
			wantIndeterminate bool
		}{
			{name: "502 indeterminate", status: 502, wantIndeterminate: true},
			{name: "504 indeterminate", status: 504, wantIndeterminate: true},
			{name: "timeout indeterminate", status: 200, delay: 120 * time.Millisecond, wantIndeterminate: true},
			{name: "429 not indeterminate", status: 429, wantIndeterminate: false},
			{name: "503 not indeterminate", status: 503, wantIndeterminate: false},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
						_, _ = io.WriteString(w, extJSON(`[]`))
						return
					}
					calls.Add(1)
					if tc.delay > 0 {
						select {
						case <-time.After(tc.delay):
						case <-r.Context().Done():
							return
						}
					}
					w.WriteHeader(tc.status)
					_, _ = io.WriteString(w, okJSON(""))
				}))
				defer srv.Close()

				c := newTestClient(t, Options{
					BaseURL:        srv.URL,
					Username:       "u",
					Password:       "p",
					AttemptTimeout: 30 * time.Millisecond,
					CallTimeout:    200 * time.Millisecond,
				})
				err := c.DeletePlaylist(context.Background(), "pl-1")
				if err == nil {
					t.Fatalf("expected error")
				}
				if calls.Load() != 1 {
					t.Fatalf("write retried: calls = %d, want 1", calls.Load())
				}
				if errors.Is(err, ErrIndeterminateWrite) != tc.wantIndeterminate {
					t.Fatalf("errors.Is(ErrIndeterminateWrite) = %v, want %v (err=%v)",
						errors.Is(err, ErrIndeterminateWrite), tc.wantIndeterminate, err)
				}
			})
		}
	})

	t.Run("read retries per-attempt timeout while overall budget remains", func(t *testing.T) {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[]`))
				return
			}
			if calls.Add(1) == 1 {
				select {
				case <-time.After(120 * time.Millisecond):
				case <-r.Context().Done():
					return
				}
			}
			_, _ = io.WriteString(w, okJSON(""))
		}))
		defer srv.Close()

		c := newTestClient(t, Options{
			BaseURL:        srv.URL,
			Username:       "u",
			Password:       "p",
			AttemptTimeout: 30 * time.Millisecond,
			CallTimeout:    500 * time.Millisecond,
		})
		if err := c.Ping(context.Background()); err != nil {
			t.Fatalf("Ping() unexpected error: %v", err)
		}
		if calls.Load() != 2 {
			t.Fatalf("calls = %d, want 2", calls.Load())
		}
	})
}

func TestSecretRedactionAndSubsonicErrors(t *testing.T) {
	t.Run("redacts raw and escaped secrets across echoed error.message and concurrent salts", func(t *testing.T) {
		password := "pw+/with=chars"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
				_, _ = io.WriteString(w, extJSON(`[]`))
				return
			}
			q := r.URL.Query()
			msg := "bad auth u=" + q.Get("u") + " s=" + q.Get("s") + " t=" + q.Get("t") +
				" raw=" + password + " qesc=" + url.QueryEscape(password) + " pesc=" + url.PathEscape(password)
			b, _ := json.Marshal(map[string]any{
				"subsonic-response": map[string]any{
					"status": "failed",
					"error":  map[string]any{"code": 40, "message": msg},
				},
			})
			_, _ = w.Write(b)
		}))
		defer srv.Close()

		c := newTestClient(t, Options{
			BaseURL:    srv.URL,
			Username:   "alice",
			Password:   password,
			SaltReader: bytes.NewReader(bytes.Repeat([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 4)),
		})
		var wg sync.WaitGroup
		for range 4 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := c.Ping(context.Background())
				if err == nil {
					t.Errorf("expected error")
					return
				}
				for _, leak := range []string{password, url.QueryEscape(password), url.PathEscape(password)} {
					if strings.Contains(err.Error(), leak) {
						t.Errorf("error leaked %q: %q", leak, err.Error())
					}
				}
			}()
		}
		wg.Wait()
	})

	t.Run("maps Subsonic error codes 0, 10, 40-44, 50, 70", func(t *testing.T) {
		for _, code := range []int{0, 10, 40, 41, 42, 43, 44, 50, 70} {
			t.Run(strconv.Itoa(code), func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
						_, _ = io.WriteString(w, extJSON(`[]`))
						return
					}
					_, _ = io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":`+strconv.Itoa(code)+`,"message":"upstream detail"}}}`)
				}))
				defer srv.Close()

				c := newTestClient(t, Options{BaseURL: srv.URL, Username: "alice", Password: "s3cr3t-password"})
				err := c.Ping(context.Background())
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Code != code {
					t.Fatalf("err = %v, want *APIError code %d", err, code)
				}
				if code == 10 && (!strings.Contains(err.Error(), "missing required parameter") || !strings.Contains(err.Error(), "upstream detail")) {
					t.Fatalf("code 10 message = %q", err.Error())
				}
			})
		}
	})
}

func TestAll27EndpointsEncoding(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]url.Values{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[strings.TrimPrefix(r.URL.Path, "/rest/")] = r.URL.Query()
		mu.Unlock()
		switch strings.TrimPrefix(r.URL.Path, "/rest/") {
		case "getOpenSubsonicExtensions":
			_, _ = io.WriteString(w, extJSON(`[{"name":"indexBasedQueue","versions":[1]}]`))
		case "getMusicFolders":
			_, _ = io.WriteString(w, okJSON(`"musicFolders":{"musicFolder":[{"id":1,"name":"Main"}]}`))
		case "getGenres":
			_, _ = io.WriteString(w, okJSON(`"genres":{"genre":[{"value":"Rock","songCount":3,"albumCount":1}]}`))
		case "getSong":
			_, _ = io.WriteString(w, okJSON(`"song":{"id":"t1"}`))
		case "getAlbum":
			_, _ = io.WriteString(w, okJSON(`"album":{"id":"al1","song":[{"id":"t1"}]}`))
		case "getArtist":
			_, _ = io.WriteString(w, okJSON(`"artist":{"id":"ar1","album":[{"id":"al1"}]}`))
		case "getAlbumList2":
			_, _ = io.WriteString(w, okJSON(`"albumList2":{"album":[{"id":"al1"}]}`))
		case "getRandomSongs":
			_, _ = io.WriteString(w, okJSON(`"randomSongs":{"song":[{"id":"t1"}]}`))
		case "getSongsByGenre":
			_, _ = io.WriteString(w, okJSON(`"songsByGenre":{"song":[{"id":"t1"}]}`))
		case "getStarred2":
			_, _ = io.WriteString(w, okJSON(`"starred2":{"song":[{"id":"t1"}]}`))
		case "search3":
			_, _ = io.WriteString(w, okJSON(`"searchResult3":{"song":[{"id":"t1"}]}`))
		case "getPlaylists":
			_, _ = io.WriteString(w, okJSON(`"playlists":{"playlist":[{"id":"pl1"}]}`))
		case "getPlaylist", "createPlaylist":
			_, _ = io.WriteString(w, okJSON(`"playlist":{"id":"pl1","name":"Mix"}`))
		case "getPlayQueue":
			_, _ = io.WriteString(w, okJSON(`"playQueue":{"entry":[{"id":"t1"}]}`))
		case "getPlayQueueByIndex":
			_, _ = io.WriteString(w, okJSON(`"playQueueByIndex":{"entry":[{"id":"t1"}]}`))
		case "getScanStatus", "startScan":
			_, _ = io.WriteString(w, okJSON(`"scanStatus":{"scanning":true,"count":42}`))
		default:
			_, _ = io.WriteString(w, okJSON(""))
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
	fromY, toY := 1990, 2005
	emptyComment := ""
	pub := true
	idx := 1
	pos := int64(5000)
	scrobbleTime := int64(1700000000000)
	cur := "t1"

	if _, err := c.GetServerInfo(ctx); err != nil {
		t.Fatalf("GetServerInfo: %v", err)
	}
	if _, err := c.GetMusicFolders(ctx); err != nil {
		t.Fatalf("GetMusicFolders: %v", err)
	}
	if _, err := c.GetGenres(ctx); err != nil {
		t.Fatalf("GetGenres: %v", err)
	}
	if _, err := c.GetSong(ctx, "t1"); err != nil {
		t.Fatalf("GetSong: %v", err)
	}
	if _, err := c.GetAlbum(ctx, "al1"); err != nil {
		t.Fatalf("GetAlbum: %v", err)
	}
	if _, err := c.GetArtist(ctx, "ar1"); err != nil {
		t.Fatalf("GetArtist: %v", err)
	}
	if _, err := c.GetAlbumList2(ctx, AlbumList2Params{Type: "byYear", Size: 500, Offset: 0, FromYear: &fromY, ToYear: &toY, MusicFolderID: "1"}); err != nil {
		t.Fatalf("GetAlbumList2: %v", err)
	}
	if _, err := c.GetRandomSongs(ctx, RandomSongsParams{Size: 10, FromYear: &fromY}); err != nil {
		t.Fatalf("GetRandomSongs: %v", err)
	}
	if _, err := c.GetSongsByGenre(ctx, SongsByGenreParams{Genre: "Rock", Count: 500, Offset: 0}); err != nil {
		t.Fatalf("GetSongsByGenre: %v", err)
	}
	if _, err := c.GetStarred2(ctx, "1"); err != nil {
		t.Fatalf("GetStarred2: %v", err)
	}
	if _, err := c.Search3(ctx, Search3Params{Query: "", SongCount: 500, AlbumCount: 0, ArtistCount: 0}); err != nil {
		t.Fatalf("Search3: %v", err)
	}
	if _, err := c.GetPlaylists(ctx); err != nil {
		t.Fatalf("GetPlaylists: %v", err)
	}
	if _, err := c.GetPlaylist(ctx, "pl1"); err != nil {
		t.Fatalf("GetPlaylist: %v", err)
	}
	if _, err := c.CreatePlaylist(ctx, "Mix", []string{"t1", "t2"}); err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	if err := c.UpdatePlaylist(ctx, UpdatePlaylistParams{PlaylistID: "pl1", Comment: &emptyComment, Public: &pub, SongIDsToAdd: []string{"t3", "t4"}, SongIndicesToRemove: []int{2, 0}}); err != nil {
		t.Fatalf("UpdatePlaylist: %v", err)
	}
	if err := c.DeletePlaylist(ctx, "pl1"); err != nil {
		t.Fatalf("DeletePlaylist: %v", err)
	}
	if err := c.Star(ctx, StarParams{IDs: []string{"t1"}, AlbumIDs: []string{"al1"}, ArtistIDs: []string{"ar1"}}); err != nil {
		t.Fatalf("Star: %v", err)
	}
	if err := c.Unstar(ctx, StarParams{IDs: []string{"t1"}}); err != nil {
		t.Fatalf("Unstar: %v", err)
	}
	if err := c.SetRating(ctx, "t1", 5); err != nil {
		t.Fatalf("SetRating: %v", err)
	}
	if _, err := c.GetPlayQueue(ctx); err != nil {
		t.Fatalf("GetPlayQueue: %v", err)
	}
	if _, err := c.GetPlayQueueByIndex(ctx); err != nil {
		t.Fatalf("GetPlayQueueByIndex: %v", err)
	}
	if err := c.SavePlayQueue(ctx, SavePlayQueueParams{IDs: []string{"t1"}, Current: &cur, Position: &pos}); err != nil {
		t.Fatalf("SavePlayQueue: %v", err)
	}
	if err := c.SavePlayQueueByIndex(ctx, SavePlayQueueParams{IDs: []string{"t1", "t2"}, CurrentIndex: &idx}); err != nil {
		t.Fatalf("SavePlayQueueByIndex: %v", err)
	}
	if err := c.Scrobble(ctx, ScrobbleParams{ID: "t1", Submission: true, Time: &scrobbleTime}); err != nil {
		t.Fatalf("Scrobble: %v", err)
	}
	if _, err := c.GetScanStatus(ctx); err != nil {
		t.Fatalf("GetScanStatus: %v", err)
	}
	if _, err := c.StartScan(ctx); err != nil {
		t.Fatalf("StartScan: %v", err)
	}

	// Verify key wire encoding invariants.
	if q := seen["search3"]; q.Get("artistCount") != "0" || q.Get("albumCount") != "0" || q.Get("songCount") != "500" {
		t.Fatalf("search3 counts = %v", q)
	}
	if q := seen["getRandomSongs"]; q.Get("fromYear") != "1990" || q.Has("toYear") {
		t.Fatalf("getRandomSongs optional years = %v", q)
	}
	if q := seen["updatePlaylist"]; !q.Has("comment") || q.Get("comment") != "" || q.Has("name") || q.Get("public") != "true" ||
		len(q["songIdToAdd"]) != 2 || len(q["songIndexToRemove"]) != 2 {
		t.Fatalf("updatePlaylist params = %v", q)
	}
	if q := seen["savePlayQueueByIndex"]; q.Get("currentIndex") != "1" || q.Has("position") {
		t.Fatalf("savePlayQueueByIndex params = %v", q)
	}
	if q := seen["scrobble"]; q.Get("submission") != "true" || q.Get("time") != "1700000000000" {
		t.Fatalf("scrobble params = %v", q)
	}
	if err := c.SavePlayQueue(ctx, SavePlayQueueParams{}); err != nil {
		t.Fatalf("empty SavePlayQueue: %v", err)
	}
	if q := seen["savePlayQueue"]; q.Has("id") {
		t.Fatalf("empty SavePlayQueue must omit id, got %v", q)
	}
}

func TestDiscoveryAndSonicEndpoints(t *testing.T) {
	zero := 0
	includeNotPresent := true

	t.Run("encoding, decoding, and omitted payload handling", func(t *testing.T) {
		cases := []struct {
			name        string
			endpoint    string
			payload     string
			call        func(ctx context.Context, c *Client) error
			checkParams func(t *testing.T, q url.Values)
		}{
			{
				name:     "getSimilarSongs",
				endpoint: "getSimilarSongs",
				payload:  `"similarSongs":{"song":[{"id":"t1","title":"One"}]}`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetSimilarSongs(ctx, SimilarSongsParams{ID: "seed-1", Count: 15})
					if err != nil {
						return err
					}
					if len(got) != 1 || got[0].ID != "t1" {
						t.Fatalf("got %+v, want [{ID:t1}]", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("id") != "seed-1" || q.Get("count") != "15" {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "getSimilarSongs omitted payload",
				endpoint: "getSimilarSongs",
				payload:  "",
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetSimilarSongs(ctx, SimilarSongsParams{ID: "seed-1"})
					if err != nil {
						return err
					}
					if got != nil {
						t.Fatalf("got %+v, want nil", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("id") != "seed-1" || q.Has("count") {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "getSimilarSongs2",
				endpoint: "getSimilarSongs2",
				payload:  `"similarSongs2":{"song":[{"id":"t2","title":"Two"}]}`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetSimilarSongs2(ctx, SimilarSongsParams{ID: "ar-1", Count: 25})
					if err != nil {
						return err
					}
					if len(got) != 1 || got[0].ID != "t2" {
						t.Fatalf("got %+v, want [{ID:t2}]", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("id") != "ar-1" || q.Get("count") != "25" {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "getSimilarSongs2 omitted payload",
				endpoint: "getSimilarSongs2",
				payload:  "",
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetSimilarSongs2(ctx, SimilarSongsParams{ID: "ar-1"})
					if err != nil {
						return err
					}
					if got != nil {
						t.Fatalf("got %+v, want nil", got)
					}
					return nil
				},
			},
			{
				name:     "getArtistInfo2 with count=0 and includeNotPresent=true",
				endpoint: "getArtistInfo2",
				payload:  `"artistInfo2":{"biography":"bio","musicBrainzId":"mbid-1","lastFmUrl":"https://last.fm/artist","smallImageUrl":"s","mediumImageUrl":"m","largeImageUrl":"l","similarArtist":[{"id":"ar-2","name":"Beta"}]}`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetArtistInfo2(ctx, ArtistInfo2Params{ID: "ar-1", Count: &zero, IncludeNotPresent: &includeNotPresent})
					if err != nil {
						return err
					}
					if got == nil || got.Biography != "bio" || got.MusicBrainzID != "mbid-1" || got.LastFMURL != "https://last.fm/artist" || len(got.SimilarArtist) != 1 || got.SimilarArtist[0].ID != "ar-2" {
						t.Fatalf("got %+v", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("id") != "ar-1" || !q.Has("count") || q.Get("count") != "0" || q.Get("includeNotPresent") != "true" {
						t.Fatalf("params = %v, want id=ar-1 count=0 includeNotPresent=true", q)
					}
				},
			},
			{
				name:     "getArtistInfo2 omitted payload",
				endpoint: "getArtistInfo2",
				payload:  "",
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetArtistInfo2(ctx, ArtistInfo2Params{ID: "ar-1"})
					if err != nil {
						return err
					}
					if got != nil {
						t.Fatalf("got %+v, want nil", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Has("count") || q.Has("includeNotPresent") {
						t.Fatalf("optional params should be omitted: %v", q)
					}
				},
			},
			{
				name:     "getTopSongs by artist name",
				endpoint: "getTopSongs",
				payload:  `"topSongs":{"song":[{"id":"t3","title":"Three"}]}`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetTopSongs(ctx, TopSongsParams{Artist: "Alpha Band", Count: 12})
					if err != nil {
						return err
					}
					if len(got) != 1 || got[0].ID != "t3" {
						t.Fatalf("got %+v", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("artist") != "Alpha Band" || q.Has("id") || q.Get("count") != "12" {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "getTopSongs by artist id",
				endpoint: "getTopSongs",
				payload:  `"topSongs":{"song":[{"id":"t4","title":"Four"}]}`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetTopSongs(ctx, TopSongsParams{ID: "ar-1", Count: 5})
					if err != nil {
						return err
					}
					if len(got) != 1 || got[0].ID != "t4" {
						t.Fatalf("got %+v", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("id") != "ar-1" || q.Has("artist") || q.Get("count") != "5" {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "getTopSongs omitted payload",
				endpoint: "getTopSongs",
				payload:  "",
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetTopSongs(ctx, TopSongsParams{Artist: "Nobody"})
					if err != nil {
						return err
					}
					if got != nil {
						t.Fatalf("got %+v, want nil", got)
					}
					return nil
				},
			},
			{
				name:     "getSonicSimilarTracks top-level sonicMatch array",
				endpoint: "getSonicSimilarTracks",
				payload:  `"sonicMatch":[{"entry":{"id":"t1","title":"One"},"similarity":0.95},{"entry":{"id":"t2","title":"Two"},"similarity":0.0},{"entry":{"id":"t3","title":"Three"},"similarity":-1}]`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetSonicSimilarTracks(ctx, SonicSimilarTracksParams{ID: "t0", Count: 10})
					if err != nil {
						return err
					}
					if len(got) != 3 || got[0].Entry.ID != "t1" || got[0].Similarity != 0.95 || got[1].Similarity != 0.0 || got[2].Similarity != -1 {
						t.Fatalf("got %+v", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("id") != "t0" || q.Get("count") != "10" {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "getSonicSimilarTracks omitted payload",
				endpoint: "getSonicSimilarTracks",
				payload:  "",
				call: func(ctx context.Context, c *Client) error {
					got, err := c.GetSonicSimilarTracks(ctx, SonicSimilarTracksParams{ID: "t0"})
					if err != nil {
						return err
					}
					if got != nil {
						t.Fatalf("got %+v, want nil", got)
					}
					return nil
				},
			},
			{
				name:     "findSonicPath top-level sonicMatch array",
				endpoint: "findSonicPath",
				payload:  `"sonicMatch":[{"entry":{"id":"t1"},"similarity":1.0},{"entry":{"id":"t2"},"similarity":0.45}]`,
				call: func(ctx context.Context, c *Client) error {
					got, err := c.FindSonicPath(ctx, SonicPathParams{StartSongID: "t1", EndSongID: "t2", Count: 25})
					if err != nil {
						return err
					}
					if len(got) != 2 || got[0].Entry.ID != "t1" || got[0].Similarity != 1.0 || got[1].Entry.ID != "t2" || got[1].Similarity != 0.45 {
						t.Fatalf("got %+v", got)
					}
					return nil
				},
				checkParams: func(t *testing.T, q url.Values) {
					if q.Get("startSongId") != "t1" || q.Get("endSongId") != "t2" || q.Get("count") != "25" {
						t.Fatalf("params = %v", q)
					}
				},
			},
			{
				name:     "findSonicPath omitted payload",
				endpoint: "findSonicPath",
				payload:  "",
				call: func(ctx context.Context, c *Client) error {
					got, err := c.FindSonicPath(ctx, SonicPathParams{StartSongID: "t1", EndSongID: "t2"})
					if err != nil {
						return err
					}
					if got != nil {
						t.Fatalf("got %+v, want nil", got)
					}
					return nil
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var gotQ url.Values
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					ep := strings.TrimPrefix(r.URL.Path, "/rest/")
					if ep == "getOpenSubsonicExtensions" {
						_, _ = io.WriteString(w, extJSON(`[]`))
						return
					}
					if ep != tc.endpoint {
						t.Errorf("unexpected endpoint %q, want %q", ep, tc.endpoint)
					}
					gotQ = r.URL.Query()
					_, _ = io.WriteString(w, okJSON(tc.payload))
				}))
				defer srv.Close()

				c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
				if err := tc.call(context.Background(), c); err != nil {
					t.Fatalf("%s unexpected error: %v", tc.name, err)
				}
				if tc.checkParams != nil {
					tc.checkParams(t, gotQ)
				}
			})
		}
	})

	t.Run("all 6 discovery endpoints are retrySafe on 503", func(t *testing.T) {
		cases := []struct {
			name string
			call func(ctx context.Context, c *Client) error
		}{
			{"GetSimilarSongs", func(ctx context.Context, c *Client) error {
				_, err := c.GetSimilarSongs(ctx, SimilarSongsParams{ID: "t1"})
				return err
			}},
			{"GetSimilarSongs2", func(ctx context.Context, c *Client) error {
				_, err := c.GetSimilarSongs2(ctx, SimilarSongsParams{ID: "ar1"})
				return err
			}},
			{"GetArtistInfo2", func(ctx context.Context, c *Client) error {
				_, err := c.GetArtistInfo2(ctx, ArtistInfo2Params{ID: "ar1"})
				return err
			}},
			{"GetTopSongs", func(ctx context.Context, c *Client) error {
				_, err := c.GetTopSongs(ctx, TopSongsParams{Artist: "Alpha"})
				return err
			}},
			{"GetSonicSimilarTracks", func(ctx context.Context, c *Client) error {
				_, err := c.GetSonicSimilarTracks(ctx, SonicSimilarTracksParams{ID: "t1"})
				return err
			}},
			{"FindSonicPath", func(ctx context.Context, c *Client) error {
				_, err := c.FindSonicPath(ctx, SonicPathParams{StartSongID: "t1", EndSongID: "t2"})
				return err
			}},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				var calls atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if strings.HasSuffix(r.URL.Path, "/getOpenSubsonicExtensions") {
						_, _ = io.WriteString(w, extJSON(`[]`))
						return
					}
					if calls.Add(1) == 1 {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					_, _ = io.WriteString(w, okJSON(""))
				}))
				defer srv.Close()

				c := newTestClient(t, Options{BaseURL: srv.URL, Username: "u", Password: "p"})
				if err := tc.call(context.Background(), c); err != nil {
					t.Fatalf("%s failed after retry: %v", tc.name, err)
				}
				if calls.Load() != 2 {
					t.Fatalf("%s calls = %d, want 2", tc.name, calls.Load())
				}
			})
		}
	})
}
