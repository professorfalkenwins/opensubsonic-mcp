// Package testfake provides a stdlib-only stateful httptest OpenSubsonic server for E2E tests.
package testfake

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// RecordedRequest captures details of an HTTP request sent to the fake server.
type RecordedRequest struct {
	Method   string
	Path     string
	RawQuery string
	Query    url.Values
	Header   http.Header
	Form     url.Values
}

// Extension represents an OpenSubsonic extension entry.
type Extension struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

// SubsonicError configures a status:"failed" OpenSubsonic error response.
type SubsonicError struct {
	Code    int
	Message string
}

// Folder represents a library music folder.
type Folder struct {
	ID   string
	Name string
}

// Genre represents a library genre summary.
type Genre struct {
	Value      string
	SongCount  int
	AlbumCount int
}

// Artist represents an ID3 artist in the fake library.
type Artist struct {
	ID            string
	Name          string
	SortName      string
	MusicBrainzID string
	Starred       string
	FolderID      string
	AlbumCount    int
	UserRating    int
	Roles         []string
}

// Album represents an ID3 album in the fake library.
type Album struct {
	ID            string
	Name          string
	Artist        string
	ArtistID      string
	DisplayArtist string
	MusicBrainzID string
	Genre         string
	Genres        []string
	Created       string
	Starred       string
	Played        string
	FolderID      string
	Year          int
	SongCount     int
	Duration      int
	UserRating    int
	PlayCount     int
	IsCompilation bool
}

// Song represents a track in the fake library.
type Song struct {
	ID            string
	Title         string
	Artist        string
	ArtistID      string
	Album         string
	AlbumID       string
	DisplayArtist string
	SortName      string
	MusicBrainzID string
	Comment       string
	Suffix        string
	Genre         string
	Genres        []string
	Created       string
	Starred       string
	Played        string
	FolderID      string
	Track         int
	DiscNumber    int
	Year          int
	Duration      int
	BitRate       int
	BPM           int
	UserRating    int
	PlayCount     int
}

// Playlist represents a playlist in the fake library.
type Playlist struct {
	ID       string
	Name     string
	Comment  string
	Owner    string
	Created  string
	Changed  string
	Public   bool
	Readonly bool
	TrackIDs []string
}

// PlayQueue represents the fake server's saved play queue.
type PlayQueue struct {
	TrackIDs     []string
	Current      string
	CurrentIndex *int
	Position     *int64
	Username     string
	Changed      string
}

// ScanStatus represents scan status in the fake server.
type ScanStatus struct {
	Scanning bool
	Count    *int64
}

// ScrobbleRecord records a call to /rest/scrobble.
type ScrobbleRecord struct {
	ID         string
	Submission bool
	Time       *int64
}

// ArtistInfo configures getArtistInfo2 responses in the fake server.
type ArtistInfo struct {
	Biography         string
	MusicBrainzID     string
	LastFMURL         string
	SmallImageURL     string
	MediumImageURL    string
	LargeImageURL     string
	SimilarArtistIDs  []string
	NotPresentSimilar []Artist
}

// SonicMatch configures getSonicSimilarTracks and findSonicPath entries in the fake server.
type SonicMatch struct {
	TrackID    string
	Similarity float64
}

// Options configures auth, extensions, quirks, faults, and initial state for a fake server.
type Options struct {
	Username string
	Password string
	APIKey   string

	FormPost                      bool
	IndexBasedQueue               bool
	APIKeyAuthentication          bool
	TopSongsByArtistID            bool
	SonicSimilarity               bool
	OmitEmptyDiscoveryPayloads    bool
	GonicEmptyTimestamps          bool
	OmitAlbumPlayed               bool
	ClampPageSize                 int
	OmitCreatePlaylistID          bool
	EmptyPlayQueueMode            string // "error70" (default) or "omit"
	RejectEmptySavePlayQueue      bool
	AllowStartScan                bool
	LegacyPlayQueueCurrentMissing bool
	EchoSecretInError             bool

	ProbeStatus        int
	ProbeBody          string
	ProbeSubsonicError *SubsonicError
	EndpointHTTPStatus map[string][]int
	RedirectLocation   string
	OversizedEndpoint  string
	OversizedBytes     int

	Folders      []Folder
	Genres       []Genre
	Artists      []Artist
	Albums       []Album
	Songs        []Song
	Playlists    []Playlist
	PlayQueue    *PlayQueue
	ScanStatus   ScanStatus
	ArtistInfos  map[string]ArtistInfo
	SimilarSongs map[string][]string
	TopSongs     map[string][]string
	SonicSimilar map[string][]SonicMatch
	SonicPaths   map[string][]SonicMatch
}

// Server wraps an httptest.Server with mutable OpenSubsonic state.
type Server struct {
	httpSrv *httptest.Server

	mu         sync.Mutex
	opts       Options
	requests   []RecordedRequest
	statusQ    map[string][]int
	folders    []Folder
	genres     []Genre
	artists    []Artist
	albums     []Album
	songs      []Song
	playlists  []Playlist
	playQueue  *PlayQueue
	scanStatus ScanStatus
	scrobbles  []ScrobbleRecord
	nextPL     int
	hook       func(endpoint string, r *http.Request)
}

