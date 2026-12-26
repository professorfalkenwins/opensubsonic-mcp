package subsonic

import (
	"encoding/json"
	"testing"
	"time"
)

func TestOptionalTimeUnmarshal(t *testing.T) {
	wantUTC := time.Date(2026, 1, 15, 10, 20, 30, 0, time.UTC)
	wantNano := time.Date(2026, 1, 15, 10, 20, 30, 123456000, time.UTC)

	tests := []struct {
		name    string
		input   string
		want    *time.Time
		wantErr bool
	}{
		{name: "gonic empty string", input: `{"t":""}`, want: nil},
		{name: "json null", input: `{"t":null}`, want: nil},
		{name: "omitted field", input: `{}`, want: nil},
		{name: "zero time", input: `{"t":"0001-01-01T00:00:00Z"}`, want: nil},
		{name: "whole second UTC", input: `{"t":"2026-01-15T10:20:30Z"}`, want: &wantUTC},
		{name: "navidrome fractional seconds", input: `{"t":"2026-01-15T10:20:30.123456Z"}`, want: &wantNano},
		{name: "non-UTC offset converted to UTC", input: `{"t":"2026-01-15T12:20:30+02:00"}`, want: &wantUTC},
		{name: "malformed string returns error", input: `{"t":"not-a-timestamp"}`, wantErr: true},
		{name: "non-string json returns error", input: `{"t":12345}`, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var box struct {
				T OptionalTime `json:"t"`
			}
			err := json.Unmarshal([]byte(tc.input), &box)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Unmarshal(%s) error = nil, want error", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("Unmarshal(%s) unexpected error: %v", tc.input, err)
			}
			if tc.want == nil {
				if box.T.Time != nil {
					t.Fatalf("Unmarshal(%s) = %v, want nil", tc.input, box.T.Time)
				}
				return
			}
			if box.T.Time == nil {
				t.Fatalf("Unmarshal(%s) = nil, want %v", tc.input, *tc.want)
			}
			if !box.T.Time.Equal(*tc.want) || box.T.Time.Location() != time.UTC {
				t.Fatalf("Unmarshal(%s) = %v (%v), want %v (UTC)", tc.input, *box.T.Time, box.T.Time.Location(), *tc.want)
			}
		})
	}
}

func TestOptionalTimeMarshal(t *testing.T) {
	zero := time.Time{}
	utcWhole := time.Date(2026, 1, 15, 10, 20, 30, 0, time.UTC)
	utcNano := time.Date(2026, 1, 15, 10, 20, 30, 123456000, time.UTC)
	plusTwo := time.FixedZone("UTC+2", 2*3600)
	nonUTC := time.Date(2026, 1, 15, 12, 20, 30, 0, plusTwo)

	tests := []struct {
		name string
		in   OptionalTime
		want string
	}{
		{name: "nil serializes as null", in: OptionalTime{}, want: `{"t":null}`},
		{name: "zero time serializes as null", in: OptionalTime{Time: &zero}, want: `{"t":null}`},
		{name: "whole second UTC", in: OptionalTime{Time: &utcWhole}, want: `{"t":"2026-01-15T10:20:30Z"}`},
		{name: "fractional seconds preserved", in: OptionalTime{Time: &utcNano}, want: `{"t":"2026-01-15T10:20:30.123456Z"}`},
		{name: "non-UTC converted to UTC", in: OptionalTime{Time: &nonUTC}, want: `{"t":"2026-01-15T10:20:30Z"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			box := struct {
				T OptionalTime `json:"t"`
			}{T: tc.in}
			got, err := json.Marshal(box)
			if err != nil {
				t.Fatalf("Marshal() unexpected error: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("Marshal() = %s, want %s", string(got), tc.want)
			}
		})
	}
}

func TestStringIDUnmarshal(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    StringID
		wantErr bool
	}{
		{name: "string id", input: `{"id":"abc-123"}`, want: "abc-123"},
		{name: "integer id", input: `{"id":42}`, want: "42"},
		{name: "null id", input: `{"id":null}`, want: ""},
		{name: "invalid bool id", input: `{"id":true}`, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var box struct {
				ID StringID `json:"id"`
			}
			err := json.Unmarshal([]byte(tc.input), &box)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("Unmarshal(%s) error = nil, want error", tc.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("Unmarshal(%s) unexpected error: %v", tc.input, err)
			}
			if box.ID != tc.want {
				t.Fatalf("Unmarshal(%s) = %q, want %q", tc.input, box.ID, tc.want)
			}
		})
	}
}
