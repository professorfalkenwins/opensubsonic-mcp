package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

type getTrackInput struct {
	TrackID string   `json:"track_id" jsonschema:"OpenSubsonic track ID"`
	Fields  []string `json:"fields,omitempty" jsonschema:"Selectable Track fields (omit for full default)"`
}

type baseListInput struct {
	Query              string   `json:"query,omitempty" jsonschema:"Free-text search query"`
	Starred            *bool    `json:"starred,omitempty" jsonschema:"Filter by starred state"`
	MinRating          *int     `json:"min_rating,omitempty" jsonschema:"Minimum user rating (1-5)"`
	MinRatingOrStarred *int     `json:"min_rating_or_starred,omitempty" jsonschema:"Minimum user rating (1-5) OR starred=true"`
	MusicFolderID      *string  `json:"music_folder_id,omitempty" jsonschema:"Override OPENSUBSONIC_MUSIC_FOLDER_ID (empty string clears default)"`
	Limit              *int     `json:"limit,omitempty" jsonschema:"Maximum items to return (default 50; offset + limit <= 500)"`
	Offset             int      `json:"offset,omitempty" jsonschema:"Result offset (default 0; disallowed for random)"`
	Fields             []string `json:"fields,omitempty" jsonschema:"Selectable entity fields (omit for slim default)"`
}

func (in baseListInput) toCommon(sortBy string) CommonFilterParams {
	return CommonFilterParams{
		Query:              in.Query,
		Starred:            in.Starred,
		MinRating:          in.MinRating,
		MinRatingOrStarred: in.MinRatingOrStarred,
		MusicFolderID:      in.MusicFolderID,
		SortBy:             sortBy,
		Limit:              in.Limit,
		Offset:             in.Offset,
		Fields:             in.Fields,
	}
}

type mediaListInput struct {
	baseListInput
	ArtistID          string   `json:"artist_id,omitempty" jsonschema:"Filter by artist ID (album-artist releases only on list_tracks artist route)"`
	MinPlayCount      *int     `json:"min_play_count,omitempty" jsonschema:"Minimum play count (>= 0)"`
	PlayedState       string   `json:"played_state,omitempty" jsonschema:"any, played, or unplayed"`
	PlayedBefore      string   `json:"played_before,omitempty" jsonschema:"YYYY-MM-DD (UTC inclusive) or RFC 3339 upper bound"`
	PlayedAfter       string   `json:"played_after,omitempty" jsonschema:"YYYY-MM-DD (UTC inclusive) or RFC 3339 lower bound"`
	IncludeNullPlayed bool     `json:"include_null_played,omitempty" jsonschema:"Include played==null items when played_before is set"`
	Genres            []string `json:"genres,omitempty" jsonschema:"Case-insensitive OR genre filters"`
	MinYear           *int     `json:"min_year,omitempty" jsonschema:"Minimum release year (>= 0)"`
	MaxYear           *int     `json:"max_year,omitempty" jsonschema:"Maximum release year (>= 0)"`
}

func (in mediaListInput) toCommon(albumID, sortBy string) CommonFilterParams {
	p := in.baseListInput.toCommon(sortBy)
	p.ArtistID = in.ArtistID
	p.AlbumID = albumID
	p.MinPlayCount = in.MinPlayCount
	p.PlayedState = in.PlayedState
	p.PlayedBefore = in.PlayedBefore
	p.PlayedAfter = in.PlayedAfter
	p.IncludeNullPlayed = in.IncludeNullPlayed
	p.Genres = in.Genres
	p.MinYear = in.MinYear
	p.MaxYear = in.MaxYear
	return p
}

type listTracksInput struct {
	mediaListInput
	AlbumID string `json:"album_id,omitempty" jsonschema:"Filter by album ID"`
	SortBy  string `json:"sort_by,omitempty" jsonschema:"Sort key (played_asc, played_desc, play_count_asc, play_count_desc, rating_desc, rating_asc, starred_at_desc, year_desc, year_asc, title_asc, random)"`
}

type getAlbumInput struct {
	AlbumID     string   `json:"album_id" jsonschema:"OpenSubsonic album ID"`
	TrackFields []string `json:"track_fields,omitempty" jsonschema:"Selectable fields for nested tracks (omit for slim default)"`
}

type listAlbumsInput struct {
	mediaListInput
	SortBy string `json:"sort_by,omitempty" jsonschema:"Sort key (played_asc, played_desc, play_count_asc, play_count_desc, rating_desc, rating_asc, starred_at_desc, year_desc, year_asc, name_asc, random)"`
}

type getArtistInput struct {
	ArtistID    string   `json:"artist_id" jsonschema:"OpenSubsonic artist ID"`
	AlbumFields []string `json:"album_fields,omitempty" jsonschema:"Selectable fields for nested albums (omit for slim default)"`
}

type listArtistsInput struct {
	baseListInput
	SortBy string `json:"sort_by,omitempty" jsonschema:"Sort key (name_asc, album_count_desc, rating_desc, starred_at_desc, random)"`
}

