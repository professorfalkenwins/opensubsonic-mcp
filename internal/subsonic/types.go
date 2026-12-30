package subsonic

// ResponseEnvelope wraps the top-level OpenSubsonic JSON response object.
type ResponseEnvelope struct {
	Response *SubsonicResponse `json:"subsonic-response"`
}

// SubsonicResponse holds the common envelope header and endpoint-specific payloads.
type SubsonicResponse struct {
	Status        string      `json:"status"`
	Version       string      `json:"version"`
	Type          string      `json:"type"`
	ServerVersion string      `json:"serverVersion"`
	OpenSubsonic  bool        `json:"openSubsonic"`
	Error         *WireError  `json:"error"`
	Extensions    []Extension `json:"openSubsonicExtensions"`

	MusicFolders     *MusicFolders  `json:"musicFolders"`
	Genres           *Genres        `json:"genres"`
	Song             *Child         `json:"song"`
	Album            *AlbumID3      `json:"album"`
	Artist           *ArtistID3     `json:"artist"`
	AlbumList2       *AlbumList2    `json:"albumList2"`
	RandomSongs      *SongsList     `json:"randomSongs"`
	SongsByGenre     *SongsList     `json:"songsByGenre"`
	SimilarSongs     *SongsList     `json:"similarSongs"`
	SimilarSongs2    *SongsList     `json:"similarSongs2"`
	ArtistInfo2      *ArtistInfo2   `json:"artistInfo2"`
	TopSongs         *SongsList     `json:"topSongs"`
	SonicMatch       []SonicMatch   `json:"sonicMatch"`
	Starred2         *Starred2      `json:"starred2"`
	SearchResult3    *SearchResult3 `json:"searchResult3"`
	Playlists        *Playlists     `json:"playlists"`
	Playlist         *Playlist      `json:"playlist"`
	PlayQueue        *PlayQueue     `json:"playQueue"`
	PlayQueueByIndex *PlayQueue     `json:"playQueueByIndex"`
	ScanStatus       *ScanStatus    `json:"scanStatus"`
}

// WireError represents the error object inside a status:"failed" Subsonic response.
type WireError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Extension represents an entry in openSubsonicExtensions.
type Extension struct {
	Name     string `json:"name"`
	Versions []int  `json:"versions"`
}

// Capabilities caches OpenSubsonic version-1 extension flags for the process lifetime.
type Capabilities struct {
	FormPost             bool
	IndexBasedQueue      bool
	APIKeyAuthentication bool
	TopSongsByArtistID   bool
	SonicSimilarity      bool
}

// ServerInfo summarizes ping and extension probe responses for get_server_info.
type ServerInfo struct {
	Type            string
	ServerVersion   string
	SubsonicVersion string
	OpenSubsonic    bool
	Extensions      []Extension
}

// MusicFolders wraps the musicFolders.musicFolder array.
type MusicFolders struct {
	MusicFolder []MusicFolder `json:"musicFolder"`
}

// MusicFolder represents a library folder entry.
type MusicFolder struct {
	ID   StringID `json:"id"`
	Name string   `json:"name"`
}

// Genres wraps the genres.genre array.
type Genres struct {
	Genre []Genre `json:"genre"`
}

// Genre represents a genre summary entry returned by getGenres.
type Genre struct {
	Value      string `json:"value"`
	SongCount  int    `json:"songCount"`
	AlbumCount int    `json:"albumCount"`
}

// ItemGenre represents a structured OpenSubsonic genre object on Child/AlbumID3.
type ItemGenre struct {
	Name string `json:"name"`
}

// Child represents a track returned by getSong, getAlbum, getPlaylist, getPlayQueue, search3, etc.
type Child struct {
	ID            string       `json:"id"`
	Title         string       `json:"title"`
	Artist        string       `json:"artist"`
	ArtistID      string       `json:"artistId"`
	Album         string       `json:"album"`
	AlbumID       string       `json:"albumId"`
	Track         int          `json:"track"`
	DiscNumber    int          `json:"discNumber"`
	Year          int          `json:"year"`
	Genre         string       `json:"genre"`
	Genres        []ItemGenre  `json:"genres"`
	Duration      int          `json:"duration"`
	UserRating    int          `json:"userRating"`
	Starred       OptionalTime `json:"starred"`
	PlayCount     int          `json:"playCount"`
	Played        OptionalTime `json:"played"`
	Created       OptionalTime `json:"created"`
	BPM           int          `json:"bpm"`
	Comment       string       `json:"comment"`
	SortName      string       `json:"sortName"`
	MusicBrainzID string       `json:"musicBrainzId"`
	DisplayArtist string       `json:"displayArtist"`
	BitRate       int          `json:"bitRate"`
	Suffix        string       `json:"suffix"`
}