// New starts a new stateful fake OpenSubsonic server.
func New(opts Options) *Server {
	if opts.Username == "" {
		opts.Username = "alice"
	}
	if opts.Password == "" {
		opts.Password = "s3cr3t-password"
	}
	if opts.APIKey == "" {
		opts.APIKey = "test-api-key"
	}
	if opts.EmptyPlayQueueMode == "" {
		opts.EmptyPlayQueueMode = "error70"
	}
	if opts.RedirectLocation == "" {
		opts.RedirectLocation = "/redirected"
	}

	statusQ := make(map[string][]int, len(opts.EndpointHTTPStatus))
	for k, v := range opts.EndpointHTTPStatus {
		statusQ[k] = slices.Clone(v)
	}

	s := &Server{
		opts:       opts,
		statusQ:    statusQ,
		folders:    slices.Clone(opts.Folders),
		genres:     slices.Clone(opts.Genres),
		artists:    cloneArtists(opts.Artists),
		albums:     cloneAlbums(opts.Albums),
		songs:      cloneSongs(opts.Songs),
		playlists:  clonePlaylists(opts.Playlists),
		playQueue:  clonePlayQueue(opts.PlayQueue),
		scanStatus: cloneScanStatus(opts.ScanStatus),
		nextPL:     len(opts.Playlists) + 1,
	}
	s.httpSrv = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// URL returns the base URL of the fake server.
func (s *Server) URL() string { return s.httpSrv.URL }

// Close shuts down the fake HTTP server.
func (s *Server) Close() { s.httpSrv.Close() }

// SetHook installs a callback invoked outside the server mutex for each request.
func (s *Server) SetHook(fn func(endpoint string, r *http.Request)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hook = fn
}

// Requests returns a copy of all recorded HTTP requests.
func (s *Server) Requests() []RecordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RecordedRequest, len(s.requests))
	for i, req := range s.requests {
		out[i] = RecordedRequest{
			Method:   req.Method,
			Path:     req.Path,
			RawQuery: req.RawQuery,
			Query:    maps.Clone(req.Query),
			Header:   req.Header.Clone(),
			Form:     maps.Clone(req.Form),
		}
	}
	return out
}

// ResetRequests clears recorded requests.
func (s *Server) ResetRequests() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = nil
}

// SnapshotPlaylists returns a deep copy of current playlists.
func (s *Server) SnapshotPlaylists() []Playlist {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clonePlaylists(s.playlists)
}

// SnapshotPlayQueue returns a deep copy of the current play queue.
func (s *Server) SnapshotPlayQueue() *PlayQueue {
	s.mu.Lock()
	defer s.mu.Unlock()
	return clonePlayQueue(s.playQueue)
}

// SnapshotScrobbles returns a copy of recorded scrobble calls.
func (s *Server) SnapshotScrobbles() []ScrobbleRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ScrobbleRecord, len(s.scrobbles))
	for i, sc := range s.scrobbles {
		cp := sc
		if sc.Time != nil {
			t := *sc.Time
			cp.Time = &t
		}
		out[i] = cp
	}
	return out
}

// SnapshotStars returns IDs of currently starred tracks, albums, and artists.
func (s *Server) SnapshotStars() (tracks, albums, artists []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.songs {
		if x.Starred != "" {
			tracks = append(tracks, x.ID)
		}
	}
	for _, x := range s.albums {
		if x.Starred != "" {
			albums = append(albums, x.ID)
		}
	}
	for _, x := range s.artists {
		if x.Starred != "" {
			artists = append(artists, x.ID)
		}
	}
	return tracks, albums, artists
}

// SnapshotRatings returns non-zero ratings keyed by item ID.
func (s *Server) SnapshotRatings() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int)
	for _, x := range s.songs {
		if x.UserRating != 0 {
			out[x.ID] = x.UserRating
		}
	}
	for _, x := range s.albums {
		if x.UserRating != 0 {
			out[x.ID] = x.UserRating
		}
	}
	for _, x := range s.artists {
		if x.UserRating != 0 {
			out[x.ID] = x.UserRating
		}
	}
	return out
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	endpoint := strings.TrimPrefix(r.URL.Path, "/rest/")
	endpoint = strings.TrimSuffix(endpoint, ".view")

	query := maps.Clone(r.URL.Query())
	var form url.Values
	if r.Method == http.MethodPost {
		_ = r.ParseForm()
		form = maps.Clone(r.PostForm)
	}

	params := maps.Clone(query)
	if params == nil {
		params = url.Values{}
	}
	maps.Copy(params, form)

	s.mu.Lock()
	s.requests = append(s.requests, RecordedRequest{
		Method:   r.Method,
		Path:     r.URL.Path,
		RawQuery: r.URL.RawQuery,
		Query:    query,
		Header:   r.Header.Clone(),
		Form:     form,
	})
	hook := s.hook
	s.mu.Unlock()

	if hook != nil {
		hook(endpoint, r)
	}

	if endpoint == "getOpenSubsonicExtensions" {
		s.handleProbe(w)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if q := s.statusQ[endpoint]; len(q) > 0 {
		code := q[0]
		s.statusQ[endpoint] = q[1:]
		if code >= 300 && code < 400 {
			w.Header().Set("Location", s.opts.RedirectLocation)
		}
		w.WriteHeader(code)
		_, _ = fmt.Fprintf(w, "forced HTTP %d", code)
		return
	}

	if s.opts.OversizedEndpoint == endpoint && s.opts.OversizedBytes > 0 {
		w.Header().Set("Content-Type", "application/json")
		pad := strings.Repeat("x", s.opts.OversizedBytes)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"subsonic-response": map[string]any{
				"status":       "ok",
				"version":      "1.16.1",
				"openSubsonic": true,
				"type":         pad,
			},
		})
		return
	}

	if err := s.validateAuth(params); err != nil {
		s.writeError(w, err.Code, err.Message)
		return
	}

	s.dispatch(w, endpoint, params)
}

