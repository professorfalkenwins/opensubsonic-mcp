// Package mcpserver implements canonical domain mapping, query planning, and MCP tool handlers.
package mcpserver

import (
	"strings"

	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

// MusicFolder represents a library music folder.
type MusicFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Genre represents a library genre summary (without an id field).
type Genre struct {
	Name       string `json:"name"`
	TrackCount int    `json:"track_count"`
	AlbumCount int    `json:"album_count"`
}

// ExtensionInfo describes an advertised OpenSubsonic extension.
type ExtensionInfo struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

// ServerInfo represents the output of get_server_info.
type ServerInfo struct {
	Type            string          `json:"type"`
	ServerVersion   string          `json:"server_version"`
	SubsonicVersion string          `json:"subsonic_version"`
	OpenSubsonic    bool            `json:"open_subsonic"`
	Extensions      []ExtensionInfo `json:"extensions"`
}

// ScanStatus represents the output of get_scan_status.
type ScanStatus struct {
	Scanning bool  `json:"scanning"`
	Count    int64 `json:"count"`
}

// Track is the canonical representation of an OpenSubsonic child/song/entry.
type Track struct {
	ID              string                `json:"id"`
	Title           string                `json:"title"`
	Artist          string                `json:"artist"`
	ArtistID        string                `json:"artist_id"`
	Album           string                `json:"album"`
	AlbumID         string                `json:"album_id"`
	TrackNumber     int                   `json:"track_number"`
	DiscNumber      int                   `json:"disc_number"`
	Year            *int                  `json:"year"`
	Genres          []string              `json:"genres"`
	DurationSeconds int                   `json:"duration_seconds"`
	Rating          *int                  `json:"rating"`
	Starred         bool                  `json:"starred"`
	StarredAt       subsonic.OptionalTime `json:"starred_at"`
	PlayCount       int                   `json:"play_count"`
	Played          subsonic.OptionalTime `json:"played"`
	Created         subsonic.OptionalTime `json:"created"`
	BPM             int                   `json:"bpm"`
	Comment         string                `json:"comment"`
	SortName        string                `json:"sort_name"`
	MusicBrainzID   string                `json:"music_brainz_id"`
	DisplayArtist   string                `json:"display_artist"`
	BitRate         int                   `json:"bit_rate"`
	Suffix          string                `json:"suffix"`
}

// Album is the canonical representation of an OpenSubsonic albumID3.
type Album struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Artist          string                `json:"artist"`
	ArtistID        string                `json:"artist_id"`
	Year            *int                  `json:"year"`
	Genres          []string              `json:"genres"`
	TrackCount      int                   `json:"track_count"`
	DurationSeconds int                   `json:"duration_seconds"`
	Rating          *int                  `json:"rating"`
	Starred         bool                  `json:"starred"`
	StarredAt       subsonic.OptionalTime `json:"starred_at"`
	PlayCount       int                   `json:"play_count"`
	Played          subsonic.OptionalTime `json:"played"`
	Created         subsonic.OptionalTime `json:"created"`
	MusicBrainzID   string                `json:"music_brainz_id"`
	DisplayArtist   string                `json:"display_artist"`
	IsCompilation   bool                  `json:"is_compilation"`
}

// Artist is the canonical representation of an OpenSubsonic artistID3.
type Artist struct {
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	AlbumCount    int                   `json:"album_count"`
	Rating        *int                  `json:"rating"`
	Starred       bool                  `json:"starred"`
	StarredAt     subsonic.OptionalTime `json:"starred_at"`
	SortName      string                `json:"sort_name"`
	MusicBrainzID string                `json:"music_brainz_id"`
	Roles         []string              `json:"roles"`
}

// Playlist is the canonical header/summary representation of an OpenSubsonic playlist.
type Playlist struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Comment         string                `json:"comment"`
	Owner           string                `json:"owner"`
	Public          bool                  `json:"public"`
	Readonly        bool                  `json:"readonly"`
	TrackCount      int                   `json:"track_count"`
	DurationSeconds int                   `json:"duration_seconds"`
	Created         subsonic.OptionalTime `json:"created"`
	Changed         subsonic.OptionalTime `json:"changed"`
}

// PlayQueueHeader is the canonical header representation of an OpenSubsonic play queue.
type PlayQueueHeader struct {
	CurrentIndex   *int                  `json:"current_index"`
	CurrentTrackID *string               `json:"current_track_id"`
	PositionMS     *int64                `json:"position_ms"`
	Username       *string               `json:"username"`
	Changed        subsonic.OptionalTime `json:"changed"`
}

// MusicFolderFromWire converts a wire MusicFolder.
func MusicFolderFromWire(w subsonic.MusicFolder) MusicFolder {
	return MusicFolder{ID: string(w.ID), Name: w.Name}
}

