package subsonic

import (
	"context"
	"net/url"
	"strconv"
)

// AlbumList2Params configures getAlbumList2.
type AlbumList2Params struct {
	Type          string
	Size          int
	Offset        int
	FromYear      *int
	ToYear        *int
	Genre         string
	MusicFolderID string
}

// RandomSongsParams configures getRandomSongs.
type RandomSongsParams struct {
	Size          int
	FromYear      *int
	ToYear        *int
	Genre         string
	MusicFolderID string
}

// SongsByGenreParams configures getSongsByGenre.
type SongsByGenreParams struct {
	Genre         string
	Count         int
	Offset        int
	MusicFolderID string
}

// SimilarSongsParams configures getSimilarSongs and getSimilarSongs2.
type SimilarSongsParams struct {
	ID    string
	Count int
}

// ArtistInfo2Params configures getArtistInfo2.
type ArtistInfo2Params struct {
	ID                string
	Count             *int
	IncludeNotPresent *bool
}

// TopSongsParams configures getTopSongs.
type TopSongsParams struct {
	Artist string
	ID     string
	Count  int
}

// SonicSimilarTracksParams configures getSonicSimilarTracks.
type SonicSimilarTracksParams struct {
	ID    string
	Count int
}

// SonicPathParams configures findSonicPath.
type SonicPathParams struct {
	StartSongID string
	EndSongID   string
	Count       int
}

// Search3Params configures search3.
type Search3Params struct {
	Query         string
	ArtistCount   int
	ArtistOffset  int
	AlbumCount    int
	AlbumOffset   int
	SongCount     int
	SongOffset    int
	MusicFolderID string
}

// UpdatePlaylistParams configures updatePlaylist using pointer fields so nil omits and "" clears.
type UpdatePlaylistParams struct {
	PlaylistID          string
	Name                *string
	Comment             *string
	Public              *bool
	SongIDsToAdd        []string
	SongIndicesToRemove []int
}

// StarParams configures star and unstar.
type StarParams struct {
	IDs       []string
	AlbumIDs  []string
	ArtistIDs []string
}

// SavePlayQueueParams configures savePlayQueue and savePlayQueueByIndex.
type SavePlayQueueParams struct {
	IDs          []string
	Current      *string
	CurrentIndex *int
	Position     *int64
}

// ScrobbleParams configures scrobble.
type ScrobbleParams struct {
	ID         string
	Submission bool
	Time       *int64
}

// --- Read endpoints (23, retrySafe: true) ---

// Ping calls /rest/ping.
func (c *Client) Ping(ctx context.Context) error {
	_, err := c.call(ctx, "ping", nil, true)
	return err
}

// GetServerInfo calls live ping and getOpenSubsonicExtensions, priming cached capabilities on success.
func (c *Client) GetServerInfo(ctx context.Context) (*ServerInfo, error) {
	pingResp, err := c.call(ctx, "ping", nil, true)
	if err != nil {
		return nil, err
	}
	exts, err := c.GetOpenSubsonicExtensions(ctx)
	if err != nil {
		return nil, err
	}
	return &ServerInfo{
		Type:            pingResp.Type,
		ServerVersion:   pingResp.ServerVersion,
		SubsonicVersion: pingResp.Version,
		OpenSubsonic:    pingResp.OpenSubsonic,
		Extensions:      exts,
	}, nil
}

// GetOpenSubsonicExtensions calls unauthenticated /rest/getOpenSubsonicExtensions directly
// (skipping the lazy probe guard) and caches capabilities on HTTP 200 status:"ok".
func (c *Client) GetOpenSubsonicExtensions(ctx context.Context) ([]Extension, error) {
	resp, err := c.probeExtensions(ctx)
	if err != nil {
		return nil, err
	}
	c.storeCapabilities(parseCapabilities(resp.Extensions))
	return resp.Extensions, nil
}

// GetMusicFolders calls /rest/getMusicFolders.
func (c *Client) GetMusicFolders(ctx context.Context) ([]MusicFolder, error) {
	resp, err := c.call(ctx, "getMusicFolders", nil, true)
	if err != nil {
		return nil, err
	}
	if resp.MusicFolders == nil {
		return nil, nil
	}
	return resp.MusicFolders.MusicFolder, nil
}

// GetGenres calls /rest/getGenres.
func (c *Client) GetGenres(ctx context.Context) ([]Genre, error) {
	resp, err := c.call(ctx, "getGenres", nil, true)
	if err != nil {
		return nil, err
	}
	if resp.Genres == nil {
		return nil, nil
	}
	return resp.Genres.Genre, nil
}

