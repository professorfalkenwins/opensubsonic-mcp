// Package subsonic implements an OpenSubsonic v1.16.1 JSON client and wire types.
package subsonic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// OptionalTime normalizes optional OpenSubsonic timestamps.
// Inbound "", null, omitted fields, and zero-time values unmarshal to Time == nil.
// Outbound values marshal as UTC RFC 3339 (preserving non-zero fractional seconds) or null.
// Struct fields using OptionalTime must omit `omitempty` so nil serializes as null.
type OptionalTime struct {
	Time *time.Time
}

// MarshalJSON formats Time as UTC time.RFC3339Nano, or JSON null when absent or zero.
func (o OptionalTime) MarshalJSON() ([]byte, error) {
	if o.Time == nil || o.Time.IsZero() {
		return []byte("null"), nil
	}
	return json.Marshal(o.Time.UTC().Format(time.RFC3339Nano))
}

// UnmarshalJSON parses an RFC 3339 timestamp string into UTC, treating null, "", and zero-time as nil.
func (o *OptionalTime) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		o.Time = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return fmt.Errorf("invalid timestamp value: %w", err)
	}
	if s == "" {
		o.Time = nil
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return fmt.Errorf("invalid RFC 3339 timestamp %q: %w", s, err)
	}
	if t.IsZero() {
		o.Time = nil
		return nil
	}
	u := t.UTC()
	o.Time = &u
	return nil
}

// StringID unmarshals JSON string or integer IDs into a string.
type StringID string

// UnmarshalJSON accepts JSON strings, integers, or null.
func (s *StringID) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*s = ""
		return nil
	}
	if trimmed[0] == '"' {
		var str string
		if err := json.Unmarshal(trimmed, &str); err != nil {
			return err
		}
		*s = StringID(str)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(trimmed, &n); err != nil {
		return fmt.Errorf("invalid string/int ID: %w", err)
	}
	if _, err := strconv.ParseInt(n.String(), 10, 64); err != nil {
		return fmt.Errorf("invalid integer ID %q: %w", n.String(), err)
	}
	*s = StringID(n.String())
	return nil
}
