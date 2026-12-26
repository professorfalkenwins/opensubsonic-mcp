package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func envMap(m map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := m[key]
		return v, ok
	}
}

func writeSecretFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write secret file: %v", err)
	}
	return p
}

func TestLoad(t *testing.T) {
	validPassFile := writeSecretFile(t, "  file secret with spaces  \r\n")
	lfPassFile := writeSecretFile(t, "linefeed-pass\n")
	doubleLFPassFile := writeSecretFile(t, "double-lf\n\n")
	emptyFile := writeSecretFile(t, "")
	onlyNLFile := writeSecretFile(t, "\n")
	onlyCRLFFile := writeSecretFile(t, "\r\n")
	whitespaceFile := writeSecretFile(t, "   \t \n")
	exact64KiBFile := writeSecretFile(t, strings.Repeat("a", 64<<10))
	oversizedFile := writeSecretFile(t, strings.Repeat("b", 64<<10+1))
	apiKeyFile := writeSecretFile(t, "  api-key-val \n")
	missingFile := filepath.Join(t.TempDir(), "does-not-exist")

	tests := []struct {
		name        string
		env         map[string]string
		want        Config
		wantWarning bool
		wantErr     bool
		secretLeak  string
	}{
		{
			name: "valid username and password over https",
			env: map[string]string{
				"OPENSUBSONIC_URL":             "  https://music.example.com/subsonic///  ",
				"OPENSUBSONIC_USERNAME":        "  alice  ",
				"OPENSUBSONIC_PASSWORD":        "  leading and trailing  ",
				"OPENSUBSONIC_MUSIC_FOLDER_ID": " 1 ",
			},
			want: Config{
				BaseURL:       "https://music.example.com/subsonic",
				Username:      "alice",
				Password:      "  leading and trailing  ",
				MusicFolderID: " 1 ",
			},
		},
		{
			name: "valid api key over https",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com/",
				"OPENSUBSONIC_API_KEY": "my-api-key",
			},
			want: Config{
				BaseURL: "https://music.example.com",
				APIKey:  "my-api-key",
			},
		},
		{
			name: "valid password file trims single CRLF and preserves spaces",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": validPassFile,
			},
			want: Config{
				BaseURL:  "https://music.example.com",
				Username: "alice",
				Password: "  file secret with spaces  ",
			},
		},
		{
			name: "valid password file trims single LF",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": lfPassFile,
			},
			want: Config{
				BaseURL:  "https://music.example.com",
				Username: "alice",
				Password: "linefeed-pass",
			},
		},
		{
			name: "double LF trims only one trailing LF",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": doubleLFPassFile,
			},
			want: Config{
				BaseURL:  "https://music.example.com",
				Username: "alice",
				Password: "double-lf\n",
			},
		},
		{
			name: "exact 64 KiB secret file accepted",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": exact64KiBFile,
			},
			want: Config{
				BaseURL:  "https://music.example.com",
				Username: "alice",
				Password: strings.Repeat("a", 64<<10),
			},
		},
		{
			name: "valid api key file",
			env: map[string]string{
				"OPENSUBSONIC_URL":          "https://music.example.com",
				"OPENSUBSONIC_API_KEY_FILE": apiKeyFile,
			},
			want: Config{
				BaseURL: "https://music.example.com",
				APIKey:  "  api-key-val ",
			},
		},
		{
			name: "empty secret file rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": emptyFile,
			},
			wantErr: true,
		},
		{
			name: "single LF secret file rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": onlyNLFile,
			},
			wantErr: true,
		},
		{
			name: "single CRLF secret file rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": onlyCRLFFile,
			},
			wantErr: true,
		},
		{
			name: "whitespace-only secret file rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": whitespaceFile,
			},
			wantErr: true,
		},
		{
			name: "oversized secret file rejected without leaking contents",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": oversizedFile,
			},
			wantErr:    true,
			secretLeak: "bbbbbbbb",
		},
		{
			name: "nonexistent secret file rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD_FILE": missingFile,
			},
			wantErr: true,
		},
		{
			name: "password and password file conflict including empty string",
			env: map[string]string{
				"OPENSUBSONIC_URL":           "https://music.example.com",
				"OPENSUBSONIC_USERNAME":      "alice",
				"OPENSUBSONIC_PASSWORD":      "",
				"OPENSUBSONIC_PASSWORD_FILE": lfPassFile,
			},
			wantErr: true,
		},
		{
			name: "api key and api key file conflict",
			env: map[string]string{
				"OPENSUBSONIC_URL":          "https://music.example.com",
				"OPENSUBSONIC_API_KEY":      "super-secret-key",
				"OPENSUBSONIC_API_KEY_FILE": apiKeyFile,
			},
			wantErr:    true,
			secretLeak: "super-secret-key",
		},
		{
			name: "api key combined with username rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":      "https://music.example.com",
				"OPENSUBSONIC_USERNAME": "alice",
				"OPENSUBSONIC_API_KEY":  "super-secret-key",
			},
			wantErr:    true,
			secretLeak: "super-secret-key",
		},
		{
			name: "api key combined with password rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":      "https://music.example.com",
				"OPENSUBSONIC_PASSWORD": "super-secret-password",
				"OPENSUBSONIC_API_KEY":  "super-secret-key",
			},
			wantErr:    true,
			secretLeak: "super-secret",
		},
		{
			name: "username without password rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":      "https://music.example.com",
				"OPENSUBSONIC_USERNAME": "alice",
			},
			wantErr: true,
		},
		{
			name: "password without username rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":      "https://music.example.com",
				"OPENSUBSONIC_PASSWORD": "super-secret-password",
			},
			wantErr:    true,
			secretLeak: "super-secret-password",
		},
		{
			name: "whitespace-only password rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":      "https://music.example.com",
				"OPENSUBSONIC_USERNAME": "alice",
				"OPENSUBSONIC_PASSWORD": "   ",
			},
			wantErr: true,
		},
		{
			name: "whitespace-only api key rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com",
				"OPENSUBSONIC_API_KEY": " \t ",
			},
			wantErr: true,
		},
		{
			name: "no auth mode configured rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL": "https://music.example.com",
			},
			wantErr: true,
		},
		{
			name: "missing URL rejected",
			env: map[string]string{
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "unsupported URL scheme rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "ftp://music.example.com",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "missing URL host rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https:///music",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "URL with userinfo rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://alice:pw@music.example.com",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr:    true,
			secretLeak: "pw",
		},
		{
			name: "URL with query rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com?a=1",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "URL with force query rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com/?",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "URL with fragment rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com#frag",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "URL with bare hash rejected",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com/#",
				"OPENSUBSONIC_API_KEY": "k",
			},
			wantErr: true,
		},
		{
			name: "preserves encoded subpath RawPath while stripping trailing slashes",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "https://music.example.com/my%20music///",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{
				BaseURL: "https://music.example.com/my%20music",
				APIKey:  "k",
			},
		},
		{
			name: "loopback localhost no warning",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://localhost:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{BaseURL: "http://localhost:4533", APIKey: "k"},
		},
		{
			name: "loopback LOCALHOST trailing dot no warning",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://LOCALHOST.:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{BaseURL: "http://LOCALHOST.:4533", APIKey: "k"},
		},
		{
			name: "loopback 127.0.0.1 no warning",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://127.0.0.1:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{BaseURL: "http://127.0.0.1:4533", APIKey: "k"},
		},
		{
			name: "loopback 127.1.2.3 no warning",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://127.1.2.3:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{BaseURL: "http://127.1.2.3:4533", APIKey: "k"},
		},
		{
			name: "loopback IPv6 ::1 no warning",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://[::1]:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{BaseURL: "http://[::1]:4533", APIKey: "k"},
		},
		{
			name: "loopback IPv4-mapped IPv6 no warning",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://[::ffff:127.0.0.1]:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want: Config{BaseURL: "http://[::ffff:127.0.0.1]:4533", APIKey: "k"},
		},
		{
			name: "non-loopback hostname http warns",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://music.local:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want:        Config{BaseURL: "http://music.local:4533", APIKey: "k"},
			wantWarning: true,
		},
		{
			name: "non-loopback IPv4 http warns",
			env: map[string]string{
				"OPENSUBSONIC_URL":     "http://192.168.1.10:4533",
				"OPENSUBSONIC_API_KEY": "k",
			},
			want:        Config{BaseURL: "http://192.168.1.10:4533", APIKey: "k"},
			wantWarning: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, warnings, err := Load(envMap(tc.env))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Load() error = nil, want error")
				}
				if tc.secretLeak != "" && strings.Contains(err.Error(), tc.secretLeak) {
					t.Fatalf("Load() error leaked secret substring %q: %v", tc.secretLeak, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("Load() config = %+v, want %+v", got, tc.want)
			}
			if tc.wantWarning && len(warnings) == 0 {
				t.Fatalf("Load() warnings = empty, want warning")
			}
			if !tc.wantWarning && len(warnings) != 0 {
				t.Fatalf("Load() warnings = %v, want none", warnings)
			}
		})
	}
}