func (s *Server) handleProbe(w http.ResponseWriter) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.opts.ProbeStatus != 0 {
		w.WriteHeader(s.opts.ProbeStatus)
		if s.opts.ProbeBody != "" {
			_, _ = w.Write([]byte(s.opts.ProbeBody))
		}
		return
	}
	if s.opts.ProbeBody != "" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(s.opts.ProbeBody))
		return
	}
	if s.opts.ProbeSubsonicError != nil {
		s.writeError(w, s.opts.ProbeSubsonicError.Code, s.maybeEchoSecret(s.opts.ProbeSubsonicError.Message))
		return
	}
	exts := make([]Extension, 0, 3)
	if s.opts.FormPost {
		exts = append(exts, Extension{Name: "formPost", Versions: []int{1}})
	}
	if s.opts.IndexBasedQueue {
		exts = append(exts, Extension{Name: "indexBasedQueue", Versions: []int{1}})
	}
	if s.opts.APIKeyAuthentication {
		exts = append(exts, Extension{Name: "apiKeyAuthentication", Versions: []int{1}})
	}
	if s.opts.TopSongsByArtistID {
		exts = append(exts, Extension{Name: "topSongsByArtistId", Versions: []int{1}})
	}
	if s.opts.SonicSimilarity {
		exts = append(exts, Extension{Name: "sonicSimilarity", Versions: []int{1}})
	}

	s.writeOK(w, map[string]any{
		"openSubsonicExtensions": exts,
	})
}

func (s *Server) validateAuth(params url.Values) *SubsonicError {
	apiKey := params.Get("apiKey")
	user := params.Get("u")
	if apiKey != "" && user != "" {
		return &SubsonicError{Code: 43, Message: s.maybeEchoSecret("multiple auth mechanisms supplied")}
	}
	if apiKey != "" {
		if apiKey != s.opts.APIKey {
			return &SubsonicError{Code: 44, Message: s.maybeEchoSecret("invalid apiKey")}
		}
		return nil
	}
	salt := params.Get("s")
	token := params.Get("t")
	if user != s.opts.Username || salt == "" || token != md5Hex(s.opts.Password+salt) {
		return &SubsonicError{Code: 40, Message: s.maybeEchoSecret("wrong username or password")}
	}
	return nil
}

func (s *Server) maybeEchoSecret(msg string) string {
	if !s.opts.EchoSecretInError {
		return msg
	}
	return msg + " password=" + s.opts.Password + " apiKey=" + s.opts.APIKey
}

func (s *Server) dispatch(w http.ResponseWriter, endpoint string, p url.Values) {
	switch endpoint {
	case "ping":
		s.writeOK(w, map[string]any{})
	case "getMusicFolders":
		list := make([]map[string]any, 0, len(s.folders))
		for _, f := range s.folders {
			list = append(list, map[string]any{"id": f.ID, "name": f.Name})
		}
		s.writeOK(w, map[string]any{"musicFolders": map[string]any{"musicFolder": list}})
	case "getGenres":
		list := make([]map[string]any, 0, len(s.genres))
		for _, g := range s.genres {
			list = append(list, map[string]any{"value": g.Value, "songCount": g.SongCount, "albumCount": g.AlbumCount})
		}
		s.writeOK(w, map[string]any{"genres": map[string]any{"genre": list}})
	case "getSong":
		sg := findBy(s.songs, func(x Song) bool { return x.ID == p.Get("id") })
		if sg == nil {
			s.writeError(w, 70, "song not found")
			return
		}
		s.writeOK(w, map[string]any{"song": s.songJSON(*sg)})
	case "getAlbum":
		al := findBy(s.albums, func(x Album) bool { return x.ID == p.Get("id") })
		if al == nil {
			s.writeError(w, 70, "album not found")
			return
		}
		m := s.albumJSON(*al)
		songs := make([]map[string]any, 0)
		for _, sg := range s.songs {
			if sg.AlbumID == al.ID {
				songs = append(songs, s.songJSON(sg))
			}
		}
		m["song"] = songs
		s.writeOK(w, map[string]any{"album": m})
	case "getArtist":
		ar := findBy(s.artists, func(x Artist) bool { return x.ID == p.Get("id") })
		if ar == nil {
			s.writeError(w, 70, "artist not found")
			return
		}
		m := s.artistJSON(*ar)
		albums := make([]map[string]any, 0)
		for _, al := range s.albums {
			if al.ArtistID == ar.ID {
				albums = append(albums, s.albumJSON(al))
			}
		}
		m["album"] = albums
		s.writeOK(w, map[string]any{"artist": m})
	case "getAlbumList2":
		s.handleAlbumList2(w, p)
	case "getRandomSongs":
		s.handleRandomSongs(w, p)
	case "getSongsByGenre":
		s.handleSongsByGenre(w, p)
	case "getSimilarSongs":
		s.handleSimilarSongs(w, p, false)
	case "getSimilarSongs2":
		s.handleSimilarSongs(w, p, true)
	case "getArtistInfo2":
		s.handleArtistInfo2(w, p)
	case "getTopSongs":
		s.handleTopSongs(w, p)
	case "getSonicSimilarTracks":
		s.handleSonicSimilarTracks(w, p)
	case "findSonicPath":
		s.handleFindSonicPath(w, p)
	case "getStarred2":
		s.handleStarred2(w, p)
	case "search3":
		s.handleSearch3(w, p)
	case "getPlaylists":
		pls := make([]map[string]any, 0, len(s.playlists))
		for _, pl := range s.playlists {
			pls = append(pls, s.playlistJSON(pl, false))
		}
		s.writeOK(w, map[string]any{"playlists": map[string]any{"playlist": pls}})
	case "getPlaylist":
		pl := findBy(s.playlists, func(x Playlist) bool { return x.ID == p.Get("id") })
		if pl == nil {
			s.writeError(w, 70, "playlist not found")
			return
		}
		s.writeOK(w, map[string]any{"playlist": s.playlistJSON(*pl, true)})
	case "getPlayQueue":
		s.handleGetPlayQueue(w, false)
	case "getPlayQueueByIndex":
		s.handleGetPlayQueue(w, true)
	case "getScanStatus":
		s.writeOK(w, map[string]any{"scanStatus": s.scanStatusJSON()})
	case "createPlaylist":
		s.handleCreatePlaylist(w, p)
	case "updatePlaylist":
		s.handleUpdatePlaylist(w, p)
	case "deletePlaylist":
		s.handleDeletePlaylist(w, p)
	case "star":
		s.setStar(p, "2026-01-01T00:00:00Z")
		s.writeOK(w, map[string]any{})
	case "unstar":
		s.setStar(p, "")
		s.writeOK(w, map[string]any{})
	case "setRating":
		rating, _ := strconv.Atoi(p.Get("rating"))
		s.applyRating(p.Get("id"), rating)
		s.writeOK(w, map[string]any{})
	case "savePlayQueue":
		s.handleSavePlayQueue(w, p, false)
	case "savePlayQueueByIndex":
		s.handleSavePlayQueue(w, p, true)
	case "scrobble":
		var tm *int64
		if raw := p.Get("time"); raw != "" {
			if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
				tm = &v
			}
		}
		s.scrobbles = append(s.scrobbles, ScrobbleRecord{
			ID:         p.Get("id"),
			Submission: p.Get("submission") == "true",
			Time:       tm,
		})
		s.writeOK(w, map[string]any{})
	case "startScan":
		if !s.opts.AllowStartScan {
			s.writeError(w, 50, s.maybeEchoSecret("user is not authorized to start scan"))
			return
		}
		s.scanStatus.Scanning = true
		s.writeOK(w, map[string]any{"scanStatus": s.scanStatusJSON()})
	default:
		s.writeError(w, 0, "unknown endpoint: "+endpoint)
	}
}

