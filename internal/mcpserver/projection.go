package mcpserver

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

// TrackSlimFields is the default field set for list_tracks and nested track collections.
var TrackSlimFields = []string{
	"id", "title", "artist", "album", "year", "genres",
	"duration_seconds", "rating", "starred", "play_count", "played",
}

// TrackFullFields is the full allowlist for Track (and default for get_track).
var TrackFullFields = append(slices.Clone(TrackSlimFields),
	"album_id", "artist_id", "track_number", "disc_number",
	"starred_at", "created", "bpm", "comment", "sort_name",
	"music_brainz_id", "display_artist", "bit_rate", "suffix",
)

// AlbumSlimFields is the default field set for list_albums and get_artist.albums.
var AlbumSlimFields = []string{
	"id", "name", "artist", "year", "genres",
	"track_count", "duration_seconds", "rating", "starred", "play_count", "played",
}

// AlbumFullFields is the full allowlist for Album.
var AlbumFullFields = append(slices.Clone(AlbumSlimFields),
	"artist_id", "starred_at", "created", "music_brainz_id", "display_artist", "is_compilation",
)

// ArtistSlimFields is the default field set for list_artists.
var ArtistSlimFields = []string{
	"id", "name", "album_count", "rating", "starred",
}

// ArtistFullFields is the full allowlist for Artist.
var ArtistFullFields = append(slices.Clone(ArtistSlimFields),
	"starred_at", "sort_name", "music_brainz_id", "roles",
)

// ResolveFields validates requested field names against allowlist, deduplicates silently
// preserving first-seen order, and always includes "id".
func ResolveFields(requested, defaultFields, allowlist []string) ([]string, error) {
	if requested == nil {
		out := make([]string, len(defaultFields))
		copy(out, defaultFields)
		return out, nil
	}
	if len(requested) == 0 {
		return nil, fmt.Errorf("fields must not be empty; omit the parameter to use defaults")
	}

	out := make([]string, 0, len(requested)+1)
	seen := make(map[string]struct{}, len(requested)+1)
	hasID := false
	for _, f := range requested {
		if !slices.Contains(allowlist, f) {
			valid := slices.Clone(allowlist)
			slices.Sort(valid)
			return nil, fmt.Errorf("unknown field %q (valid fields: %s)", f, strings.Join(valid, ", "))
		}
		if _, ok := seen[f]; ok {
			continue
		}
		seen[f] = struct{}{}
		if f == "id" {
			hasID = true
		}
		out = append(out, f)
	}
	if !hasID {
		out = append([]string{"id"}, out...)
	}
	return out, nil
}

// ProjectTrack returns a JSON-serializable map containing only the selected fields (plus index if non-nil).
func ProjectTrack(t Track, fields []string, index *int) map[string]any {
	out := make(map[string]any, len(fields)+1)
	if index != nil {
		out["index"] = *index
	}
	for _, f := range fields {
		switch f {
		case "id":
			out["id"] = t.ID
		case "title":
			out["title"] = t.Title
		case "artist":
			out["artist"] = t.Artist
		case "artist_id":
			out["artist_id"] = t.ArtistID
		case "album":
			out["album"] = t.Album
		case "album_id":
			out["album_id"] = t.AlbumID
		case "track_number":
			out["track_number"] = t.TrackNumber
		case "disc_number":
			out["disc_number"] = t.DiscNumber
		case "year":
			out["year"] = t.Year
		case "genres":
			out["genres"] = nonNilSlice(t.Genres)
		case "duration_seconds":
			out["duration_seconds"] = t.DurationSeconds
		case "rating":
			out["rating"] = t.Rating
		case "starred":
			out["starred"] = t.Starred
		case "starred_at":
			out["starred_at"] = t.StarredAt
		case "play_count":
			out["play_count"] = t.PlayCount
		case "played":
			out["played"] = t.Played
		case "created":
			out["created"] = t.Created
		case "bpm":
			out["bpm"] = t.BPM
		case "comment":
			out["comment"] = t.Comment
		case "sort_name":
			out["sort_name"] = t.SortName
		case "music_brainz_id":
			out["music_brainz_id"] = t.MusicBrainzID
		case "display_artist":
			out["display_artist"] = t.DisplayArtist
		case "bit_rate":
			out["bit_rate"] = t.BitRate
		case "suffix":
			out["suffix"] = t.Suffix
		}
	}
	return out
}

// ProjectAlbum returns a JSON-serializable map containing only the selected fields.
func ProjectAlbum(a Album, fields []string) map[string]any {
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		switch f {
		case "id":
			out["id"] = a.ID
		case "name":
			out["name"] = a.Name
		case "artist":
			out["artist"] = a.Artist
		case "artist_id":
			out["artist_id"] = a.ArtistID
		case "year":
			out["year"] = a.Year
		case "genres":
			out["genres"] = nonNilSlice(a.Genres)
		case "track_count":
			out["track_count"] = a.TrackCount
		case "duration_seconds":
			out["duration_seconds"] = a.DurationSeconds
		case "rating":
			out["rating"] = a.Rating
		case "starred":
			out["starred"] = a.Starred
		case "starred_at":
			out["starred_at"] = a.StarredAt
		case "play_count":
			out["play_count"] = a.PlayCount
		case "played":
			out["played"] = a.Played
		case "created":
			out["created"] = a.Created
		case "music_brainz_id":
			out["music_brainz_id"] = a.MusicBrainzID
		case "display_artist":
			out["display_artist"] = a.DisplayArtist
		case "is_compilation":
			out["is_compilation"] = a.IsCompilation
		}
	}
	return out
}

// ProjectArtist returns a JSON-serializable map containing only the selected fields.
func ProjectArtist(a Artist, fields []string) map[string]any {
	out := make(map[string]any, len(fields))
	for _, f := range fields {
		switch f {
		case "id":
			out["id"] = a.ID
		case "name":
			out["name"] = a.Name
		case "album_count":
			out["album_count"] = a.AlbumCount
		case "rating":
			out["rating"] = a.Rating
		case "starred":
			out["starred"] = a.Starred
		case "starred_at":
			out["starred_at"] = a.StarredAt
		case "sort_name":
			out["sort_name"] = a.SortName
		case "music_brainz_id":
			out["music_brainz_id"] = a.MusicBrainzID
		case "roles":
			out["roles"] = nonNilSlice(a.Roles)
		}
	}
	return out
}

// ProjectSonicTrack returns a flat projected Track map with similarity (wire values < 0 normalized to nil).
func ProjectSonicTrack(m subsonic.SonicMatch, fields []string) map[string]any {
	out := ProjectTrack(TrackFromWire(m.Entry), fields, nil)
	if m.Similarity < 0 {
		out["similarity"] = nil
	} else {
		out["similarity"] = m.Similarity
	}
	return out
}

// ProjectSimilarArtist returns a projected Artist map with in_library, normalizing sentinel ID "-1" to "".
func ProjectSimilarArtist(w subsonic.ArtistID3, fields []string) map[string]any {
	inLibrary := w.ID != "" && w.ID != "-1"
	if !inLibrary {
		w.ID = ""
	}
	out := ProjectArtist(ArtistFromWire(w), fields)
	out["in_library"] = inLibrary
	return out
}

func nonNilSlice(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}