// GetSong calls /rest/getSong.
func (c *Client) GetSong(ctx context.Context, id string) (*Child, error) {
	resp, err := c.call(ctx, "getSong", idQuery(id), true)
	if err != nil {
		return nil, err
	}
	return resp.Song, nil
}

// GetAlbum calls /rest/getAlbum.
func (c *Client) GetAlbum(ctx context.Context, id string) (*AlbumID3, error) {
	resp, err := c.call(ctx, "getAlbum", idQuery(id), true)
	if err != nil {
		return nil, err
	}
	return resp.Album, nil
}

// GetArtist calls /rest/getArtist.
func (c *Client) GetArtist(ctx context.Context, id string) (*ArtistID3, error) {
	resp, err := c.call(ctx, "getArtist", idQuery(id), true)
	if err != nil {
		return nil, err
	}
	return resp.Artist, nil
}

// GetAlbumList2 calls /rest/getAlbumList2.
func (c *Client) GetAlbumList2(ctx context.Context, p AlbumList2Params) ([]AlbumID3, error) {
	q := url.Values{"type": {p.Type}}
	setPosInt(q, "size", p.Size)
	setPosInt(q, "offset", p.Offset)
	setOptInt(q, "fromYear", p.FromYear)
	setOptInt(q, "toYear", p.ToYear)
	setNonEmpty(q, "genre", p.Genre)
	setNonEmpty(q, "musicFolderId", p.MusicFolderID)
	resp, err := c.call(ctx, "getAlbumList2", q, true)
	if err != nil {
		return nil, err
	}
	if resp.AlbumList2 == nil {
		return nil, nil
	}
	return resp.AlbumList2.Album, nil
}

// GetRandomSongs calls /rest/getRandomSongs.
func (c *Client) GetRandomSongs(ctx context.Context, p RandomSongsParams) ([]Child, error) {
	q := url.Values{}
	setPosInt(q, "size", p.Size)
	setOptInt(q, "fromYear", p.FromYear)
	setOptInt(q, "toYear", p.ToYear)
	setNonEmpty(q, "genre", p.Genre)
	setNonEmpty(q, "musicFolderId", p.MusicFolderID)
	resp, err := c.call(ctx, "getRandomSongs", q, true)
	if err != nil {
		return nil, err
	}
	if resp.RandomSongs == nil {
		return nil, nil
	}
	return resp.RandomSongs.Song, nil
}

// GetSongsByGenre calls /rest/getSongsByGenre.
func (c *Client) GetSongsByGenre(ctx context.Context, p SongsByGenreParams) ([]Child, error) {
	q := url.Values{"genre": {p.Genre}}
	setPosInt(q, "count", p.Count)
	setPosInt(q, "offset", p.Offset)
	setNonEmpty(q, "musicFolderId", p.MusicFolderID)
	resp, err := c.call(ctx, "getSongsByGenre", q, true)
	if err != nil {
		return nil, err
	}
	if resp.SongsByGenre == nil {
		return nil, nil
	}
	return resp.SongsByGenre.Song, nil
}

// GetSimilarSongs calls /rest/getSimilarSongs.
func (c *Client) GetSimilarSongs(ctx context.Context, p SimilarSongsParams) ([]Child, error) {
	q := idQuery(p.ID)
	setPosInt(q, "count", p.Count)
	resp, err := c.call(ctx, "getSimilarSongs", q, true)
	if err != nil {
		return nil, err
	}
	if resp.SimilarSongs == nil {
		return nil, nil
	}
	return resp.SimilarSongs.Song, nil
}

// GetSimilarSongs2 calls /rest/getSimilarSongs2.
func (c *Client) GetSimilarSongs2(ctx context.Context, p SimilarSongsParams) ([]Child, error) {
	q := idQuery(p.ID)
	setPosInt(q, "count", p.Count)
	resp, err := c.call(ctx, "getSimilarSongs2", q, true)
	if err != nil {
		return nil, err
	}
	if resp.SimilarSongs2 == nil {
		return nil, nil
	}
	return resp.SimilarSongs2.Song, nil
}

// GetArtistInfo2 calls /rest/getArtistInfo2.
func (c *Client) GetArtistInfo2(ctx context.Context, p ArtistInfo2Params) (*ArtistInfo2, error) {
	q := idQuery(p.ID)
	setOptInt(q, "count", p.Count)
	if p.IncludeNotPresent != nil {
		q.Set("includeNotPresent", strconv.FormatBool(*p.IncludeNotPresent))
	}
	resp, err := c.call(ctx, "getArtistInfo2", q, true)
	if err != nil {
		return nil, err
	}
	return resp.ArtistInfo2, nil
}