type getPlaylistInput struct {
	PlaylistID  string   `json:"playlist_id" jsonschema:"OpenSubsonic playlist ID"`
	TrackFields []string `json:"track_fields,omitempty" jsonschema:"Selectable fields for nested tracks (omit for slim default)"`
	Limit       *int     `json:"limit,omitempty" jsonschema:"Maximum tracks to return (default 50, max 500)"`
	Offset      int      `json:"offset,omitempty" jsonschema:"Track offset (default 0)"`
}

type listPlaylistsInput struct {
	Limit  *int `json:"limit,omitempty" jsonschema:"Maximum playlists to return (default 50, max 500)"`
	Offset int  `json:"offset,omitempty" jsonschema:"Playlist offset (default 0)"`
}

type getPlayQueueInput struct {
	TrackFields []string `json:"track_fields,omitempty" jsonschema:"Selectable fields for nested tracks (omit for slim default)"`
	Limit       *int     `json:"limit,omitempty" jsonschema:"Maximum tracks to return (default 50, max 500)"`
	Offset      int      `json:"offset,omitempty" jsonschema:"Track offset (default 0)"`
}

type getSimilarTracksInput struct {
	TrackID  string   `json:"track_id,omitempty" jsonschema:"Seed track ID (mutually exclusive with album_id and artist_id; routes to getSimilarSongs)"`
	AlbumID  string   `json:"album_id,omitempty" jsonschema:"Seed album ID (mutually exclusive with track_id and artist_id; routes to getSimilarSongs)"`
	ArtistID string   `json:"artist_id,omitempty" jsonschema:"Seed artist ID (mutually exclusive with track_id and album_id; routes to getSimilarSongs2)"`
	Count    *int     `json:"count,omitempty" jsonschema:"Maximum similar tracks to return (default 50, 1-500)"`
	Fields   []string `json:"fields,omitempty" jsonschema:"Selectable Track fields (omit for slim default)"`
}

type getArtistInfoInput struct {
	ArtistID          string   `json:"artist_id" jsonschema:"OpenSubsonic artist ID"`
	Count             *int     `json:"count,omitempty" jsonschema:"Maximum similar artists to return (default 20, 0-500)"`
	IncludeNotPresent bool     `json:"include_not_present,omitempty" jsonschema:"Include similar artists not present in the local library (default false)"`
	ArtistFields      []string `json:"artist_fields,omitempty" jsonschema:"Selectable Artist fields for similar_artists (omit for slim default)"`
}

type getTopTracksInput struct {
	ArtistID string   `json:"artist_id,omitempty" jsonschema:"Artist ID (mutually exclusive with artist; uses topSongsByArtistId when supported)"`
	Artist   string   `json:"artist,omitempty" jsonschema:"Artist name (mutually exclusive with artist_id)"`
	Count    *int     `json:"count,omitempty" jsonschema:"Maximum top tracks to return (default 50, 1-500)"`
	Fields   []string `json:"fields,omitempty" jsonschema:"Selectable Track fields (omit for slim default)"`
}

type getSonicSimilarTracksInput struct {
	TrackID string   `json:"track_id" jsonschema:"Seed track ID"`
	Count   *int     `json:"count,omitempty" jsonschema:"Maximum similar tracks to return (default 10, 1-500)"`
	Fields  []string `json:"fields,omitempty" jsonschema:"Selectable Track fields (omit for slim default)"`
}

type getSonicPathInput struct {
	StartTrackID string   `json:"start_track_id" jsonschema:"Starting track ID"`
	EndTrackID   string   `json:"end_track_id" jsonschema:"Ending track ID"`
	Count        *int     `json:"count,omitempty" jsonschema:"Maximum tracks in the path (default 25, 1-500)"`
	Fields       []string `json:"fields,omitempty" jsonschema:"Selectable Track fields (omit for slim default)"`
}

type discoveryTracksResult struct {
	Items    []map[string]any `json:"items"`
	Returned int              `json:"returned"`
	Route    string           `json:"route"`
	Warnings []string         `json:"warnings,omitempty"`
}

type artistInfoResult struct {
	ArtistID       string           `json:"artist_id"`
	Biography      string           `json:"biography"`
	MusicBrainzID  string           `json:"music_brainz_id"`
	LastFMURL      string           `json:"last_fm_url"`
	SimilarArtists []map[string]any `json:"similar_artists"`
	Route          string           `json:"route"`
	Warnings       []string         `json:"warnings,omitempty"`
}

