package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tomgray/opensubsonic-mcp/internal/config"
)

func validEnv() func(string) (string, bool) {
	m := map[string]string{
		"OPENSUBSONIC_URL":     "https://music.example.com",
		"OPENSUBSONIC_API_KEY": "test-key",
	}
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		want           cliFlags
		wantCode       int
		wantDone       bool
		wantStdoutPart string
		wantStderrPart string
	}{
		{
			name: "defaults",
			args: nil,
			want: cliFlags{
				readOnly:         false,
				logLevel:         "info",
				logFormat:        "text",
				maxPages:         100,
				scanTimeout:      25 * time.Second,
				maxResponseBytes: 16777216,
			},
		},
		{
			name: "explicit flags with mixed-case level and format",
			args: []string{
				"--read-only",
				"--log-level=DEBUG",
				"--log-format", "JSON",
				"--max-pages=25",
				"--scan-timeout=10s",
				"--max-response-bytes=1048576",
			},
			want: cliFlags{
				readOnly:         true,
				logLevel:         "debug",
				logFormat:        "json",
				maxPages:         25,
				scanTimeout:      10 * time.Second,
				maxResponseBytes: 1048576,
			},
		},
		{
			name: "mixed-case warn and text",
			args: []string{"--log-level=Warn", "--log-format=Text"},
			want: cliFlags{
				logLevel:         "warn",
				logFormat:        "text",
				maxPages:         100,
				scanTimeout:      25 * time.Second,
				maxResponseBytes: 16777216,
			},
		},
		{
			name:           "version prints to stdout and exits 0",
			args:           []string{"--version"},
			wantCode:       0,
			wantDone:       true,
			wantStdoutPart: "opensubsonic-mcp " + version + " (" + commit + ")\n",
		},
		{
			name:           "help prints usage to stdout and exits 0",
			args:           []string{"--help"},
			wantCode:       0,
			wantDone:       true,
			wantStdoutPart: "Usage of opensubsonic-mcp:",
		},
		{
			name:           "short help prints usage to stdout and exits 0",
			args:           []string{"-h"},
			wantCode:       0,
			wantDone:       true,
			wantStdoutPart: "Usage of opensubsonic-mcp:",
		},
		{
			name:           "max-pages zero rejected",
			args:           []string{"--max-pages=0"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--max-pages",
		},
		{
			name:           "max-pages negative rejected",
			args:           []string{"--max-pages=-5"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--max-pages",
		},
		{
			name:           "scan-timeout zero rejected",
			args:           []string{"--scan-timeout=0s"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--scan-timeout",
		},
		{
			name:           "scan-timeout negative rejected",
			args:           []string{"--scan-timeout=-1s"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--scan-timeout",
		},
		{
			name:           "max-response-bytes zero rejected",
			args:           []string{"--max-response-bytes=0"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--max-response-bytes",
		},
		{
			name:           "max-response-bytes negative rejected",
			args:           []string{"--max-response-bytes=-10"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--max-response-bytes",
		},
		{
			name:           "invalid log-level rejected",
			args:           []string{"--log-level=trace"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--log-level",
		},
		{
			name:           "invalid log-format rejected",
			args:           []string{"--log-format=yaml"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "--log-format",
		},
		{
			name:           "unknown flag rejected",
			args:           []string{"--nope"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "flag provided but not defined",
		},
		{
			name:           "positional argument rejected",
			args:           []string{"extra-arg"},
			wantCode:       2,
			wantDone:       true,
			wantStderrPart: "unexpected positional argument",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got, code, done := parseFlags(tc.args, &stdout, &stderr)
			if done != tc.wantDone || code != tc.wantCode {
				t.Fatalf("parseFlags() = (code=%d, done=%v), want (code=%d, done=%v); stdout=%q stderr=%q",
					code, done, tc.wantCode, tc.wantDone, stdout.String(), stderr.String())
			}
			if !done && got != tc.want {
				t.Fatalf("parseFlags() flags = %+v, want %+v", got, tc.want)
			}
			if tc.wantStdoutPart != "" && !strings.Contains(stdout.String(), tc.wantStdoutPart) {
				t.Fatalf("stdout = %q, want substring %q", stdout.String(), tc.wantStdoutPart)
			}
			if tc.wantStderrPart != "" && !strings.Contains(stderr.String(), tc.wantStderrPart) {
				t.Fatalf("stderr = %q, want substring %q", stderr.String(), tc.wantStderrPart)
			}
			if tc.wantStdoutPart != "" && stderr.Len() != 0 {
				t.Fatalf("stderr = %q, want empty", stderr.String())
			}
			if tc.wantStderrPart != "" && stdout.Len() != 0 {
				t.Fatalf("stdout = %q, want empty", stdout.String())
			}
		})
	}
}

func TestRunMain(t *testing.T) {
	t.Run("config error returns exit 1 on stderr", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		emptyEnv := func(string) (string, bool) { return "", false }
		called := false
		code := runWithIO(context.Background(), nil, emptyEnv, nil, &stdout, &stderr, func(context.Context, config.Config, cliFlags, io.ReadCloser, io.WriteCloser, *slog.Logger) error {
			called = true
			return nil
		})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if called {
			t.Fatalf("runner must not be called on config error")
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if !strings.Contains(stderr.String(), "OPENSUBSONIC_URL") {
			t.Fatalf("stderr = %q, want OPENSUBSONIC_URL error", stderr.String())
		}
	})

	t.Run("emits config warning via slog text format", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		httpEnv := func(k string) (string, bool) {
			switch k {
			case "OPENSUBSONIC_URL":
				return "http://music.local:4533", true
			case "OPENSUBSONIC_API_KEY":
				return "secret-key", true
			default:
				return "", false
			}
		}
		noopRun := func(context.Context, config.Config, cliFlags, io.ReadCloser, io.WriteCloser, *slog.Logger) error {
			return nil
		}
		code := runWithIO(context.Background(), []string{"--log-format=text"}, httpEnv, nil, &stdout, &stderr, noopRun)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Fatalf("stdout = %q, want empty", stdout.String())
		}
		if !strings.Contains(stderr.String(), "level=WARN") || !strings.Contains(stderr.String(), "non-loopback") {
			t.Fatalf("stderr = %q, want WARN non-loopback log", stderr.String())
		}
	})

	t.Run("emits config warning via slog json format", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		httpEnv := func(k string) (string, bool) {
			switch k {
			case "OPENSUBSONIC_URL":
				return "http://192.168.1.5:4533", true
			case "OPENSUBSONIC_API_KEY":
				return "secret-key", true
			default:
				return "", false
			}
		}
		noopRun := func(context.Context, config.Config, cliFlags, io.ReadCloser, io.WriteCloser, *slog.Logger) error {
			return nil
		}
		code := runWithIO(context.Background(), []string{"--log-format=json"}, httpEnv, nil, &stdout, &stderr, noopRun)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		var rec map[string]any
		if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &rec); err != nil {
			t.Fatalf("stderr is not valid JSON %q: %v", stderr.String(), err)
		}
		if rec["level"] != "WARN" {
			t.Fatalf("json log level = %v, want WARN", rec["level"])
		}
		msg, _ := rec["msg"].(string)
		if !strings.Contains(msg, "non-loopback") {
			t.Fatalf("json log msg = %q, want non-loopback warning", msg)
		}
	})

	t.Run("valid flags pass parsed config and flags to runner", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		var gotCfg config.Config
		var gotFlags cliFlags
		code := runWithIO(context.Background(), []string{"--read-only", "--max-pages=10"}, validEnv(), nil, &stdout, &stderr, func(_ context.Context, cfg config.Config, f cliFlags, _ io.ReadCloser, _ io.WriteCloser, _ *slog.Logger) error {
			gotCfg = cfg
			gotFlags = f
			return nil
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
		if gotCfg.BaseURL != "https://music.example.com" || !gotFlags.readOnly || gotFlags.maxPages != 10 {
			t.Fatalf("unexpected runner args: cfg=%+v flags=%+v", gotCfg, gotFlags)
		}
	})

	t.Run("defaultRun exits cleanly on stdin EOF", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runWithIO(context.Background(), nil, validEnv(), io.NopCloser(strings.NewReader("")), &stdout, &stderr, defaultRun)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%q", code, stderr.String())
		}
	})
}

func TestSubprocessStdoutIsolationAndSignals(t *testing.T) {
	if mode := os.Getenv("OPENSUBSONIC_MCP_TEST_HELPER"); mode != "" {
		switch mode {
		case "isolate":
			code := runMain(nil, func(_ context.Context, _ config.Config, _ cliFlags, _ io.ReadCloser, mcpStdout io.WriteCloser, _ *slog.Logger) error {
				fmt.Println("stray-fmt-stdout")
				log.Println("stray-std-log")
				_, err := io.WriteString(mcpStdout, "mcp-frame\n")
				return err
			})
			os.Exit(code)
		case "signal":
			code := runMain(nil, func(ctx context.Context, _ config.Config, _ cliFlags, _ io.ReadCloser, mcpStdout io.WriteCloser, _ *slog.Logger) error {
				if _, err := io.WriteString(os.Stderr, "ready\n"); err != nil {
					return err
				}
				<-ctx.Done()
				_, err := io.WriteString(mcpStdout, "cancelled\n")
				return err
			})
			os.Exit(code)
		}
		t.Fatalf("unknown helper mode %q", mode)
	}

	t.Run("redirects os.Stdout and log.SetOutput to stderr while preserving mcpStdout", func(t *testing.T) {
		cmd := exec.Command(os.Args[0], "-test.run=^TestSubprocessStdoutIsolationAndSignals$")
		cmd.Env = append(os.Environ(),
			"OPENSUBSONIC_MCP_TEST_HELPER=isolate",
			"OPENSUBSONIC_URL=https://music.example.com",
			"OPENSUBSONIC_API_KEY=k",
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("subprocess failed: %v; stdout=%q stderr=%q", err, stdout.String(), stderr.String())
		}
		if stdout.String() != "mcp-frame\n" {
			t.Fatalf("real stdout = %q, want %q", stdout.String(), "mcp-frame\n")
		}
		if !strings.Contains(stderr.String(), "stray-fmt-stdout") {
			t.Fatalf("stderr = %q, want stray-fmt-stdout", stderr.String())
		}
		if !strings.Contains(stderr.String(), "stray-std-log") {
			t.Fatalf("stderr = %q, want stray-std-log", stderr.String())
		}
	})

	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		t.Run("cancels context on "+sig.String(), func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestSubprocessStdoutIsolationAndSignals$")
			cmd.Env = append(os.Environ(),
				"OPENSUBSONIC_MCP_TEST_HELPER=signal",
				"OPENSUBSONIC_URL=https://music.example.com",
				"OPENSUBSONIC_API_KEY=k",
			)
			var stdout bytes.Buffer
			cmd.Stdout = &stdout
			stderrPipe, err := cmd.StderrPipe()
			if err != nil {
				t.Fatalf("stderr pipe: %v", err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatalf("start subprocess: %v", err)
			}
			buf := make([]byte, 64)
			n, err := stderrPipe.Read(buf)
			if err != nil || !strings.Contains(string(buf[:n]), "ready") {
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
				t.Fatalf("subprocess did not become ready: n=%d err=%v out=%q", n, err, string(buf[:n]))
			}
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatalf("signal subprocess: %v", err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("subprocess wait: %v", err)
			}
			if stdout.String() != "cancelled\n" {
				t.Fatalf("stdout = %q, want %q", stdout.String(), "cancelled\n")
			}
		})
	}
}