// AlbumID3 represents an album entry (with optional Song list on getAlbum).
type AlbumID3 struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Artist        string       `json:"artist"`
	ArtistID      string       `json:"artistId"`
	Year          int          `json:"year"`
	Genre         string       `json:"genre"`
	Genres        []ItemGenre  `json:"genres"`
	SongCount     int          `json:"songCount"`
	Duration      int          `json:"duration"`
	UserRating    int          `json:"userRating"`
	Starred       OptionalTime `json:"starred"`
	PlayCount     int          `json:"playCount"`
	Played        OptionalTime `json:"played"`
	Created       OptionalTime `json:"created"`
	MusicBrainzID string       `json:"musicBrainzId"`
	DisplayArtist string       `json:"displayArtist"`
	IsCompilation bool         `json:"isCompilation"`
	Song          []Child      `json:"song"`
}

// ArtistID3 represents an artist entry (with optional Album list on getArtist / artistWithAlbumsID3).
type ArtistID3 struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	AlbumCount    int          `json:"albumCount"`
	UserRating    int          `json:"userRating"`
	Starred       OptionalTime `json:"starred"`
	SortName      string       `json:"sortName"`
	MusicBrainzID string       `json:"musicBrainzId"`
	Roles         []string     `json:"roles"`
	Album         []AlbumID3   `json:"album"`
}

// AlbumList2 wraps albumList2.album.
type AlbumList2 struct {
	Album []AlbumID3 `json:"album"`
}

// SongsList wraps randomSongs.song and songsByGenre.song.
type SongsList struct {
	Song []Child `json:"song"`
}

// Starred2 wraps starred2.{song,album,artist}.
type Starred2 struct {
	Song   []Child     `json:"song"`
	Album  []AlbumID3  `json:"album"`
	Artist []ArtistID3 `json:"artist"`
}

// SearchResult3 wraps searchResult3.{song,album,artist}.
type SearchResult3 struct {
	Song   []Child     `json:"song"`
	Album  []AlbumID3  `json:"album"`
	Artist []ArtistID3 `json:"artist"`
}

// Playlists wraps playlists.playlist.
type Playlists struct {
	Playlist []Playlist `json:"playlist"`
}

// Playlist represents a playlist header with optional track entries on getPlaylist.
type Playlist struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Comment   string       `json:"comment"`
	Owner     string       `json:"owner"`
	Public    bool         `json:"public"`
	Readonly  bool         `json:"readonly"`
	SongCount int          `json:"songCount"`
	Duration  int          `json:"duration"`
	Created   OptionalTime `json:"created"`
	Changed   OptionalTime `json:"changed"`
	Entry     []Child      `json:"entry"`
}

// PlayQueue represents either playQueue or playQueueByIndex.
type PlayQueue struct {
	Current      *string      `json:"current"`
	CurrentIndex *int         `json:"currentIndex"`
	Position     *int64       `json:"position"`
	Username     *string      `json:"username"`
	Changed      OptionalTime `json:"changed"`
	ChangedBy    string       `json:"changedBy"`
	Entry        []Child      `json:"entry"`
}

// ScanStatus represents getScanStatus and startScan responses.
type ScanStatus struct {
	Scanning bool   `json:"scanning"`
	Count    *int64 `json:"count"`
}

// ArtistInfo2 represents the artistInfo2 response payload.
type ArtistInfo2 struct {
	Biography      string      `json:"biography"`
	MusicBrainzID  string      `json:"musicBrainzId"`
	LastFMURL      string      `json:"lastFmUrl"`
	SmallImageURL  string      `json:"smallImageUrl"`
	MediumImageURL string      `json:"mediumImageUrl"`
	LargeImageURL  string      `json:"largeImageUrl"`
	SimilarArtist  []ArtistID3 `json:"similarArtist"`
}

// SonicMatch represents an entry in the top-level sonicMatch array from getSonicSimilarTracks or findSonicPath.
type SonicMatch struct {
	Entry      Child   `json:"entry"`
	Similarity float64 `json:"similarity"`
}