// GetTopSongs calls /rest/getTopSongs.
func (c *Client) GetTopSongs(ctx context.Context, p TopSongsParams) ([]Child, error) {
	q := url.Values{}
	setNonEmpty(q, "artist", p.Artist)
	setNonEmpty(q, "id", p.ID)
	setPosInt(q, "count", p.Count)
	resp, err := c.call(ctx, "getTopSongs", q, true)
	if err != nil {
		return nil, err
	}
	if resp.TopSongs == nil {
		return nil, nil
	}
	return resp.TopSongs.Song, nil
}

// GetSonicSimilarTracks calls /rest/getSonicSimilarTracks.
func (c *Client) GetSonicSimilarTracks(ctx context.Context, p SonicSimilarTracksParams) ([]SonicMatch, error) {
	q := idQuery(p.ID)
	setPosInt(q, "count", p.Count)
	resp, err := c.call(ctx, "getSonicSimilarTracks", q, true)
	if err != nil {
		return nil, err
	}
	return resp.SonicMatch, nil
}

// FindSonicPath calls /rest/findSonicPath.
func (c *Client) FindSonicPath(ctx context.Context, p SonicPathParams) ([]SonicMatch, error) {
	q := url.Values{
		"startSongId": {p.StartSongID},
		"endSongId":   {p.EndSongID},
	}
	setPosInt(q, "count", p.Count)
	resp, err := c.call(ctx, "findSonicPath", q, true)
	if err != nil {
		return nil, err
	}
	return resp.SonicMatch, nil
}

// GetStarred2 calls /rest/getStarred2.
func (c *Client) GetStarred2(ctx context.Context, musicFolderID string) (*Starred2, error) {
	q := url.Values{}
	setNonEmpty(q, "musicFolderId", musicFolderID)
	resp, err := c.call(ctx, "getStarred2", q, true)
	if err != nil {
		return nil, err
	}
	if resp.Starred2 == nil {
		return &Starred2{}, nil
	}
	return resp.Starred2, nil
}

// Search3 calls /rest/search3, sending explicit 0 values for unused entity counts.
func (c *Client) Search3(ctx context.Context, p Search3Params) (*SearchResult3, error) {
	q := url.Values{
		"query":        {p.Query},
		"artistCount":  {strconv.Itoa(p.ArtistCount)},
		"artistOffset": {strconv.Itoa(p.ArtistOffset)},
		"albumCount":   {strconv.Itoa(p.AlbumCount)},
		"albumOffset":  {strconv.Itoa(p.AlbumOffset)},
		"songCount":    {strconv.Itoa(p.SongCount)},
		"songOffset":   {strconv.Itoa(p.SongOffset)},
	}
	setNonEmpty(q, "musicFolderId", p.MusicFolderID)
	resp, err := c.call(ctx, "search3", q, true)
	if err != nil {
		return nil, err
	}
	if resp.SearchResult3 == nil {
		return &SearchResult3{}, nil
	}
	return resp.SearchResult3, nil
}

// GetPlaylists calls /rest/getPlaylists.
func (c *Client) GetPlaylists(ctx context.Context) ([]Playlist, error) {
	resp, err := c.call(ctx, "getPlaylists", nil, true)
	if err != nil {
		return nil, err
	}
	if resp.Playlists == nil {
		return nil, nil
	}
	return resp.Playlists.Playlist, nil
}

// GetPlaylist calls /rest/getPlaylist.
func (c *Client) GetPlaylist(ctx context.Context, id string) (*Playlist, error) {
	resp, err := c.call(ctx, "getPlaylist", idQuery(id), true)
	if err != nil {
		return nil, err
	}
	return resp.Playlist, nil
}

// GetPlayQueue calls /rest/getPlayQueue.
func (c *Client) GetPlayQueue(ctx context.Context) (*PlayQueue, error) {
	resp, err := c.call(ctx, "getPlayQueue", nil, true)
	if err != nil {
		return nil, err
	}
	return resp.PlayQueue, nil
}

// GetPlayQueueByIndex calls /rest/getPlayQueueByIndex.
func (c *Client) GetPlayQueueByIndex(ctx context.Context) (*PlayQueue, error) {
	resp, err := c.call(ctx, "getPlayQueueByIndex", nil, true)
	if err != nil {
		return nil, err
	}
	return resp.PlayQueueByIndex, nil
}

// GetScanStatus calls /rest/getScanStatus.
func (c *Client) GetScanStatus(ctx context.Context) (*ScanStatus, error) {
	resp, err := c.call(ctx, "getScanStatus", nil, true)
	if err != nil {
		return nil, err
	}
	return resp.ScanStatus, nil
}

// --- Write endpoints (10, retrySafe: false) ---