func (s *Server) registerReadTools() {
	ro := annotations(true, false, true, false)
	playedStateValues := []string{"any", "played", "unplayed"}

	mcp.AddTool[emptyInput, any](s.mcp, &mcp.Tool{
		Name:        "get_server_info",
		Description: "Reports server type, version, OpenSubsonic status, and advertised extensions (runs live ping and extension probe).",
		Annotations: ro,
	}, s.handleGetServerInfo)

	mcp.AddTool[emptyInput, any](s.mcp, &mcp.Tool{
		Name:        "list_music_folders",
		Description: "Lists valid music_folder_id values for scoped library queries.",
		Annotations: ro,
	}, s.handleListMusicFolders)

	mcp.AddTool[emptyInput, any](s.mcp, &mcp.Tool{
		Name:        "list_genres",
		Description: "Lists available library genres with track and album counts.",
		Annotations: ro,
	}, s.handleListGenres)

	mcp.AddTool[getTrackInput, any](s.mcp, &mcp.Tool{
		Name:        "get_track",
		Description: "Returns a single track with selectable fields (full default).",
		InputSchema: schemaFor[getTrackInput](withFieldsSchema("fields", "track", TrackFullFields, TrackFullFields, "id")),
		Annotations: ro,
	}, s.handleGetTrack)

	mcp.AddTool[listTracksInput, any](s.mcp, &mcp.Tool{
		Name:        "list_tracks",
		Description: "Queries tracks using compound filters, bounded sorting, selectable fields, and pagination.",
		InputSchema: schemaFor[listTracksInput](
			withFieldsSchema("fields", "track", TrackSlimFields, TrackFullFields, "id"),
			withStringEnum("sort_by", trackSortValues),
			withStringEnum("played_state", playedStateValues),
		),
		Annotations: ro,
	}, s.handleListTracks)

	mcp.AddTool[getAlbumInput, any](s.mcp, &mcp.Tool{
		Name:        "get_album",
		Description: "Returns a full album header and its tracks with selectable track_fields (slim default).",
		InputSchema: schemaFor[getAlbumInput](withFieldsSchema("track_fields", "track", TrackSlimFields, TrackFullFields, "id")),
		Annotations: ro,
	}, s.handleGetAlbum)

	mcp.AddTool[listAlbumsInput, any](s.mcp, &mcp.Tool{
		Name:        "list_albums",
		Description: "Queries albums using compound filters, bounded sorting, selectable fields, and pagination.",
		InputSchema: schemaFor[listAlbumsInput](
			withFieldsSchema("fields", "album", AlbumSlimFields, AlbumFullFields, "id"),
			withStringEnum("sort_by", albumSortValues),
			withStringEnum("played_state", playedStateValues),
		),
		Annotations: ro,
	}, s.handleListAlbums)

	mcp.AddTool[getArtistInput, any](s.mcp, &mcp.Tool{
		Name:        "get_artist",
		Description: "Returns full artist details and albums with selectable album_fields (slim default).",
		InputSchema: schemaFor[getArtistInput](withFieldsSchema("album_fields", "album", AlbumSlimFields, AlbumFullFields, "id")),
		Annotations: ro,
	}, s.handleGetArtist)

	mcp.AddTool[listArtistsInput, any](s.mcp, &mcp.Tool{
		Name:        "list_artists",
		Description: "Queries ID3 artists (including compilation/track artists) with selectable fields and pagination.",
		InputSchema: schemaFor[listArtistsInput](
			withFieldsSchema("fields", "artist", ArtistSlimFields, ArtistFullFields, "id"),
			withStringEnum("sort_by", artistSortValues),
		),
		Annotations: ro,
	}, s.handleListArtists)

	mcp.AddTool[getPlaylistInput, any](s.mcp, &mcp.Tool{
		Name:        "get_playlist",
		Description: "Returns full playlist metadata (including readonly) and paginated tracks with 0-based global index.",
		InputSchema: schemaFor[getPlaylistInput](withFieldsSchema("track_fields", "track", TrackSlimFields, TrackFullFields, "id and index")),
		Annotations: ro,
	}, s.handleGetPlaylist)

	mcp.AddTool[listPlaylistsInput, any](s.mcp, &mcp.Tool{
		Name:        "list_playlists",
		Description: "Returns paginated playlist summaries.",
		Annotations: ro,
	}, s.handleListPlaylists)

	mcp.AddTool[getPlayQueueInput, any](s.mcp, &mcp.Tool{
		Name:        "get_play_queue",
		Description: "Returns the saved cross-device play queue header and paginated tracks with 0-based global index.",
		InputSchema: schemaFor[getPlayQueueInput](withFieldsSchema("track_fields", "track", TrackSlimFields, TrackFullFields, "id and index")),
		Annotations: ro,
	}, s.handleGetPlayQueue)

	mcp.AddTool[emptyInput, any](s.mcp, &mcp.Tool{
		Name:        "get_scan_status",
		Description: "Returns whether a library scan is active and the total indexed item count.",
		Annotations: ro,
	}, s.handleGetScanStatus)

	mcp.AddTool[getSimilarTracksInput, any](s.mcp, &mcp.Tool{
		Name:        "get_similar_tracks",
		Description: "Returns tracks similar to a track, album, or artist using server-side similarity (routes artist_id to getSimilarSongs2 and track_id/album_id to getSimilarSongs).",
		Annotations: ro,
	}, s.handleGetSimilarTracks)

	mcp.AddTool[getArtistInfoInput, any](s.mcp, &mcp.Tool{
		Name:        "get_artist_info",
		Description: "Returns artist biography, external identifiers, and similar artists (omitting image URLs; normalizes non-library sentinel ID \"-1\" to \"\").",
		Annotations: ro,
	}, s.handleGetArtistInfo)

	mcp.AddTool[getTopTracksInput, any](s.mcp, &mcp.Tool{
		Name:        "get_top_tracks",
		Description: "Returns an artist's top tracks by artist_id (via topSongsByArtistId or getArtist fallback) or artist name.",
		Annotations: ro,
	}, s.handleGetTopTracks)

	mcp.AddTool[getSonicSimilarTracksInput, any](s.mcp, &mcp.Tool{
		Name:        "get_sonic_similar_tracks",
		Description: "Returns tracks sonically similar to a track with normalized similarity scores (requires sonicSimilarity v1).",
		Annotations: ro,
	}, s.handleGetSonicSimilarTracks)

	mcp.AddTool[getSonicPathInput, any](s.mcp, &mcp.Tool{
		Name:        "get_sonic_path",
		Description: "Returns a sonic path of tracks between start_track_id and end_track_id with normalized similarity scores (requires sonicSimilarity v1).",
		Annotations: ro,
	}, s.handleGetSonicPath)
}

