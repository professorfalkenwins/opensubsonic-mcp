// Command opensubsonic-mcp runs the OpenSubsonic MCP server over stdio.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tomgray/opensubsonic-mcp/internal/config"
	"github.com/tomgray/opensubsonic-mcp/internal/mcpserver"
	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

var (
	version = "dev"
	commit  = "unknown"
)

const (
	defaultLogLevel         = "info"
	defaultLogFormat        = "text"
	defaultMaxPages         = 100
	defaultScanTimeout      = 25 * time.Second
	defaultMaxResponseBytes = int64(16777216) // 16 MiB
)

type cliFlags struct {
	readOnly         bool
	logLevel         string
	logFormat        string
	maxPages         int
	scanTimeout      time.Duration
	maxResponseBytes int64
	showVersion      bool
}

type runnerFunc func(ctx context.Context, cfg config.Config, flags cliFlags, stdin io.ReadCloser, stdout io.WriteCloser, logger *slog.Logger) error

func main() {
	os.Exit(runMain(os.Args[1:], defaultRun))
}

func runMain(args []string, runner runnerFunc) int {
	mcpStdout := os.Stdout
	flags, code, done := parseFlags(args, mcpStdout, os.Stderr)
	if done {
		return code
	}

	os.Stdout = os.Stderr
	log.SetOutput(os.Stderr)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger := newLogger(os.Stderr, flags.logLevel, flags.logFormat)
	return execute(ctx, flags, os.LookupEnv, os.Stdin, mcpStdout, os.Stderr, logger, runner)
}

func runWithIO(ctx context.Context, args []string, lookupEnv func(string) (string, bool), stdin io.ReadCloser, stdout, stderr io.Writer, runner runnerFunc) int {
	flags, code, done := parseFlags(args, stdout, stderr)
	if done {
		return code
	}
	logger := newLogger(stderr, flags.logLevel, flags.logFormat)
	return execute(ctx, flags, lookupEnv, stdin, nopWriteCloser{stdout}, stderr, logger, runner)
}

func execute(ctx context.Context, flags cliFlags, lookupEnv func(string) (string, bool), stdin io.ReadCloser, stdout io.WriteCloser, stderr io.Writer, logger *slog.Logger, runner runnerFunc) int {
	cfg, warnings, err := config.Load(lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "config error: %v\n", err)
		return 1
	}
	for _, w := range warnings {
		logger.Warn(w)
	}
	if err := runner(ctx, cfg, flags, stdin, stdout, logger); err != nil {
		logger.Error("server exited with error", "error", err)
		return 1
	}
	return 0
}

func parseFlags(args []string, stdout, stderr io.Writer) (cliFlags, int, bool) {
	fs := flag.NewFlagSet("opensubsonic-mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var flags cliFlags
	fs.BoolVar(&flags.readOnly, "read-only", false, "hide and disable all mutating tools (including start_scan)")
	fs.StringVar(&flags.logLevel, "log-level", defaultLogLevel, "log level (debug, info, warn, error)")
	fs.StringVar(&flags.logFormat, "log-format", defaultLogFormat, "log format on stderr (text, json)")
	fs.IntVar(&flags.maxPages, "max-pages", defaultMaxPages, "maximum upstream pages per scan (must be > 0)")
	fs.DurationVar(&flags.scanTimeout, "scan-timeout", defaultScanTimeout, "overall timeout for multi-page list_* scans (must be > 0)")
	fs.Int64Var(&flags.maxResponseBytes, "max-response-bytes", defaultMaxResponseBytes, "streaming HTTP response decode cap in bytes (must be > 0)")
	fs.BoolVar(&flags.showVersion, "version", false, "print version and commit to stdout and exit")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fs.SetOutput(stdout)
			fs.Usage()
			return cliFlags{}, 0, true
		}
		_, _ = fmt.Fprintf(stderr, "flag error: %v\n", err)
		return cliFlags{}, 2, true
	}

	if fs.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "flag error: unexpected positional argument %q\n", fs.Arg(0))
		return cliFlags{}, 2, true
	}

	if flags.showVersion {
		_, _ = fmt.Fprintf(stdout, "opensubsonic-mcp %s (%s)\n", version, commit)
		return cliFlags{}, 0, true
	}

	flags.logLevel = strings.ToLower(strings.TrimSpace(flags.logLevel))
	if _, err := parseLogLevel(flags.logLevel); err != nil {
		_, _ = fmt.Fprintf(stderr, "flag error: %v\n", err)
		return cliFlags{}, 2, true
	}

	flags.logFormat = strings.ToLower(strings.TrimSpace(flags.logFormat))
	if flags.logFormat != "text" && flags.logFormat != "json" {
		_, _ = fmt.Fprintf(stderr, "flag error: invalid --log-format %q (must be text or json)\n", flags.logFormat)
		return cliFlags{}, 2, true
	}

	if flags.maxPages <= 0 {
		_, _ = fmt.Fprintf(stderr, "flag error: --max-pages must be > 0 (got %d)\n", flags.maxPages)
		return cliFlags{}, 2, true
	}
	if flags.scanTimeout <= 0 {
		_, _ = fmt.Fprintf(stderr, "flag error: --scan-timeout must be > 0 (got %s)\n", flags.scanTimeout)
		return cliFlags{}, 2, true
	}
	if flags.maxResponseBytes <= 0 {
		_, _ = fmt.Fprintf(stderr, "flag error: --max-response-bytes must be > 0 (got %d)\n", flags.maxResponseBytes)
		return cliFlags{}, 2, true
	}

	return flags, 0, false
}

func parseLogLevel(level string) (slog.Level, error) {
	switch level {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid --log-level %q (must be debug, info, warn, or error)", level)
	}
}

func newLogger(w io.Writer, levelStr, format string) *slog.Logger {
	level, _ := parseLogLevel(levelStr)
	opts := &slog.HandlerOptions{Level: level}
	if format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts))
	}
	return slog.New(slog.NewTextHandler(w, opts))
}

func defaultRun(ctx context.Context, cfg config.Config, flags cliFlags, stdin io.ReadCloser, stdout io.WriteCloser, logger *slog.Logger) error {
	client, err := subsonic.NewClient(subsonic.Options{
		BaseURL:          cfg.BaseURL,
		Username:         cfg.Username,
		Password:         cfg.Password,
		APIKey:           cfg.APIKey,
		MaxResponseBytes: flags.maxResponseBytes,
	})
	if err != nil {
		return err
	}
	srv := mcpserver.New(mcpserver.Options{
		Client:               client,
		DefaultMusicFolderID: cfg.MusicFolderID,
		MaxPages:             flags.maxPages,
		ScanTimeout:          flags.scanTimeout,
		ReadOnly:             flags.readOnly,
		Logger:               logger,
		Version:              version,
	})
	err = srv.Run(ctx, &mcp.IOTransport{Reader: stdin, Writer: stdout})
	if errors.Is(err, context.Canceled) || errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

type nopWriteCloser struct {
	io.Writer
}

func (nopWriteCloser) Close() error { return nil }