// GenreFromWire converts a wire Genre.
func GenreFromWire(w subsonic.Genre) Genre {
	return Genre{Name: w.Value, TrackCount: w.SongCount, AlbumCount: w.AlbumCount}
}

// ServerInfoFromWire converts a wire ServerInfo.
func ServerInfoFromWire(w subsonic.ServerInfo) ServerInfo {
	exts := make([]ExtensionInfo, 0, len(w.Extensions))
	for _, e := range w.Extensions {
		vs := make([]int, len(e.Versions))
		copy(vs, e.Versions)
		exts = append(exts, ExtensionInfo{Name: e.Name, Versions: vs})
	}
	return ServerInfo{
		Type:            w.Type,
		ServerVersion:   w.ServerVersion,
		SubsonicVersion: w.SubsonicVersion,
		OpenSubsonic:    w.OpenSubsonic,
		Extensions:      exts,
	}
}

// ScanStatusFromWire converts a wire ScanStatus.
func ScanStatusFromWire(w subsonic.ScanStatus) ScanStatus {
	var count int64
	if w.Count != nil {
		count = *w.Count
	}
	return ScanStatus{Scanning: w.Scanning, Count: count}
}

// TrackFromWire converts a wire Child into a canonical Track.
func TrackFromWire(w subsonic.Child) Track {
	return Track{
		ID:              w.ID,
		Title:           w.Title,
		Artist:          w.Artist,
		ArtistID:        w.ArtistID,
		Album:           w.Album,
		AlbumID:         w.AlbumID,
		TrackNumber:     w.Track,
		DiscNumber:      w.DiscNumber,
		Year:            intPtrNonZero(w.Year),
		Genres:          mergeGenres(w.Genres, w.Genre),
		DurationSeconds: w.Duration,
		Rating:          intPtrNonZero(w.UserRating),
		Starred:         w.Starred.Time != nil,
		StarredAt:       w.Starred,
		PlayCount:       w.PlayCount,
		Played:          w.Played,
		Created:         w.Created,
		BPM:             w.BPM,
		Comment:         w.Comment,
		SortName:        w.SortName,
		MusicBrainzID:   w.MusicBrainzID,
		DisplayArtist:   w.DisplayArtist,
		BitRate:         w.BitRate,
		Suffix:          w.Suffix,
	}
}

// AlbumFromWire converts a wire AlbumID3 into a canonical Album.
func AlbumFromWire(w subsonic.AlbumID3) Album {
	return Album{
		ID:              w.ID,
		Name:            w.Name,
		Artist:          w.Artist,
		ArtistID:        w.ArtistID,
		Year:            intPtrNonZero(w.Year),
		Genres:          mergeGenres(w.Genres, w.Genre),
		TrackCount:      w.SongCount,
		DurationSeconds: w.Duration,
		Rating:          intPtrNonZero(w.UserRating),
		Starred:         w.Starred.Time != nil,
		StarredAt:       w.Starred,
		PlayCount:       w.PlayCount,
		Played:          w.Played,
		Created:         w.Created,
		MusicBrainzID:   w.MusicBrainzID,
		DisplayArtist:   w.DisplayArtist,
		IsCompilation:   w.IsCompilation,
	}
}

// ArtistFromWire converts a wire ArtistID3 into a canonical Artist.
func ArtistFromWire(w subsonic.ArtistID3) Artist {
	roles := make([]string, len(w.Roles))
	copy(roles, w.Roles)
	return Artist{
		ID:            w.ID,
		Name:          w.Name,
		AlbumCount:    w.AlbumCount,
		Rating:        intPtrNonZero(w.UserRating),
		Starred:       w.Starred.Time != nil,
		StarredAt:     w.Starred,
		SortName:      w.SortName,
		MusicBrainzID: w.MusicBrainzID,
		Roles:         roles,
	}
}

// PlaylistFromWire converts a wire Playlist header into a canonical Playlist.
func PlaylistFromWire(w subsonic.Playlist) Playlist {
	return Playlist{
		ID:              w.ID,
		Name:            w.Name,
		Comment:         w.Comment,
		Owner:           w.Owner,
		Public:          w.Public,
		Readonly:        w.Readonly,
		TrackCount:      w.SongCount,
		DurationSeconds: w.Duration,
		Created:         w.Created,
		Changed:         w.Changed,
	}
}

func intPtrNonZero(v int) *int {
	if v == 0 {
		return nil
	}
	cp := v
	return &cp
}

func mergeGenres(structured []subsonic.ItemGenre, legacy string) []string {
	out := make([]string, 0, len(structured)+1)
	seen := make(map[string]struct{}, len(structured)+1)
	add := func(g string) {
		trimmed := strings.TrimSpace(g)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
	}
	for _, g := range structured {
		add(g.Name)
	}
	add(legacy)
	return out
}