func (s *Server) handleGetServerInfo(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "ping+getOpenSubsonicExtensions", upstreamCalls: 2, pagesScanned: 1}
	info, err := s.client.GetServerInfo(ctx)
	s.logCall("get_server_info", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	return jsonResult(ServerInfoFromWire(*info))
}

func (s *Server) handleListMusicFolders(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getMusicFolders", upstreamCalls: 1, pagesScanned: 1}
	raw, err := s.client.GetMusicFolders(ctx)
	if err == nil {
		m.itemsScanned = len(raw)
		m.itemsMatched = len(raw)
	}
	s.logCall("list_music_folders", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	folders := make([]MusicFolder, 0, len(raw))
	for _, f := range raw {
		folders = append(folders, MusicFolderFromWire(f))
	}
	return jsonResult(map[string]any{"folders": folders})
}

func (s *Server) handleListGenres(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getGenres", upstreamCalls: 1, pagesScanned: 1}
	raw, err := s.client.GetGenres(ctx)
	if err == nil {
		m.itemsScanned = len(raw)
		m.itemsMatched = len(raw)
	}
	s.logCall("list_genres", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	genres := make([]Genre, 0, len(raw))
	for _, g := range raw {
		genres = append(genres, GenreFromWire(g))
	}
	return jsonResult(map[string]any{"genres": genres})
}

func (s *Server) handleGetTrack(ctx context.Context, _ *mcp.CallToolRequest, in getTrackInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getSong"}
	if strings.TrimSpace(in.TrackID) == "" {
		return errResult("track_id must not be empty or whitespace")
	}
	fields, err := ResolveFields(in.Fields, TrackFullFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}
	m.upstreamCalls = 1
	m.pagesScanned = 1
	song, err := s.client.GetSong(ctx, in.TrackID)
	if err == nil && song != nil {
		m.itemsScanned = 1
		m.itemsMatched = 1
	}
	s.logCall("get_track", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	if song == nil {
		return errResult("track not found")
	}
	return jsonResult(ProjectTrack(TrackFromWire(*song), fields, nil))
}

func (s *Server) runListQuery(tool string, fn func() (PageResult, QueryStats, error)) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	res, stats, err := fn()
	s.logCall(tool, start, callMetrics{
		route:         stats.Route,
		upstreamCalls: stats.UpstreamCalls,
		pagesScanned:  stats.PagesScanned,
		itemsScanned:  stats.ItemsScanned,
		itemsMatched:  stats.ItemsMatched,
	}, err)
	if err != nil {
		return errResult(err.Error())
	}
	return jsonResult(res)
}

func (s *Server) handleListTracks(ctx context.Context, req *mcp.CallToolRequest, in listTracksInput) (*mcp.CallToolResult, any, error) {
	return s.runListQuery("list_tracks", func() (PageResult, QueryStats, error) {
		return s.engine.ListTracks(ctx, in.toCommon(in.AlbumID, in.SortBy), makeProgressFunc(ctx, req))
	})
}

func (s *Server) handleGetAlbum(ctx context.Context, _ *mcp.CallToolRequest, in getAlbumInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getAlbum"}
	if strings.TrimSpace(in.AlbumID) == "" {
		return errResult("album_id must not be empty or whitespace")
	}
	fields, err := ResolveFields(in.TrackFields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}
	m.upstreamCalls = 1
	m.pagesScanned = 1
	al, err := s.client.GetAlbum(ctx, in.AlbumID)
	if err == nil && al != nil {
		m.itemsScanned = len(al.Song)
		m.itemsMatched = len(al.Song)
	}
	s.logCall("get_album", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	if al == nil {
		return errResult("album not found")
	}
	tracks := make([]map[string]any, 0, len(al.Song))
	for _, sg := range al.Song {
		tracks = append(tracks, ProjectTrack(TrackFromWire(sg), fields, nil))
	}
	return jsonResult(struct {
		Album
		Tracks []map[string]any `json:"tracks"`
	}{
		Album:  AlbumFromWire(*al),
		Tracks: tracks,
	})
}

func (s *Server) handleListAlbums(ctx context.Context, req *mcp.CallToolRequest, in listAlbumsInput) (*mcp.CallToolResult, any, error) {
	return s.runListQuery("list_albums", func() (PageResult, QueryStats, error) {
		return s.engine.ListAlbums(ctx, in.toCommon("", in.SortBy), makeProgressFunc(ctx, req))
	})
}

func (s *Server) handleGetArtist(ctx context.Context, _ *mcp.CallToolRequest, in getArtistInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getArtist"}
	if strings.TrimSpace(in.ArtistID) == "" {
		return errResult("artist_id must not be empty or whitespace")
	}
	fields, err := ResolveFields(in.AlbumFields, AlbumSlimFields, AlbumFullFields)
	if err != nil {
		return errResult(err.Error())
	}
	m.upstreamCalls = 1
	m.pagesScanned = 1
	ar, err := s.client.GetArtist(ctx, in.ArtistID)
	if err == nil && ar != nil {
		m.itemsScanned = len(ar.Album)
		m.itemsMatched = len(ar.Album)
	}
	s.logCall("get_artist", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	if ar == nil {
		return errResult("artist not found")
	}
	albums := make([]map[string]any, 0, len(ar.Album))
	for _, al := range ar.Album {
		albums = append(albums, ProjectAlbum(AlbumFromWire(al), fields))
	}
	return jsonResult(struct {
		Artist
		Albums []map[string]any `json:"albums"`
	}{
		Artist: ArtistFromWire(*ar),
		Albums: albums,
	})
}

func (s *Server) handleListArtists(ctx context.Context, req *mcp.CallToolRequest, in listArtistsInput) (*mcp.CallToolResult, any, error) {
	return s.runListQuery("list_artists", func() (PageResult, QueryStats, error) {
		return s.engine.ListArtists(ctx, in.toCommon(in.SortBy), makeProgressFunc(ctx, req))
	})
}

func (s *Server) handleGetPlaylist(ctx context.Context, _ *mcp.CallToolRequest, in getPlaylistInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getPlaylist"}
	if strings.TrimSpace(in.PlaylistID) == "" {
		return errResult("playlist_id must not be empty or whitespace")
	}
	limit, offset, err := validateCollectionPage(in.Limit, in.Offset)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.TrackFields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}
	m.upstreamCalls = 1
	m.pagesScanned = 1
	pl, err := s.client.GetPlaylist(ctx, in.PlaylistID)
	if err == nil && pl != nil {
		m.itemsScanned = len(pl.Entry)
		m.itemsMatched = len(pl.Entry)
	}
	s.logCall("get_playlist", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	if pl == nil {
		return errResult("playlist not found")
	}
	return jsonResult(struct {
		Playlist
		Tracks PageResult `json:"tracks"`
	}{
		Playlist: PlaylistFromWire(*pl),
		Tracks:   paginateTracks(pl.Entry, fields, limit, offset, "getPlaylist"),
	})
}

func (s *Server) handleListPlaylists(ctx context.Context, _ *mcp.CallToolRequest, in listPlaylistsInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getPlaylists"}
	limit, offset, err := validateCollectionPage(in.Limit, in.Offset)
	if err != nil {
		return errResult(err.Error())
	}
	m.upstreamCalls = 1
	m.pagesScanned = 1
	raw, err := s.client.GetPlaylists(ctx)
	if err == nil {
		m.itemsScanned = len(raw)
		m.itemsMatched = len(raw)
	}
	s.logCall("list_playlists", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}

	total := len(raw)
	startIdx := min(offset, total)
	endIdx := min(startIdx+limit, total)
	items := make([]Playlist, 0, endIdx-startIdx)
	for _, pl := range raw[startIdx:endIdx] {
		items = append(items, PlaylistFromWire(pl))
	}
	return jsonResult(struct {
		Items        []Playlist `json:"items"`
		Returned     int        `json:"returned"`
		Limit        int        `json:"limit"`
		Offset       int        `json:"offset"`
		HasMore      bool       `json:"has_more"`
		ScannedCount int        `json:"scanned_count"`
		Route        string     `json:"route"`
		Total        int        `json:"total"`
	}{
		Items:        items,
		Returned:     len(items),
		Limit:        limit,
		Offset:       offset,
		HasMore:      endIdx < total,
		ScannedCount: total,
		Route:        "getPlaylists",
		Total:        total,
	})
}

func (s *Server) handleGetPlayQueue(ctx context.Context, _ *mcp.CallToolRequest, in getPlayQueueInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	limit, offset, err := validateCollectionPage(in.Limit, in.Offset)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.TrackFields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}

	caps, err := s.client.Capabilities(ctx)
	if err != nil {
		s.logCall("get_play_queue", start, callMetrics{route: "getOpenSubsonicExtensions", upstreamCalls: 1}, err)
		return errResult(err.Error())
	}

	route := "getPlayQueue"
	var pq *subsonic.PlayQueue
	if caps.IndexBasedQueue {
		route = "getPlayQueueByIndex"
		pq, err = s.client.GetPlayQueueByIndex(ctx)
	} else {
		pq, err = s.client.GetPlayQueue(ctx)
	}
	m := callMetrics{route: route, upstreamCalls: 1, pagesScanned: 1}

	var apiErr *subsonic.APIError
	if errors.As(err, &apiErr) && apiErr.Code == 70 {
		pq = nil
		err = nil
	}
	if err == nil && pq != nil {
		m.itemsScanned = len(pq.Entry)
		m.itemsMatched = len(pq.Entry)
	}
	s.logCall("get_play_queue", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}

	if pq == nil {
		total := 0
		return jsonResult(struct {
			PlayQueueHeader
			Tracks PageResult `json:"tracks"`
		}{
			PlayQueueHeader: PlayQueueHeader{},
			Tracks: PageResult{
				Items:        []map[string]any{},
				Returned:     0,
				Limit:        limit,
				Offset:       offset,
				HasMore:      false,
				ScannedCount: 0,
				Route:        route,
				Total:        &total,
			},
		})
	}

	header := PlayQueueHeader{
		PositionMS: pq.Position,
		Username:   pq.Username,
		Changed:    pq.Changed,
	}
	if caps.IndexBasedQueue {
		header.CurrentIndex = pq.CurrentIndex
		if pq.CurrentIndex != nil && *pq.CurrentIndex >= 0 && *pq.CurrentIndex < len(pq.Entry) {
			id := pq.Entry[*pq.CurrentIndex].ID
			header.CurrentTrackID = &id
		}
	} else if pq.Current != nil {
		header.CurrentTrackID = pq.Current
		for i, entry := range pq.Entry {
			if entry.ID == *pq.Current {
				idx := i
				header.CurrentIndex = &idx
				break
			}
		}
	}

	return jsonResult(struct {
		PlayQueueHeader
		Tracks PageResult `json:"tracks"`
	}{
		PlayQueueHeader: header,
		Tracks:          paginateTracks(pq.Entry, fields, limit, offset, route),
	})
}

func (s *Server) handleGetScanStatus(ctx context.Context, _ *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	m := callMetrics{route: "getScanStatus", upstreamCalls: 1, pagesScanned: 1}
	st, err := s.client.GetScanStatus(ctx)
	s.logCall("get_scan_status", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	if st == nil {
		return jsonResult(ScanStatus{})
	}
	return jsonResult(ScanStatusFromWire(*st))
}

func paginateTracks(entries []subsonic.Child, fields []string, limit, offset int, route string) PageResult {
	total := len(entries)
	startIdx := min(offset, total)
	endIdx := min(startIdx+limit, total)
	items := make([]map[string]any, 0, endIdx-startIdx)
	for i := startIdx; i < endIdx; i++ {
		idx := i
		items = append(items, ProjectTrack(TrackFromWire(entries[i]), fields, &idx))
	}
	return PageResult{
		Items:        items,
		Returned:     len(items),
		Limit:        limit,
		Offset:       offset,
		HasMore:      endIdx < total,
		ScannedCount: total,
		Route:        route,
		Total:        &total,
	}
}

func validateCount(countPtr *int, def, minVal, maxVal int) (int, error) {
	count := def
	if countPtr != nil {
		count = *countPtr
	}
	if count < minVal || count > maxVal {
		return 0, fmt.Errorf("count must be between %d and %d (got %d)", minVal, maxVal, count)
	}
	return count, nil
}

func (s *Server) handleGetSimilarTracks(ctx context.Context, _ *mcp.CallToolRequest, in getSimilarTracksInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	present := 0
	for _, pair := range []struct{ name, val string }{
		{"track_id", in.TrackID},
		{"album_id", in.AlbumID},
		{"artist_id", in.ArtistID},
	} {
		if pair.val == "" {
			continue
		}
		if strings.TrimSpace(pair.val) == "" {
			return errResult(fmt.Sprintf("%s must not be empty or whitespace", pair.name))
		}
		present++
	}
	if present != 1 {
		return errResult("specify exactly one of track_id, album_id, or artist_id")
	}
	count, err := validateCount(in.Count, 50, 1, maxWindow)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.Fields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}

	route := "getSimilarSongs"
	var songs []subsonic.Child
	if in.ArtistID != "" {
		route = "getSimilarSongs2"
		songs, err = s.client.GetSimilarSongs2(ctx, in.ArtistID, count)
	} else {
		seedID := in.TrackID
		if seedID == "" {
			seedID = in.AlbumID
		}
		songs, err = s.client.GetSimilarSongs(ctx, seedID, count)
	}
	m := callMetrics{route: route, upstreamCalls: 1, pagesScanned: 1}
	if err == nil {
		m.itemsScanned = len(songs)
		m.itemsMatched = len(songs)
	}
	s.logCall("get_similar_tracks", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}

	items := make([]map[string]any, 0, len(songs))
	for _, sg := range songs {
		items = append(items, ProjectTrack(TrackFromWire(sg), fields, nil))
	}
	var warnings []string
	if len(items) == 0 {
		warnings = []string{"no similar tracks returned; the server may not have an external metadata provider (such as Last.fm or ListenBrainz) configured or similarity data for this item"}
	}
	return jsonResult(discoveryTracksResult{
		Items:    items,
		Returned: len(items),
		Route:    route,
		Warnings: warnings,
	})
}

func (s *Server) handleGetArtistInfo(ctx context.Context, _ *mcp.CallToolRequest, in getArtistInfoInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	if strings.TrimSpace(in.ArtistID) == "" {
		return errResult("artist_id must not be empty or whitespace")
	}
	count, err := validateCount(in.Count, 20, 0, maxWindow)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.ArtistFields, ArtistSlimFields, ArtistFullFields)
	if err != nil {
		return errResult(err.Error())
	}

	params := subsonic.ArtistInfo2Params{
		ID:                in.ArtistID,
		Count:             &count,
		IncludeNotPresent: in.IncludeNotPresent,
	}
	info, err := s.client.GetArtistInfo2(ctx, params)
	m := callMetrics{route: "getArtistInfo2", upstreamCalls: 1, pagesScanned: 1}
	if err == nil && info != nil {
		m.itemsScanned = len(info.SimilarArtist)
		m.itemsMatched = len(info.SimilarArtist)
	}
	s.logCall("get_artist_info", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}
	if info == nil {
		info = &subsonic.ArtistInfo2{}
	}

	similar := make([]map[string]any, 0, len(info.SimilarArtist))
	for _, ar := range info.SimilarArtist {
		similar = append(similar, projectSimilarArtist(ar, fields))
	}
	var warnings []string
	if strings.TrimSpace(info.Biography) == "" && len(similar) == 0 {
		warnings = []string{"artist biography and similar artists are empty; the server may not have an external metadata provider (such as Last.fm or ListenBrainz) configured"}
	}
	return jsonResult(artistInfoResult{
		ArtistID:       in.ArtistID,
		Biography:      info.Biography,
		MusicBrainzID:  info.MusicBrainzID,
		LastFMURL:      info.LastFMURL,
		SimilarArtists: similar,
		Route:          "getArtistInfo2",
		Warnings:       warnings,
	})
}

func (s *Server) handleGetTopTracks(ctx context.Context, _ *mcp.CallToolRequest, in getTopTracksInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	if in.ArtistID != "" && strings.TrimSpace(in.ArtistID) == "" {
		return errResult("artist_id must not be empty or whitespace")
	}
	if in.Artist != "" && strings.TrimSpace(in.Artist) == "" {
		return errResult("artist must not be empty or whitespace")
	}
	if (in.ArtistID != "") == (in.Artist != "") {
		return errResult("specify exactly one of artist_id or artist")
	}
	count, err := validateCount(in.Count, 50, 1, maxWindow)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.Fields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}

	route := "getTopSongs"
	m := callMetrics{route: route, upstreamCalls: 1, pagesScanned: 1}
	var songs []subsonic.Child

	if in.Artist != "" {
		songs, err = s.client.GetTopSongs(ctx, subsonic.TopSongsParams{Artist: strings.TrimSpace(in.Artist), Count: count})
	} else {
		caps, capErr := s.client.Capabilities(ctx)
		if capErr != nil {
			s.logCall("get_top_tracks", start, callMetrics{route: "getOpenSubsonicExtensions", upstreamCalls: 1}, capErr)
			return errResult(capErr.Error())
		}
		if caps.TopSongsByArtistID {
			songs, err = s.client.GetTopSongs(ctx, subsonic.TopSongsParams{ID: in.ArtistID, Count: count})
		} else {
			route = "getArtist+getTopSongs"
			m.route = route
			ar, arErr := s.client.GetArtist(ctx, in.ArtistID)
			if arErr != nil {
				s.logCall("get_top_tracks", start, m, arErr)
				return errResult(arErr.Error())
			}
			if ar == nil {
				nfErr := errors.New("artist not found")
				s.logCall("get_top_tracks", start, m, nfErr)
				return errResult(nfErr.Error())
			}
			if strings.TrimSpace(ar.Name) == "" {
				nameErr := errors.New("artist name is empty; cannot fall back to getTopSongs by name")
				s.logCall("get_top_tracks", start, m, nameErr)
				return errResult(nameErr.Error())
			}
			m.upstreamCalls = 2
			songs, err = s.client.GetTopSongs(ctx, subsonic.TopSongsParams{Artist: ar.Name, Count: count})
		}
	}
	if err == nil {
		m.itemsScanned = len(songs)
		m.itemsMatched = len(songs)
	}
	s.logCall("get_top_tracks", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}

	items := make([]map[string]any, 0, len(songs))
	for _, sg := range songs {
		items = append(items, ProjectTrack(TrackFromWire(sg), fields, nil))
	}
	var warnings []string
	if len(items) == 0 {
		warnings = []string{"no top tracks returned; the server may lack an external metadata provider — try list_tracks with artist_id and sort_by=\"play_count_desc\" or sort_by=\"rating_desc\""}
	}
	return jsonResult(discoveryTracksResult{
		Items:    items,
		Returned: len(items),
		Route:    route,
		Warnings: warnings,
	})
}

func (s *Server) handleGetSonicSimilarTracks(ctx context.Context, _ *mcp.CallToolRequest, in getSonicSimilarTracksInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	if strings.TrimSpace(in.TrackID) == "" {
		return errResult("track_id must not be empty or whitespace")
	}
	count, err := validateCount(in.Count, 10, 1, maxWindow)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.Fields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}

	caps, err := s.client.Capabilities(ctx)
	if err != nil {
		s.logCall("get_sonic_similar_tracks", start, callMetrics{route: "getOpenSubsonicExtensions", upstreamCalls: 1}, err)
		return errResult(err.Error())
	}
	if !caps.SonicSimilarity {
		s.logCall("get_sonic_similar_tracks", start, callMetrics{route: "getSonicSimilarTracks"}, subsonic.ErrSonicSimilarityUnsupported)
		return errResult(subsonic.ErrSonicSimilarityUnsupported.Error())
	}

	matches, err := s.client.GetSonicSimilarTracks(ctx, in.TrackID, count)
	m := callMetrics{route: "getSonicSimilarTracks", upstreamCalls: 1, pagesScanned: 1}
	if err == nil {
		m.itemsScanned = len(matches)
		m.itemsMatched = len(matches)
	}
	s.logCall("get_sonic_similar_tracks", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}

	items := make([]map[string]any, 0, len(matches))
	for _, sm := range matches {
		items = append(items, projectSonicTrack(sm, fields))
	}
	var warnings []string
	if len(items) == 0 {
		warnings = []string{"no sonically similar tracks returned; this track may not be analyzed by the sonic similarity provider yet"}
	}
	return jsonResult(discoveryTracksResult{
		Items:    items,
		Returned: len(items),
		Route:    "getSonicSimilarTracks",
		Warnings: warnings,
	})
}

