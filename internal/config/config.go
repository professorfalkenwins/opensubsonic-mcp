// Package config loads and validates OpenSubsonic connection and authentication settings.
package config

import (
	"errors"
	"fmt"
	"io"
	"net/netip"
	"net/url"
	"os"
	"strings"
)

const maxSecretFileBytes = 64 << 10 // 64 KiB

// Config holds validated connection, authentication, and default folder settings.
type Config struct {
	BaseURL       string
	Username      string
	Password      string
	APIKey        string
	MusicFolderID string
}

// Load reads and validates OPENSUBSONIC_* environment variables via lookupEnv.
// It returns startup warnings (such as non-loopback http://) for the caller to log.
func Load(lookupEnv func(string) (string, bool)) (Config, []string, error) {
	rawURL, ok := lookupEnv("OPENSUBSONIC_URL")
	if !ok {
		return Config{}, nil, errors.New("OPENSUBSONIC_URL is required")
	}
	baseURL, warnings, err := validateBaseURL(strings.TrimSpace(rawURL))
	if err != nil {
		return Config{}, nil, err
	}

	rawUser, hasUser := lookupEnv("OPENSUBSONIC_USERNAME")
	username := strings.TrimSpace(rawUser)

	password, hasPassword, err := loadSecret(lookupEnv, "OPENSUBSONIC_PASSWORD", "OPENSUBSONIC_PASSWORD_FILE")
	if err != nil {
		return Config{}, nil, err
	}
	apiKey, hasAPIKey, err := loadSecret(lookupEnv, "OPENSUBSONIC_API_KEY", "OPENSUBSONIC_API_KEY_FILE")
	if err != nil {
		return Config{}, nil, err
	}

	if hasAPIKey && (hasUser || hasPassword) {
		return Config{}, nil, errors.New("OPENSUBSONIC_API_KEY cannot be combined with OPENSUBSONIC_USERNAME or OPENSUBSONIC_PASSWORD")
	}
	if !hasAPIKey {
		switch {
		case hasUser && !hasPassword:
			return Config{}, nil, errors.New("OPENSUBSONIC_PASSWORD or OPENSUBSONIC_PASSWORD_FILE is required when OPENSUBSONIC_USERNAME is set")
		case !hasUser && hasPassword:
			return Config{}, nil, errors.New("OPENSUBSONIC_USERNAME is required when OPENSUBSONIC_PASSWORD or OPENSUBSONIC_PASSWORD_FILE is set")
		case !hasUser && !hasPassword:
			return Config{}, nil, errors.New("configure either OPENSUBSONIC_API_KEY(_FILE) or OPENSUBSONIC_USERNAME with OPENSUBSONIC_PASSWORD(_FILE)")
		case username == "":
			return Config{}, nil, errors.New("OPENSUBSONIC_USERNAME must not be empty or whitespace-only")
		}
	}

	folderID, _ := lookupEnv("OPENSUBSONIC_MUSIC_FOLDER_ID")

	return Config{
		BaseURL:       baseURL,
		Username:      username,
		Password:      password,
		APIKey:        apiKey,
		MusicFolderID: folderID,
	}, warnings, nil
}

func loadSecret(lookupEnv func(string) (string, bool), envKey, fileKey string) (string, bool, error) {
	val, hasEnv := lookupEnv(envKey)
	path, hasFile := lookupEnv(fileKey)
	if hasEnv && hasFile {
		return "", false, fmt.Errorf("cannot set both %s and %s", envKey, fileKey)
	}
	if !hasEnv && !hasFile {
		return "", false, nil
	}
	if hasFile {
		var err error
		val, err = readSecretFile(path, fileKey)
		if err != nil {
			return "", false, err
		}
	} else if strings.TrimSpace(val) == "" {
		return "", false, fmt.Errorf("%s must not be empty or whitespace-only", envKey)
	}
	return val, true, nil
}

func readSecretFile(path, envName string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%s path must not be empty", envName)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", envName, err)
	}
	defer func() { _ = f.Close() }()

	raw, err := io.ReadAll(io.LimitReader(f, maxSecretFileBytes+1))
	if err != nil {
		return "", fmt.Errorf("read %s: %w", envName, err)
	}
	if len(raw) > maxSecretFileBytes {
		return "", fmt.Errorf("%s exceeds %d-byte limit", envName, maxSecretFileBytes)
	}

	val := string(raw)
	if strings.HasSuffix(val, "\n") {
		val = strings.TrimSuffix(val, "\n")
		val = strings.TrimSuffix(val, "\r")
	}
	if strings.TrimSpace(val) == "" {
		return "", fmt.Errorf("%s must not be empty or whitespace-only", envName)
	}
	return val, nil
}

func validateBaseURL(raw string) (string, []string, error) {
	if raw == "" {
		return "", nil, errors.New("OPENSUBSONIC_URL must not be empty")
	}
	if strings.Contains(raw, "#") {
		return "", nil, errors.New("OPENSUBSONIC_URL must not contain a fragment")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", nil, errors.New("OPENSUBSONIC_URL is not a valid URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", nil, errors.New("OPENSUBSONIC_URL must use http or https scheme")
	}
	if u.Host == "" || u.Hostname() == "" {
		return "", nil, errors.New("OPENSUBSONIC_URL must include a non-empty host")
	}
	if u.User != nil {
		return "", nil, errors.New("OPENSUBSONIC_URL must not contain embedded userinfo")
	}
	if u.ForceQuery || u.RawQuery != "" {
		return "", nil, errors.New("OPENSUBSONIC_URL must not contain a query string")
	}

	u.Path = strings.TrimRight(u.Path, "/")
	if u.RawPath != "" {
		u.RawPath = strings.TrimRight(u.RawPath, "/")
	}

	var warnings []string
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		warnings = append(warnings, "OPENSUBSONIC_URL uses plaintext http:// to a non-loopback host; use HTTPS or a VPN to avoid exposing credentials")
	}
	return u.String(), warnings, nil
}

func isLoopbackHost(host string) bool {
	if strings.TrimSuffix(strings.ToLower(host), ".") == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}
