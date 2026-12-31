package mcpserver

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

func TestResolveFields(t *testing.T) {
	tests := []struct {
		name      string
		requested []string
		def       []string
		allow     []string
		want      []string
		wantErr   string
	}{
		{
			name:      "nil uses default slim set",
			requested: nil,
			def:       TrackSlimFields,
			allow:     TrackFullFields,
			want:      TrackSlimFields,
		},
		{
			name:      "explicit empty slice fails fast",
			requested: []string{},
			def:       TrackSlimFields,
			allow:     TrackFullFields,
			wantErr:   "fields must not be empty; omit the parameter to use defaults",
		},
		{
			name:      "unknown track field lists sorted allowlist",
			requested: []string{"id", "user_rating"},
			def:       TrackSlimFields,
			allow:     TrackFullFields,
			wantErr:   `unknown field "user_rating" (valid fields: album, album_id, artist, artist_id, bit_rate, bpm, comment, created, disc_number, display_artist, duration_seconds, genres, id, music_brainz_id, play_count, played, rating, sort_name, starred, starred_at, suffix, title, track_number, year)`,
		},
		{
			name:      "unknown album field lists sorted allowlist",
			requested: []string{"song_count"},
			def:       AlbumSlimFields,
			allow:     AlbumFullFields,
			wantErr:   `unknown field "song_count" (valid fields: artist, artist_id, created, display_artist, duration_seconds, genres, id, is_compilation, music_brainz_id, name, play_count, played, rating, starred, starred_at, track_count, year)`,
		},
		{
			name:      "unknown artist field lists sorted allowlist",
			requested: []string{"bio"},
			def:       ArtistSlimFields,
			allow:     ArtistFullFields,
			wantErr:   `unknown field "bio" (valid fields: album_count, id, music_brainz_id, name, rating, roles, sort_name, starred, starred_at)`,
		},
		{
			name:      "id always prepended when omitted",
			requested: []string{"title", "artist"},
			def:       TrackSlimFields,
			allow:     TrackFullFields,
			want:      []string{"id", "title", "artist"},
		},
		{
			name:      "duplicates deduplicated preserving first-seen order",
			requested: []string{"title", "id", "title", "artist", "id"},
			def:       TrackSlimFields,
			allow:     TrackFullFields,
			want:      []string{"title", "id", "artist"},
		},
		{
			name:      "album allowlist includes is_compilation",
			requested: []string{"id", "is_compilation"},
			def:       AlbumSlimFields,
			allow:     AlbumFullFields,
			want:      []string{"id", "is_compilation"},
		},
		{
			name:      "artist allowlist includes roles",
			requested: []string{"name", "roles"},
			def:       ArtistSlimFields,
			allow:     ArtistFullFields,
			want:      []string{"id", "name", "roles"},
		},
	}

	origTrack := slices.Clone(TrackFullFields)
	origAlbum := slices.Clone(AlbumFullFields)
	origArtist := slices.Clone(ArtistFullFields)

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveFields(tc.requested, tc.def, tc.allow)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("ResolveFields() error = nil, want %q", tc.wantErr)
				}
				if err.Error() != tc.wantErr {
					t.Fatalf("ResolveFields() error = %q, want %q", err.Error(), tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveFields() unexpected error: %v", err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ResolveFields() = %v, want %v", got, tc.want)
			}
		})
	}

	if !slices.Equal(TrackFullFields, origTrack) {
		t.Fatalf("TrackFullFields mutated: got %v, want %v", TrackFullFields, origTrack)
	}
	if !slices.Equal(AlbumFullFields, origAlbum) {
		t.Fatalf("AlbumFullFields mutated: got %v, want %v", AlbumFullFields, origAlbum)
	}
	if !slices.Equal(ArtistFullFields, origArtist) {
		t.Fatalf("ArtistFullFields mutated: got %v, want %v", ArtistFullFields, origArtist)
	}
}

func TestDefaultFieldSets(t *testing.T) {
	wantTrackSlim := []string{"id", "title", "artist", "album", "year", "genres", "duration_seconds", "rating", "starred", "play_count", "played"}
	if !slices.Equal(TrackSlimFields, wantTrackSlim) {
		t.Fatalf("TrackSlimFields = %v, want %v", TrackSlimFields, wantTrackSlim)
	}
	wantAlbumSlim := []string{"id", "name", "artist", "year", "genres", "track_count", "duration_seconds", "rating", "starred", "play_count", "played"}
	if !slices.Equal(AlbumSlimFields, wantAlbumSlim) {
		t.Fatalf("AlbumSlimFields = %v, want %v", AlbumSlimFields, wantAlbumSlim)
	}
	wantArtistSlim := []string{"id", "name", "album_count", "rating", "starred"}
	if !slices.Equal(ArtistSlimFields, wantArtistSlim) {
		t.Fatalf("ArtistSlimFields = %v, want %v", ArtistSlimFields, wantArtistSlim)
	}
}

