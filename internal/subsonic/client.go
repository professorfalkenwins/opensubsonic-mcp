package subsonic

import (
	"cmp"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	randv2 "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	apiVersion    = "1.16.1"
	clientName    = "opensubsonic-mcp"
	responseFmt   = "json"
	saltByteLen   = 8 // 16 lowercase hex chars
	maxGETURLLen  = 2048
	maxRetries    = 2 // 3 total attempts
	defaultMaxRes = int64(16777216)
	defaultCallTO = 30 * time.Second
	defaultTryTO  = 15 * time.Second
)

var (
	// ErrRedirect indicates the upstream server returned an HTTP 3xx redirect.
	ErrRedirect = errors.New("server returned HTTP redirect; configure OPENSUBSONIC_URL to the canonical final URL")
	// ErrResponseTooLarge indicates the upstream response exceeded --max-response-bytes.
	ErrResponseTooLarge = errors.New("upstream response exceeded max-response-bytes limit")
	// ErrURLTooLong indicates a non-formPost GET request exceeded 2048 bytes.
	ErrURLTooLong = errors.New("GET request URL exceeded 2048-byte limit; split the batch into smaller calls or enable formPost on the server")
	// ErrAPIKeyUnsupported indicates apiKey auth is configured but apiKeyAuthentication v1 is not advertised.
	ErrAPIKeyUnsupported = errors.New("server does not advertise apiKeyAuthentication version 1; switch to username/password auth or upgrade the server")
	// ErrSonicSimilarityUnsupported indicates sonicSimilarity v1 is not advertised by the server.
	ErrSonicSimilarityUnsupported = errors.New("server does not advertise sonicSimilarity version 1; use get_similar_tracks for metadata-based similarity")
	// ErrIndeterminateWrite indicates a mutating request failed ambiguously and may have applied upstream.
	ErrIndeterminateWrite = errors.New("indeterminate write outcome; inspect live state (list_playlists, get_playlist, get_play_queue, get_track, get_album, get_artist, or get_scan_status) before retrying")
	// ErrProxyAuth indicates an HTTP 401/403 response from a reverse proxy or server.
	ErrProxyAuth = errors.New("upstream authentication rejected (HTTP 401/403)")
	// ErrInvalidEndpoint indicates a 404, non-JSON 200, or malformed envelope response.
	ErrInvalidEndpoint = errors.New("invalid OpenSubsonic endpoint or base URL")

	queryCredRe = regexp.MustCompile(`([?&](?:apiKey|u|t|s|p)=)[^&\s"'<>]*`)
	backoffBase = []time.Duration{200 * time.Millisecond, 600 * time.Millisecond}
)

// APIError represents an OpenSubsonic status:"failed" error envelope.
type APIError struct {
	Code    int
	Message string
}

// Error formats the Subsonic error code category and redacted upstream message.
func (e *APIError) Error() string {
	var label string
	switch e.Code {
	case 10:
		label = "missing required parameter"
	case 40, 41, 42, 43, 44:
		label = "authentication error"
	case 50:
		label = "permission denied"
	case 70:
		label = "not found"
	default:
		label = "subsonic error"
	}
	if e.Message == "" {
		return fmt.Sprintf("%s (%d)", label, e.Code)
	}
	return fmt.Sprintf("%s (%d): %s", label, e.Code, e.Message)
}

// Options configures a Client.
type Options struct {
	BaseURL          string
	Username         string
	Password         string
	APIKey           string
	MaxResponseBytes int64
	SaltReader       io.Reader
	HTTPClient       *http.Client
	Sleep            func(context.Context, time.Duration) error
	RandFloat        func() float64
	Now              func() time.Time
	CallTimeout      time.Duration
	AttemptTimeout   time.Duration
}

// Client executes OpenSubsonic JSON requests with lazy capability detection and secret redaction.
type Client struct {
	baseURL          string
	username         string
	password         string
	apiKey           string
	maxResponseBytes int64
	saltReader       io.Reader
	httpClient       *http.Client
	sleep            func(context.Context, time.Duration) error
	randFloat        func() float64
	now              func() time.Time
	callTimeout      time.Duration
	attemptTimeout   time.Duration

	saltMu sync.Mutex
	mu     sync.Mutex
	probed bool
	caps   Capabilities
}