func (s *Server) handleAlbumList2(w http.ResponseWriter, p url.Values) {
	typ := p.Get("type")
	folder := p.Get("musicFolderId")
	fromYear, hasFrom := parseIntParam(p, "fromYear")
	toYear, hasTo := parseIntParam(p, "toYear")
	genre := p.Get("genre")
	size := s.clamp(intParamOr(p, "size", 10))
	offset := intParamOr(p, "offset", 0)

	filtered := make([]Album, 0, len(s.albums))
	for _, al := range s.albums {
		if folder != "" && al.FolderID != folder {
			continue
		}
		switch typ {
		case "starred":
			if al.Starred == "" {
				continue
			}
		case "byYear":
			if hasFrom && al.Year < fromYear {
				continue
			}
			if hasTo && al.Year > toYear {
				continue
			}
		case "byGenre":
			if !hasGenre(al.Genre, al.Genres, genre) {
				continue
			}
		case "alphabeticalByName", "random":
		}
		filtered = append(filtered, al)
	}
	if typ == "alphabeticalByName" {
		sort.Slice(filtered, func(i, j int) bool { return filtered[i].Name < filtered[j].Name })
	}
	if typ == "random" {
		offset = 0
	}
	s.writeOK(w, map[string]any{"albumList2": map[string]any{"album": mapPage(filtered, offset, size, s.albumJSON)}})
}

func (s *Server) handleRandomSongs(w http.ResponseWriter, p url.Values) {
	folder := p.Get("musicFolderId")
	fromYear, hasFrom := parseIntParam(p, "fromYear")
	toYear, hasTo := parseIntParam(p, "toYear")
	genre := p.Get("genre")
	size := s.clamp(intParamOr(p, "size", 10))

	out := make([]map[string]any, 0)
	for _, sg := range s.songs {
		if folder != "" && sg.FolderID != folder {
			continue
		}
		if genre != "" && !hasGenre(sg.Genre, sg.Genres, genre) {
			continue
		}
		if hasFrom && sg.Year < fromYear {
			continue
		}
		if hasTo && sg.Year > toYear {
			continue
		}
		out = append(out, s.songJSON(sg))
		if len(out) >= size {
			break
		}
	}
	s.writeOK(w, map[string]any{"randomSongs": map[string]any{"song": out}})
}

func (s *Server) handleSongsByGenre(w http.ResponseWriter, p url.Values) {
	folder := p.Get("musicFolderId")
	genre := p.Get("genre")
	count := s.clamp(intParamOr(p, "count", 10))
	offset := intParamOr(p, "offset", 0)
	filtered := make([]Song, 0)
	for _, sg := range s.songs {
		if (folder == "" || sg.FolderID == folder) && hasGenre(sg.Genre, sg.Genres, genre) {
			filtered = append(filtered, sg)
		}
	}
	s.writeOK(w, map[string]any{"songsByGenre": map[string]any{"song": mapPage(filtered, offset, count, s.songJSON)}})
}