func (s *Server) handleGetSonicPath(ctx context.Context, _ *mcp.CallToolRequest, in getSonicPathInput) (*mcp.CallToolResult, any, error) {
	start := time.Now()
	if strings.TrimSpace(in.StartTrackID) == "" {
		return errResult("start_track_id must not be empty or whitespace")
	}
	if strings.TrimSpace(in.EndTrackID) == "" {
		return errResult("end_track_id must not be empty or whitespace")
	}
	count, err := validateCount(in.Count, 25, 1, maxWindow)
	if err != nil {
		return errResult(err.Error())
	}
	fields, err := ResolveFields(in.Fields, TrackSlimFields, TrackFullFields)
	if err != nil {
		return errResult(err.Error())
	}

	caps, err := s.client.Capabilities(ctx)
	if err != nil {
		s.logCall("get_sonic_path", start, callMetrics{route: "getOpenSubsonicExtensions", upstreamCalls: 1}, err)
		return errResult(err.Error())
	}
	if !caps.SonicSimilarity {
		s.logCall("get_sonic_path", start, callMetrics{route: "findSonicPath"}, subsonic.ErrSonicSimilarityUnsupported)
		return errResult(subsonic.ErrSonicSimilarityUnsupported.Error())
	}

	matches, err := s.client.FindSonicPath(ctx, subsonic.SonicPathParams{StartSongID: in.StartTrackID, EndSongID: in.EndTrackID, Count: count})
	m := callMetrics{route: "findSonicPath", upstreamCalls: 1, pagesScanned: 1}
	if err == nil {
		m.itemsScanned = len(matches)
		m.itemsMatched = len(matches)
	}
	s.logCall("get_sonic_path", start, m, err)
	if err != nil {
		return errResult(err.Error())
	}

	items := make([]map[string]any, 0, len(matches))
	for _, sm := range matches {
		items = append(items, projectSonicTrack(sm, fields))
	}
	var warnings []string
	if len(items) == 0 {
		warnings = []string{"no sonic path returned; the tracks may not be analyzed yet or no path exists within the requested count"}
	}
	return jsonResult(discoveryTracksResult{
		Items:    items,
		Returned: len(items),
		Route:    "findSonicPath",
		Warnings: warnings,
	})
}

func projectSonicTrack(m subsonic.SonicMatch, fields []string) map[string]any {
	out := ProjectTrack(TrackFromWire(m.Entry), fields, nil)
	if m.Similarity < 0 {
		out["similarity"] = nil
	} else {
		out["similarity"] = m.Similarity
	}
	return out
}

func projectSimilarArtist(w subsonic.ArtistID3, fields []string) map[string]any {
	inLibrary := w.ID != "" && w.ID != "-1"
	if !inLibrary {
		w.ID = ""
	}
	out := ProjectArtist(ArtistFromWire(w), fields)
	out["in_library"] = inLibrary
	return out
}