func TestWireConversionsAndProjection(t *testing.T) {
	tsNano := time.Date(2026, 2, 3, 4, 5, 6, 789000000, time.UTC)

	t.Run("track merges genres case-insensitively preserving first casing and emits null timestamps", func(t *testing.T) {
		w := subsonic.Child{
			ID:         "t1",
			Title:      "Song",
			Artist:     "Band",
			ArtistID:   "ar1",
			Album:      "LP",
			AlbumID:    "al1",
			Track:      3,
			DiscNumber: 2,
			Year:       0, // absent -> null
			Genre:      "indie rock",
			Genres:     []subsonic.ItemGenre{{Name: "Indie Rock"}, {Name: "Post-Punk"}, {Name: "post-punk"}},
			Duration:   210,
			UserRating: 0, // absent -> null
			Starred:    subsonic.OptionalTime{Time: &tsNano},
			PlayCount:  4,
			// Played and Created nil -> explicit JSON null when selected
		}

		tr := TrackFromWire(w)
		if !slices.Equal(tr.Genres, []string{"Indie Rock", "Post-Punk"}) {
			t.Fatalf("Genres = %v, want [Indie Rock Post-Punk]", tr.Genres)
		}
		if tr.Rating != nil || tr.Year != nil || !tr.Starred || tr.TrackNumber != 3 || tr.DiscNumber != 2 || tr.DurationSeconds != 210 {
			t.Fatalf("unexpected Track fields: %+v", tr)
		}

		idx := 7
		proj := ProjectTrack(tr, []string{"id", "title", "year", "rating", "genres", "played", "starred_at", "created", "comment"}, &idx)
		raw, err := json.Marshal(proj)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		for _, nullKey := range []string{"year", "rating", "played", "created"} {
			v, exists := m[nullKey]
			if !exists || v != nil {
				t.Fatalf("key %q = (%v, exists=%v), want explicit null", nullKey, v, exists)
			}
		}
		if m["starred_at"] != "2026-02-03T04:05:06.789Z" {
			t.Fatalf("starred_at = %v, want 2026-02-03T04:05:06.789Z", m["starred_at"])
		}
		if m["index"] != float64(7) {
			t.Fatalf("index = %v, want 7", m["index"])
		}
		if m["comment"] != "" {
			t.Fatalf("comment = %v, want empty string", m["comment"])
		}
		if _, exists := m["bpm"]; exists {
			t.Fatalf("unselected field bpm should be omitted")
		}
	})

	t.Run("album empty genres serializes as empty slice and artist roles as empty slice", func(t *testing.T) {
		al := AlbumFromWire(subsonic.AlbumID3{ID: "al1", Name: "LP", SongCount: 10, Duration: 1800, UserRating: 5, Year: 2024})
		if al.Genres == nil || len(al.Genres) != 0 || al.TrackCount != 10 || al.Rating == nil || *al.Rating != 5 {
			t.Fatalf("unexpected Album: %+v", al)
		}
		projAl := ProjectAlbum(al, AlbumSlimFields)
		rawAl, _ := json.Marshal(projAl)
		var mAl map[string]any
		_ = json.Unmarshal(rawAl, &mAl)
		if g, ok := mAl["genres"].([]any); !ok || len(g) != 0 {
			t.Fatalf("album genres = %#v, want []", mAl["genres"])
		}
		if v, ok := mAl["played"]; !ok || v != nil {
			t.Fatalf("album played = (%v, %v), want explicit null", v, ok)
		}

		ar := ArtistFromWire(subsonic.ArtistID3{ID: "ar1", Name: "Artist", AlbumCount: 2})
		if ar.Roles == nil || len(ar.Roles) != 0 {
			t.Fatalf("artist Roles = %#v, want non-nil empty slice", ar.Roles)
		}
		projAr := ProjectArtist(ar, ArtistFullFields)
		rawAr, _ := json.Marshal(projAr)
		var mAr map[string]any
		_ = json.Unmarshal(rawAr, &mAr)
		if r, ok := mAr["roles"].([]any); !ok || len(r) != 0 {
			t.Fatalf("artist roles = %#v, want []", mAr["roles"])
		}
		if v, ok := mAr["starred_at"]; !ok || v != nil {
			t.Fatalf("artist starred_at = (%v, %v), want explicit null", v, ok)
		}
	})

	t.Run("playlist, folder, genre, and nullable play queue header", func(t *testing.T) {
		pl := PlaylistFromWire(subsonic.Playlist{ID: "pl1", Name: "Mix", SongCount: 2, Duration: 300, Readonly: true})
		rawPL, _ := json.Marshal(pl)
		var mPL map[string]any
		_ = json.Unmarshal(rawPL, &mPL)
		if v, ok := mPL["created"]; !ok || v != nil {
			t.Fatalf("playlist created = (%v, %v), want null", v, ok)
		}
		if f := MusicFolderFromWire(subsonic.MusicFolder{ID: "1", Name: "Main"}); f.ID != "1" || f.Name != "Main" {
			t.Fatalf("unexpected MusicFolder: %+v", f)
		}
		if g := GenreFromWire(subsonic.Genre{Value: "Rock", SongCount: 5, AlbumCount: 2}); g.Name != "Rock" || g.TrackCount != 5 || g.AlbumCount != 2 {
			t.Fatalf("unexpected Genre: %+v", g)
		}
		rawPQ, _ := json.Marshal(PlayQueueHeader{})
		var mPQ map[string]any
		_ = json.Unmarshal(rawPQ, &mPQ)
		for _, k := range []string{"current_index", "current_track_id", "position_ms", "username", "changed"} {
			if v, ok := mPQ[k]; !ok || v != nil {
				t.Fatalf("PlayQueueHeader[%q] = (%v, %v), want explicit null", k, v, ok)
			}
		}
	})
}