func (s *Server) handleSimilarSongs(w http.ResponseWriter, p url.Values, id3 bool) {
	id := p.Get("id")
	count := intParamOr(p, "count", 50)
	isArtist := findBy(s.artists, func(x Artist) bool { return x.ID == id }) != nil
	isAlbum := findBy(s.albums, func(x Album) bool { return x.ID == id }) != nil
	isSong := findBy(s.songs, func(x Song) bool { return x.ID == id }) != nil

	if id3 {
		if !isArtist {
			if isAlbum || isSong {
				s.writeError(w, 10, "please provide an artist id parameter")
				return
			}
			s.writeError(w, 70, "artist not found")
			return
		}
	} else if !isArtist && !isAlbum && !isSong {
		s.writeError(w, 70, "seed not found")
		return
	}

	songs := s.songsByIDs(s.opts.SimilarSongs[id], count)
	if len(songs) == 0 && s.opts.OmitEmptyDiscoveryPayloads {
		s.writeOK(w, map[string]any{})
		return
	}
	key := "similarSongs"
	if id3 {
		key = "similarSongs2"
	}
	s.writeOK(w, map[string]any{key: map[string]any{"song": songs}})
}

func (s *Server) handleArtistInfo2(w http.ResponseWriter, p url.Values) {
	id := p.Get("id")
	if findBy(s.artists, func(x Artist) bool { return x.ID == id }) == nil {
		s.writeError(w, 70, "artist not found")
		return
	}
	count := intParamOr(p, "count", 20)
	includeNotPresent := p.Get("includeNotPresent") == "true"

	info, ok := s.opts.ArtistInfos[id]
	if !ok && s.opts.OmitEmptyDiscoveryPayloads {
		s.writeOK(w, map[string]any{})
		return
	}
	similar := make([]map[string]any, 0, len(info.SimilarArtistIDs)+len(info.NotPresentSimilar))
	for _, simID := range info.SimilarArtistIDs {
		if ar := findBy(s.artists, func(x Artist) bool { return x.ID == simID }); ar != nil {
			similar = append(similar, s.artistJSON(*ar))
		}
	}
	if includeNotPresent {
		for _, ar := range info.NotPresentSimilar {
			similar = append(similar, s.artistJSON(ar))
		}
	}
	if count <= 0 {
		similar = similar[:0]
	} else if count < len(similar) {
		similar = similar[:count]
	}
	s.writeOK(w, map[string]any{"artistInfo2": map[string]any{
		"biography":      info.Biography,
		"musicBrainzId":  info.MusicBrainzID,
		"lastFmUrl":      info.LastFMURL,
		"smallImageUrl":  info.SmallImageURL,
		"mediumImageUrl": info.MediumImageURL,
		"largeImageUrl":  info.LargeImageURL,
		"similarArtist":  similar,
	}})
}

func (s *Server) handleTopSongs(w http.ResponseWriter, p url.Values) {
	count := intParamOr(p, "count", 50)
	var key string
	if id := p.Get("id"); s.opts.TopSongsByArtistID && id != "" {
		if findBy(s.artists, func(x Artist) bool { return x.ID == id }) == nil {
			s.writeError(w, 70, "artist not found")
			return
		}
		key = id
	} else {
		artist := p.Get("artist")
		if artist == "" {
			s.writeError(w, 10, "missing required artist parameter")
			return
		}
		key = artist
	}
	songs := s.songsByIDs(s.opts.TopSongs[key], count)
	if len(songs) == 0 && s.opts.OmitEmptyDiscoveryPayloads {
		s.writeOK(w, map[string]any{})
		return
	}
	s.writeOK(w, map[string]any{"topSongs": map[string]any{"song": songs}})
}