// CreatePlaylist calls /rest/createPlaylist without playlistId.
func (c *Client) CreatePlaylist(ctx context.Context, name string, songIDs []string) (*Playlist, error) {
	q := url.Values{}
	q.Set("name", name)
	for _, id := range songIDs {
		q.Add("songId", id)
	}
	resp, err := c.call(ctx, "createPlaylist", q, false)
	if err != nil {
		return nil, err
	}
	return resp.Playlist, nil
}

// UpdatePlaylist calls /rest/updatePlaylist.
func (c *Client) UpdatePlaylist(ctx context.Context, p UpdatePlaylistParams) error {
	q := url.Values{}
	q.Set("playlistId", p.PlaylistID)
	if p.Name != nil {
		q.Set("name", *p.Name)
	}
	if p.Comment != nil {
		q.Set("comment", *p.Comment)
	}
	if p.Public != nil {
		q.Set("public", strconv.FormatBool(*p.Public))
	}
	for _, id := range p.SongIDsToAdd {
		q.Add("songIdToAdd", id)
	}
	for _, idx := range p.SongIndicesToRemove {
		q.Add("songIndexToRemove", strconv.Itoa(idx))
	}
	_, err := c.call(ctx, "updatePlaylist", q, false)
	return err
}

// DeletePlaylist calls /rest/deletePlaylist.
func (c *Client) DeletePlaylist(ctx context.Context, id string) error {
	_, err := c.call(ctx, "deletePlaylist", idQuery(id), false)
	return err
}

// Star calls /rest/star.
func (c *Client) Star(ctx context.Context, p StarParams) error {
	_, err := c.call(ctx, "star", encodeStarParams(p), false)
	return err
}

// Unstar calls /rest/unstar.
func (c *Client) Unstar(ctx context.Context, p StarParams) error {
	_, err := c.call(ctx, "unstar", encodeStarParams(p), false)
	return err
}

func encodeStarParams(p StarParams) url.Values {
	q := url.Values{}
	for _, id := range p.IDs {
		q.Add("id", id)
	}
	for _, id := range p.AlbumIDs {
		q.Add("albumId", id)
	}
	for _, id := range p.ArtistIDs {
		q.Add("artistId", id)
	}
	return q
}

// SetRating calls /rest/setRating.
func (c *Client) SetRating(ctx context.Context, id string, rating int) error {
	q := url.Values{}
	q.Set("id", id)
	q.Set("rating", strconv.Itoa(rating))
	_, err := c.call(ctx, "setRating", q, false)
	return err
}

// SavePlayQueue calls /rest/savePlayQueue.
func (c *Client) SavePlayQueue(ctx context.Context, p SavePlayQueueParams) error {
	_, err := c.call(ctx, "savePlayQueue", encodePlayQueueParams(p, false), false)
	return err
}

// SavePlayQueueByIndex calls /rest/savePlayQueueByIndex.
func (c *Client) SavePlayQueueByIndex(ctx context.Context, p SavePlayQueueParams) error {
	_, err := c.call(ctx, "savePlayQueueByIndex", encodePlayQueueParams(p, true), false)
	return err
}

func encodePlayQueueParams(p SavePlayQueueParams, byIndex bool) url.Values {
	q := url.Values{}
	for _, id := range p.IDs {
		q.Add("id", id)
	}
	if byIndex {
		setOptInt(q, "currentIndex", p.CurrentIndex)
	} else if p.Current != nil {
		q.Set("current", *p.Current)
	}
	if p.Position != nil {
		q.Set("position", strconv.FormatInt(*p.Position, 10))
	}
	return q
}

func idQuery(id string) url.Values { return url.Values{"id": {id}} }

func setNonEmpty(q url.Values, k, v string) {
	if v != "" {
		q.Set(k, v)
	}
}

func setPosInt(q url.Values, k string, v int) {
	if v > 0 {
		q.Set(k, strconv.Itoa(v))
	}
}

func setOptInt(q url.Values, k string, v *int) {
	if v != nil {
		q.Set(k, strconv.Itoa(*v))
	}
}

// Scrobble calls /rest/scrobble.
func (c *Client) Scrobble(ctx context.Context, p ScrobbleParams) error {
	q := url.Values{}
	q.Set("id", p.ID)
	q.Set("submission", strconv.FormatBool(p.Submission))
	if p.Time != nil {
		q.Set("time", strconv.FormatInt(*p.Time, 10))
	}
	_, err := c.call(ctx, "scrobble", q, false)
	return err
}

// StartScan calls /rest/startScan.
func (c *Client) StartScan(ctx context.Context) (*ScanStatus, error) {
	resp, err := c.call(ctx, "startScan", nil, false)
	if err != nil {
		return nil, err
	}
	return resp.ScanStatus, nil
}