func TestProjectSonicTrack(t *testing.T) {
	tests := []struct {
		name       string
		similarity float64
		fields     []string
		wantNil    bool
		wantVal    float64
	}{
		{name: "positive similarity score", similarity: 0.95, fields: []string{"title"}, wantVal: 0.95},
		{name: "zero similarity preserved as numeric 0", similarity: 0.0, fields: []string{"title"}, wantVal: 0.0},
		{name: "sentinel -1 normalized to null", similarity: -1.0, fields: []string{"title"}, wantNil: true},
		{name: "negative similarity normalized to null", similarity: -0.5, fields: []string{"title"}, wantNil: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fields, err := ResolveFields(tc.fields, TrackSlimFields, TrackFullFields)
			if err != nil {
				t.Fatalf("ResolveFields: %v", err)
			}
			proj := projectSonicTrack(subsonic.SonicMatch{
				Entry:      subsonic.Child{ID: "t-1", Title: "Song"},
				Similarity: tc.similarity,
			}, fields)
			raw, err := json.Marshal(proj)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if m["id"] != "t-1" || m["title"] != "Song" {
				t.Fatalf("unexpected projected track fields: %v", m)
			}
			v, exists := m["similarity"]
			if !exists {
				t.Fatalf("similarity key missing from %v", m)
			}
			if tc.wantNil {
				if v != nil {
					t.Fatalf("similarity = %#v, want nil", v)
				}
				return
			}
			got, ok := v.(float64)
			if !ok || got != tc.wantVal {
				t.Fatalf("similarity = %#v, want %v", v, tc.wantVal)
			}
		})
	}
}

func TestProjectSimilarArtist(t *testing.T) {
	tests := []struct {
		name      string
		wireID    string
		wantID    string
		wantInLib bool
	}{
		{name: "library artist keeps id and in_library true", wireID: "ar-2", wantID: "ar-2", wantInLib: true},
		{name: "sentinel -1 normalized to empty id and in_library false", wireID: "-1", wantID: "", wantInLib: false},
		{name: "empty id yields in_library false", wireID: "", wantID: "", wantInLib: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fields, err := ResolveFields([]string{"name"}, ArtistSlimFields, ArtistFullFields)
			if err != nil {
				t.Fatalf("ResolveFields: %v", err)
			}
			proj := projectSimilarArtist(subsonic.ArtistID3{ID: tc.wireID, Name: "Similar Band"}, fields)
			if proj["id"] != tc.wantID {
				t.Fatalf("id = %q, want %q", proj["id"], tc.wantID)
			}
			if proj["name"] != "Similar Band" {
				t.Fatalf("name = %q, want Similar Band", proj["name"])
			}
			if proj["in_library"] != tc.wantInLib {
				t.Fatalf("in_library = %v, want %v", proj["in_library"], tc.wantInLib)
			}
		})
	}
}