func (s *Server) handleSonicSimilarTracks(w http.ResponseWriter, p url.Values) {
	if !s.opts.SonicSimilarity {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id := p.Get("id")
	if findBy(s.songs, func(x Song) bool { return x.ID == id }) == nil {
		s.writeError(w, 70, "song not found")
		return
	}
	count := intParamOr(p, "count", 10)
	matches := s.sonicMatchesJSON(s.opts.SonicSimilar[id], count)
	if len(matches) == 0 && s.opts.OmitEmptyDiscoveryPayloads {
		s.writeOK(w, map[string]any{})
		return
	}
	s.writeOK(w, map[string]any{"sonicMatch": matches})
}

func (s *Server) handleFindSonicPath(w http.ResponseWriter, p url.Values) {
	if !s.opts.SonicSimilarity {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	startID := p.Get("startSongId")
	endID := p.Get("endSongId")
	if findBy(s.songs, func(x Song) bool { return x.ID == startID }) == nil ||
		findBy(s.songs, func(x Song) bool { return x.ID == endID }) == nil {
		s.writeError(w, 70, "song not found")
		return
	}
	count := intParamOr(p, "count", 25)
	matches := s.sonicMatchesJSON(s.opts.SonicPaths[startID+"->"+endID], count)
	if len(matches) == 0 && s.opts.OmitEmptyDiscoveryPayloads {
		s.writeOK(w, map[string]any{})
		return
	}
	s.writeOK(w, map[string]any{"sonicMatch": matches})
}

func (s *Server) songsByIDs(ids []string, count int) []map[string]any {
	out := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		if count >= 0 && len(out) >= count {
			break
		}
		if sg := findBy(s.songs, func(x Song) bool { return x.ID == id }); sg != nil {
			out = append(out, s.songJSON(*sg))
		}
	}
	return out
}

func (s *Server) sonicMatchesJSON(matches []SonicMatch, count int) []map[string]any {
	out := make([]map[string]any, 0, len(matches))
	for _, m := range matches {
		if count >= 0 && len(out) >= count {
			break
		}
		if sg := findBy(s.songs, func(x Song) bool { return x.ID == m.TrackID }); sg != nil {
			out = append(out, map[string]any{
				"entry":      s.songJSON(*sg),
				"similarity": m.Similarity,
			})
		}
	}
	return out
}

func (s *Server) handleStarred2(w http.ResponseWriter, p url.Values) {
	folder := p.Get("musicFolderId")
	songs := make([]map[string]any, 0)
	for _, sg := range s.songs {
		if sg.Starred != "" && (folder == "" || sg.FolderID == folder) {
			songs = append(songs, s.songJSON(sg))
		}
	}
	albums := make([]map[string]any, 0)
	for _, al := range s.albums {
		if al.Starred != "" && (folder == "" || al.FolderID == folder) {
			albums = append(albums, s.albumJSON(al))
		}
	}
	artists := make([]map[string]any, 0)
	for _, ar := range s.artists {
		if ar.Starred != "" && (folder == "" || ar.FolderID == folder) {
			artists = append(artists, s.artistJSON(ar))
		}
	}
	s.writeOK(w, map[string]any{"starred2": map[string]any{
		"song":   songs,
		"album":  albums,
		"artist": artists,
	}})
}

func (s *Server) handleSearch3(w http.ResponseWriter, p url.Values) {
	q := strings.ToLower(p.Get("query"))
	folder := p.Get("musicFolderId")
	artistCount := s.clamp(intParamOr(p, "artistCount", 20))
	artistOffset := intParamOr(p, "artistOffset", 0)
	albumCount := s.clamp(intParamOr(p, "albumCount", 20))
	albumOffset := intParamOr(p, "albumOffset", 0)
	songCount := s.clamp(intParamOr(p, "songCount", 20))
	songOffset := intParamOr(p, "songOffset", 0)

	var matchedArtists []Artist
	if artistCount > 0 {
		for _, ar := range s.artists {
			if folder != "" && ar.FolderID != folder {
				continue
			}
			if q == "" || strings.Contains(strings.ToLower(ar.Name+" "+ar.SortName), q) {
				matchedArtists = append(matchedArtists, ar)
			}
		}
	}
	var matchedAlbums []Album
	if albumCount > 0 {
		for _, al := range s.albums {
			if folder != "" && al.FolderID != folder {
				continue
			}
			if q == "" || strings.Contains(strings.ToLower(al.Name+" "+al.Artist+" "+al.DisplayArtist), q) {
				matchedAlbums = append(matchedAlbums, al)
			}
		}
	}
	var matchedSongs []Song
	if songCount > 0 {
		for _, sg := range s.songs {
			if folder != "" && sg.FolderID != folder {
				continue
			}
			if q == "" || strings.Contains(strings.ToLower(sg.Title+" "+sg.Artist+" "+sg.Album+" "+sg.DisplayArtist), q) {
				matchedSongs = append(matchedSongs, sg)
			}
		}
	}

	s.writeOK(w, map[string]any{"searchResult3": map[string]any{
		"artist": mapPage(matchedArtists, artistOffset, artistCount, s.artistJSON),
		"album":  mapPage(matchedAlbums, albumOffset, albumCount, s.albumJSON),
		"song":   mapPage(matchedSongs, songOffset, songCount, s.songJSON),
	}})
}

func (s *Server) handleGetPlayQueue(w http.ResponseWriter, byIndex bool) {
	if s.playQueue == nil {
		if s.opts.EmptyPlayQueueMode == "omit" {
			s.writeOK(w, map[string]any{})
			return
		}
		s.writeError(w, 70, "play queue not found")
		return
	}
	entries := make([]map[string]any, 0, len(s.playQueue.TrackIDs))
	for _, id := range s.playQueue.TrackIDs {
		if sg := findBy(s.songs, func(x Song) bool { return x.ID == id }); sg != nil {
			entries = append(entries, s.songJSON(*sg))
		}
	}
	m := map[string]any{
		"username": s.playQueue.Username,
		"entry":    entries,
	}
	s.setOptionalTS(m, "changed", s.playQueue.Changed)
	if s.playQueue.Position != nil {
		m["position"] = *s.playQueue.Position
	}
	if byIndex {
		if s.playQueue.CurrentIndex != nil {
			m["currentIndex"] = *s.playQueue.CurrentIndex
		}
		s.writeOK(w, map[string]any{"playQueueByIndex": m})
		return
	}
	if s.opts.LegacyPlayQueueCurrentMissing {
		m["current"] = "missing-track-id"
	} else if s.playQueue.Current != "" {
		m["current"] = s.playQueue.Current
	}
	s.writeOK(w, map[string]any{"playQueue": m})
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, p url.Values) {
	id := fmt.Sprintf("pl-%d", s.nextPL)
	s.nextPL++
	now := "2026-01-02T03:04:05Z"
	pl := Playlist{
		ID:       id,
		Name:     p.Get("name"),
		Owner:    s.opts.Username,
		Created:  now,
		Changed:  now,
		TrackIDs: append([]string(nil), p["songId"]...),
	}
	s.playlists = append(s.playlists, pl)
	m := s.playlistJSON(pl, true)
	if s.opts.OmitCreatePlaylistID {
		delete(m, "id")
	}
	s.writeOK(w, map[string]any{"playlist": m})
}

func (s *Server) handleUpdatePlaylist(w http.ResponseWriter, p url.Values) {
	pl := findBy(s.playlists, func(x Playlist) bool { return x.ID == p.Get("playlistId") })
	if pl == nil {
		s.writeError(w, 70, "playlist not found")
		return
	}
	if pl.Readonly {
		s.writeError(w, 50, s.maybeEchoSecret("playlist is readonly"))
		return
	}
	if p.Has("name") {
		pl.Name = p.Get("name")
	}
	if p.Has("comment") {
		pl.Comment = p.Get("comment")
	}
	if p.Has("public") {
		pl.Public = p.Get("public") == "true"
	}
	// Splice songIndexToRemove sequentially in exact received order to test descending ordering.
	for _, rawIdx := range p["songIndexToRemove"] {
		idx, err := strconv.Atoi(rawIdx)
		if err != nil || idx < 0 || idx >= len(pl.TrackIDs) {
			s.writeError(w, 0, "invalid songIndexToRemove")
			return
		}
		pl.TrackIDs = append(pl.TrackIDs[:idx], pl.TrackIDs[idx+1:]...)
	}
	pl.TrackIDs = append(pl.TrackIDs, p["songIdToAdd"]...)
	pl.Changed = "2026-01-03T04:05:06Z"
	s.writeOK(w, map[string]any{})
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, p url.Values) {
	id := p.Get("id")
	for i, pl := range s.playlists {
		if pl.ID == id {
			if pl.Readonly {
				s.writeError(w, 50, s.maybeEchoSecret("playlist is readonly"))
				return
			}
			s.playlists = append(s.playlists[:i], s.playlists[i+1:]...)
			s.writeOK(w, map[string]any{})
			return
		}
	}
	s.writeError(w, 70, "playlist not found")
}

func (s *Server) handleSavePlayQueue(w http.ResponseWriter, p url.Values, byIndex bool) {
	ids := p["id"]
	if len(ids) == 0 {
		if s.opts.RejectEmptySavePlayQueue {
			s.writeError(w, 10, s.maybeEchoSecret("missing required id parameter"))
			return
		}
		s.playQueue = nil
		s.writeOK(w, map[string]any{})
		return
	}
	pq := &PlayQueue{
		TrackIDs: append([]string(nil), ids...),
		Username: s.opts.Username,
		Changed:  "2026-01-04T05:06:07Z",
	}
	if byIndex {
		if raw := p.Get("currentIndex"); raw != "" {
			if v, err := strconv.Atoi(raw); err == nil {
				pq.CurrentIndex = &v
			}
		}
	} else {
		pq.Current = p.Get("current")
	}
	if raw := p.Get("position"); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			pq.Position = &v
		}
	}
	s.playQueue = pq
	s.writeOK(w, map[string]any{})
}