// NewClient constructs a Client from validated connection options.
func NewClient(opts Options) (*Client, error) {
	if opts.BaseURL == "" {
		return nil, errors.New("BaseURL is required")
	}
	if _, err := url.Parse(opts.BaseURL); err != nil {
		return nil, errors.New("BaseURL is invalid")
	}
	maxBytes := cmp.Or(opts.MaxResponseBytes, defaultMaxRes)
	saltReader := opts.SaltReader
	if saltReader == nil {
		saltReader = rand.Reader
	}
	sleepFn := opts.Sleep
	if sleepFn == nil {
		sleepFn = sleepWithContext
	}
	randFn := opts.RandFloat
	if randFn == nil {
		randFn = randv2.Float64
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	callTO := cmp.Or(opts.CallTimeout, defaultCallTO)
	tryTO := cmp.Or(opts.AttemptTimeout, defaultTryTO)

	var hc http.Client
	if opts.HTTPClient != nil {
		hc = *opts.HTTPClient
	} else {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.MaxConnsPerHost = 4
		hc = http.Client{Transport: tr}
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	return &Client{
		baseURL:          strings.TrimRight(opts.BaseURL, "/"),
		username:         opts.Username,
		password:         opts.Password,
		apiKey:           opts.APIKey,
		maxResponseBytes: maxBytes,
		saltReader:       saltReader,
		httpClient:       &hc,
		sleep:            sleepFn,
		randFloat:        randFn,
		now:              nowFn,
		callTimeout:      callTO,
		attemptTimeout:   tryTO,
	}, nil
}

// Capabilities returns cached OpenSubsonic extension capabilities, probing lazily if uncached.
func (c *Client) Capabilities(ctx context.Context) (Capabilities, error) {
	return c.ensureCapabilities(ctx)
}

func (c *Client) ensureCapabilities(ctx context.Context) (Capabilities, error) {
	c.mu.Lock()
	if c.probed {
		caps := c.caps
		c.mu.Unlock()
		return caps, nil
	}
	c.mu.Unlock()

	resp, err := c.probeExtensions(ctx)
	if err != nil {
		return Capabilities{}, err
	}
	caps := parseCapabilities(resp.Extensions)
	return c.storeCapabilities(caps), nil
}

func (c *Client) storeCapabilities(caps Capabilities) Capabilities {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.probed {
		c.caps = caps
		c.probed = true
	}
	return c.caps
}

func parseCapabilities(exts []Extension) Capabilities {
	var caps Capabilities
	for _, ext := range exts {
		if !slices.Contains(ext.Versions, 1) {
			continue
		}
		switch ext.Name {
		case "formPost":
			caps.FormPost = true
		case "indexBasedQueue":
			caps.IndexBasedQueue = true
		case "apiKeyAuthentication":
			caps.APIKeyAuthentication = true
		case "topSongsByArtistId":
			caps.TopSongsByArtistID = true
		case "sonicSimilarity":
			caps.SonicSimilarity = true
		}
	}
	return caps
}

func (c *Client) probeExtensions(ctx context.Context) (*SubsonicResponse, error) {
	return c.do(ctx, "getOpenSubsonicExtensions", nil, false, true, Capabilities{})
}

func (c *Client) call(ctx context.Context, endpoint string, params url.Values, retrySafe bool) (*SubsonicResponse, error) {
	caps, err := c.ensureCapabilities(ctx)
	if err != nil {
		return nil, err
	}
	if c.apiKey != "" && !caps.APIKeyAuthentication {
		return nil, ErrAPIKeyUnsupported
	}
	return c.do(ctx, endpoint, params, true, retrySafe, caps)
}

func (c *Client) do(callerCtx context.Context, endpoint string, params url.Values, authenticated, retrySafe bool, caps Capabilities) (*SubsonicResponse, error) {
	callCtx, cancelCall := context.WithTimeout(callerCtx, c.callTimeout)
	defer cancelCall()

	endpointURL, err := url.JoinPath(c.baseURL, "rest", endpoint)
	if err != nil {
		return nil, fmt.Errorf("build endpoint URL: %w", ErrInvalidEndpoint)
	}

	formValues := maps.Clone(params)
	if formValues == nil {
		formValues = url.Values{}
	}
	formValues.Set("v", apiVersion)
	formValues.Set("c", clientName)
	formValues.Set("f", responseFmt)

	var salt, token string
	if authenticated {
		if c.apiKey != "" {
			formValues.Set("apiKey", c.apiKey)
		} else {
			salt, err = c.nextSalt()
			if err != nil {
				return nil, fmt.Errorf("generate auth salt: %w", err)
			}
			sum := md5.Sum([]byte(c.password + salt))
			token = hex.EncodeToString(sum[:])
			formValues.Set("u", c.username)
			formValues.Set("s", salt)
			formValues.Set("t", token)
		}
	}

	red := newRedactor(c.apiKey, c.password, token, salt)
	usePOST := authenticated && caps.FormPost
	encoded := formValues.Encode()
	fullGETURL := endpointURL + "?" + encoded
	if !usePOST && len(fullGETURL) > maxGETURLLen {
		return nil, ErrURLTooLong
	}

	maxAttempts := 1
	if retrySafe {
		maxAttempts = maxRetries + 1
	}

	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := callCtx.Err(); err != nil {
			if !retrySafe && errors.Is(err, context.DeadlineExceeded) {
				return nil, fmt.Errorf("%w: %v", ErrIndeterminateWrite, err)
			}
			return nil, err
		}
		res, retry, status, retryAfter, err := c.doAttempt(callCtx, endpointURL, fullGETURL, encoded, usePOST, retrySafe, red)
		if err == nil {
			return res, nil
		}
		lastErr = err
		if !retry || attempt == maxAttempts-1 {
			return nil, lastErr
		}
		wait, ok := c.retryDelay(callCtx, attempt, status, retryAfter)
		if !ok {
			return nil, fmt.Errorf("HTTP %d Retry-After exceeds remaining deadline", status)
		}
		if err := c.sleep(callCtx, wait); err != nil {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *Client) doAttempt(callCtx context.Context, endpointURL, fullGETURL, encoded string, usePOST, retrySafe bool, red redactor) (*SubsonicResponse, bool, int, string, error) {
	tryTimeout := c.attemptTimeout
	if dl, ok := callCtx.Deadline(); ok {
		if rem := time.Until(dl); rem < tryTimeout {
			tryTimeout = rem
		}
	}
	if tryTimeout <= 0 {
		return nil, false, 0, "", context.DeadlineExceeded
	}
	tryCtx, cancelTry := context.WithTimeout(callCtx, tryTimeout)
	defer cancelTry()

	var req *http.Request
	var err error
	if usePOST {
		req, err = http.NewRequestWithContext(tryCtx, http.MethodPost, endpointURL, strings.NewReader(encoded))
		if err == nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
	} else {
		req, err = http.NewRequestWithContext(tryCtx, http.MethodGet, fullGETURL, nil)
	}
	if err != nil {
		return nil, false, 0, "", errors.New(red.redact(err.Error()))
	}

	resp, doErr := c.httpClient.Do(req)
	if doErr != nil {
		cleanErr := sanitizeTransportErr(doErr, red)
		if !retrySafe {
			if isIndeterminateTransportErr(doErr) {
				return nil, false, 0, "", fmt.Errorf("%w: %v", ErrIndeterminateWrite, cleanErr)
			}
			return nil, false, 0, "", cleanErr
		}
		return nil, shouldRetryTransport(doErr, callCtx), 0, "", cleanErr
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, false, 0, "", fmt.Errorf("%w (HTTP %d)", ErrRedirect, resp.StatusCode)
	}
	if isRetryableStatus(resp.StatusCode) {
		statusErr := fmt.Errorf("upstream returned HTTP %d", resp.StatusCode)
		if !retrySafe {
			if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusGatewayTimeout {
				return nil, false, 0, "", fmt.Errorf("%w: %v", ErrIndeterminateWrite, statusErr)
			}
			return nil, false, 0, "", statusErr
		}
		return nil, true, resp.StatusCode, resp.Header.Get("Retry-After"), statusErr
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, false, 0, "", fmt.Errorf("%w (HTTP %d)", ErrProxyAuth, resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, false, 0, "", fmt.Errorf("%w (HTTP 404)", ErrInvalidEndpoint)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, 0, "", fmt.Errorf("upstream returned HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > c.maxResponseBytes {
		return nil, false, 0, "", ErrResponseTooLarge
	}

	cr := &countingReader{
		r:     io.LimitReader(resp.Body, c.maxResponseBytes+1),
		limit: c.maxResponseBytes,
	}
	var env ResponseEnvelope
	decErr := json.NewDecoder(cr).Decode(&env)
	if decErr == nil && !cr.exceeded {
		var probe [1]byte
		_, _ = cr.Read(probe[:])
	}
	if cr.exceeded {
		return nil, false, 0, "", ErrResponseTooLarge
	}
	if decErr != nil {
		return nil, false, 0, "", fmt.Errorf("%w: invalid JSON response", ErrInvalidEndpoint)
	}
	if env.Response == nil {
		return nil, false, 0, "", fmt.Errorf("%w: missing subsonic-response envelope", ErrInvalidEndpoint)
	}
	if env.Response.Status == "failed" {
		code, msg := 0, ""
		if env.Response.Error != nil {
			code = env.Response.Error.Code
			msg = red.redact(env.Response.Error.Message)
		}
		return nil, false, 0, "", &APIError{Code: code, Message: msg}
	}
	if env.Response.Status != "ok" {
		return nil, false, 0, "", fmt.Errorf("%w: unexpected status %q", ErrInvalidEndpoint, env.Response.Status)
	}
	return env.Response, false, 0, "", nil
}

func (c *Client) nextSalt() (string, error) {
	c.saltMu.Lock()
	defer c.saltMu.Unlock()
	var b [saltByteLen]byte
	if _, err := io.ReadFull(c.saltReader, b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func (c *Client) jitteredBackoff(attempt int) time.Duration {
	idx := attempt
	if idx >= len(backoffBase) {
		idx = len(backoffBase) - 1
	}
	base := float64(backoffBase[idx])
	delta := (c.randFloat()*2 - 1) * 0.2
	return time.Duration(base * (1 + delta))
}

func (c *Client) retryDelay(callCtx context.Context, attempt, status int, retryAfter string) (time.Duration, bool) {
	if status != http.StatusTooManyRequests || strings.TrimSpace(retryAfter) == "" {
		return c.jitteredBackoff(attempt), true
	}
	raw := strings.TrimSpace(retryAfter)
	var wait time.Duration
	if secs, err := strconv.Atoi(raw); err == nil {
		if secs <= 0 {
			return 0, true
		}
		wait = time.Duration(secs) * time.Second
	} else if t, err := http.ParseTime(raw); err == nil {
		wait = t.Sub(c.now())
		if wait <= 0 {
			return 0, true
		}
	} else {
		return c.jitteredBackoff(attempt), true
	}
	if dl, ok := callCtx.Deadline(); ok {
		if wait > time.Until(dl) {
			return 0, false
		}
	}
	return wait, true
}

func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func shouldRetryTransport(err error, callCtx context.Context) bool {
	return callCtx.Err() == nil && !errors.Is(err, context.Canceled) && isIndeterminateTransportErr(err)
}

func isIndeterminateTransportErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne)
}

func sanitizeTransportErr(err error, red redactor) error {
	var urlErr *url.Error
	inner := err
	op := "http"
	if errors.As(err, &urlErr) {
		inner = urlErr.Err
		if urlErr.Op != "" {
			op = urlErr.Op
		}
	}
	msg := red.redact(fmt.Sprintf("%s request failed: %v", op, inner))
	switch {
	case errors.Is(inner, context.DeadlineExceeded):
		return fmt.Errorf("%s: %w", msg, context.DeadlineExceeded)
	case errors.Is(inner, context.Canceled):
		return fmt.Errorf("%s: %w", msg, context.Canceled)
	case errors.Is(inner, syscall.ECONNRESET):
		return fmt.Errorf("%s: %w", msg, syscall.ECONNRESET)
	default:
		return errors.New(msg)
	}
}

type countingReader struct {
	r        io.Reader
	n        int64
	limit    int64
	exceeded bool
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	if c.n > c.limit {
		c.exceeded = true
	}
	return n, err
}

type redactor struct {
	secrets []string
}

func newRedactor(values ...string) redactor {
	seen := make(map[string]struct{}, len(values)*3)
	var list []string
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		list = append(list, s)
	}
	for _, v := range values {
		if v == "" {
			continue
		}
		add(v)
		add(url.QueryEscape(v))
		add(url.PathEscape(v))
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	return redactor{secrets: list}
}

func (r redactor) redact(s string) string {
	out := queryCredRe.ReplaceAllString(s, "${1}[REDACTED]")
	for _, secret := range r.secrets {
		out = strings.ReplaceAll(out, secret, "[REDACTED]")
	}
	return out
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