func (s *Server) setStar(p url.Values, ts string) {
	for i := range s.songs {
		if slices.Contains(p["id"], s.songs[i].ID) {
			s.songs[i].Starred = ts
		}
	}
	for i := range s.albums {
		if slices.Contains(p["albumId"], s.albums[i].ID) {
			s.albums[i].Starred = ts
		}
	}
	for i := range s.artists {
		if slices.Contains(p["artistId"], s.artists[i].ID) {
			s.artists[i].Starred = ts
		}
	}
}

func (s *Server) applyRating(id string, rating int) {
	for i := range s.songs {
		if s.songs[i].ID == id {
			s.songs[i].UserRating = rating
		}
	}
	for i := range s.albums {
		if s.albums[i].ID == id {
			s.albums[i].UserRating = rating
		}
	}
	for i := range s.artists {
		if s.artists[i].ID == id {
			s.artists[i].UserRating = rating
		}
	}
}

func (s *Server) songJSON(sg Song) map[string]any {
	m := map[string]any{
		"id":            sg.ID,
		"title":         sg.Title,
		"artist":        sg.Artist,
		"artistId":      sg.ArtistID,
		"album":         sg.Album,
		"albumId":       sg.AlbumID,
		"displayArtist": sg.DisplayArtist,
		"sortName":      sg.SortName,
		"musicBrainzId": sg.MusicBrainzID,
		"comment":       sg.Comment,
		"suffix":        sg.Suffix,
		"genre":         sg.Genre,
		"genres":        itemGenres(sg.Genres),
		"track":         sg.Track,
		"discNumber":    sg.DiscNumber,
		"year":          sg.Year,
		"duration":      sg.Duration,
		"bitRate":       sg.BitRate,
		"bpm":           sg.BPM,
		"userRating":    sg.UserRating,
		"playCount":     sg.PlayCount,
	}
	s.setOptionalTS(m, "created", sg.Created)
	s.setOptionalTS(m, "starred", sg.Starred)
	s.setOptionalTS(m, "played", sg.Played)
	return m
}

func (s *Server) albumJSON(al Album) map[string]any {
	m := map[string]any{
		"id":            al.ID,
		"name":          al.Name,
		"artist":        al.Artist,
		"artistId":      al.ArtistID,
		"displayArtist": al.DisplayArtist,
		"musicBrainzId": al.MusicBrainzID,
		"genre":         al.Genre,
		"genres":        itemGenres(al.Genres),
		"year":          al.Year,
		"songCount":     al.SongCount,
		"duration":      al.Duration,
		"userRating":    al.UserRating,
		"playCount":     al.PlayCount,
		"isCompilation": al.IsCompilation,
	}
	s.setOptionalTS(m, "created", al.Created)
	s.setOptionalTS(m, "starred", al.Starred)
	if !s.opts.OmitAlbumPlayed {
		s.setOptionalTS(m, "played", al.Played)
	}
	return m
}

func (s *Server) artistJSON(ar Artist) map[string]any {
	roles := slices.Clone(ar.Roles)
	if roles == nil {
		roles = []string{}
	}
	m := map[string]any{
		"id":            ar.ID,
		"name":          ar.Name,
		"sortName":      ar.SortName,
		"musicBrainzId": ar.MusicBrainzID,
		"albumCount":    ar.AlbumCount,
		"userRating":    ar.UserRating,
		"roles":         roles,
	}
	s.setOptionalTS(m, "starred", ar.Starred)
	return m
}

func (s *Server) playlistJSON(pl Playlist, includeEntries bool) map[string]any {
	dur := 0
	entries := make([]map[string]any, 0, len(pl.TrackIDs))
	for _, id := range pl.TrackIDs {
		if sg := findBy(s.songs, func(x Song) bool { return x.ID == id }); sg != nil {
			dur += sg.Duration
			if includeEntries {
				entries = append(entries, s.songJSON(*sg))
			}
		} else if includeEntries {
			entries = append(entries, s.songJSON(Song{ID: id}))
		}
	}
	m := map[string]any{
		"id":        pl.ID,
		"name":      pl.Name,
		"comment":   pl.Comment,
		"owner":     pl.Owner,
		"public":    pl.Public,
		"readonly":  pl.Readonly,
		"songCount": len(pl.TrackIDs),
		"duration":  dur,
	}
	s.setOptionalTS(m, "created", pl.Created)
	s.setOptionalTS(m, "changed", pl.Changed)
	if includeEntries {
		m["entry"] = entries
	}
	return m
}

func (s *Server) scanStatusJSON() map[string]any {
	m := map[string]any{"scanning": s.scanStatus.Scanning}
	if s.scanStatus.Count != nil {
		m["count"] = *s.scanStatus.Count
	}
	return m
}

func (s *Server) setOptionalTS(m map[string]any, key, val string) {
	if val != "" {
		m[key] = val
		return
	}
	if s.opts.GonicEmptyTimestamps {
		m[key] = ""
	}
}

func (s *Server) writeOK(w http.ResponseWriter, body map[string]any) {
	body["status"] = "ok"
	body["version"] = "1.16.1"
	body["type"] = "testfake"
	body["serverVersion"] = "1.0.0"
	body["openSubsonic"] = true
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"subsonic-response": body})
}

func (s *Server) writeError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"subsonic-response": map[string]any{
			"status":        "failed",
			"version":       "1.16.1",
			"type":          "testfake",
			"serverVersion": "1.0.0",
			"openSubsonic":  true,
			"error": map[string]any{
				"code":    code,
				"message": msg,
			},
		},
	})
}

func (s *Server) clamp(n int) int {
	if s.opts.ClampPageSize > 0 && n > s.opts.ClampPageSize {
		return s.opts.ClampPageSize
	}
	return n
}

func findBy[T any](items []T, match func(T) bool) *T {
	for i := range items {
		if match(items[i]) {
			return &items[i]
		}
	}
	return nil
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func intParamOr(p url.Values, key string, def int) int {
	v, ok := parseIntParam(p, key)
	if !ok {
		return def
	}
	return v
}

func parseIntParam(p url.Values, key string) (int, bool) {
	raw := p.Get(key)
	if raw == "" {
		return 0, false
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, false
	}
	return v, true
}

func mapPage[T any](items []T, offset, count int, fn func(T) map[string]any) []map[string]any {
	if offset >= len(items) || count <= 0 {
		return []map[string]any{}
	}
	page := items[offset:min(offset+count, len(items))]
	out := make([]map[string]any, 0, len(page))
	for _, item := range page {
		out = append(out, fn(item))
	}
	return out
}

func itemGenres(genres []string) []map[string]any {
	out := make([]map[string]any, 0, len(genres))
	for _, g := range genres {
		out = append(out, map[string]any{"name": g})
	}
	return out
}

func hasGenre(single string, multi []string, target string) bool {
	return (single != "" && single == target) || slices.Contains(multi, target)
}

func cloneArtists(in []Artist) []Artist {
	out := slices.Clone(in)
	for i := range out {
		out[i].Roles = slices.Clone(out[i].Roles)
	}
	return out
}

func cloneAlbums(in []Album) []Album {
	out := slices.Clone(in)
	for i := range out {
		out[i].Genres = slices.Clone(out[i].Genres)
	}
	return out
}

func cloneSongs(in []Song) []Song {
	out := slices.Clone(in)
	for i := range out {
		out[i].Genres = slices.Clone(out[i].Genres)
	}
	return out
}

func clonePlaylists(in []Playlist) []Playlist {
	out := slices.Clone(in)
	for i := range out {
		out[i].TrackIDs = slices.Clone(out[i].TrackIDs)
	}
	return out
}

func clonePlayQueue(in *PlayQueue) *PlayQueue {
	if in == nil {
		return nil
	}
	cp := *in
	cp.TrackIDs = slices.Clone(in.TrackIDs)
	if in.CurrentIndex != nil {
		v := *in.CurrentIndex
		cp.CurrentIndex = &v
	}
	if in.Position != nil {
		v := *in.Position
		cp.Position = &v
	}
	return &cp
}

func cloneScanStatus(in ScanStatus) ScanStatus {
	if in.Count != nil {
		v := *in.Count
		in.Count = &v
	}
	return in
}
