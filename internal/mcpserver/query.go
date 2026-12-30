package mcpserver

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

const (
	upstreamPageSize    = 500
	defaultLimit        = 50
	maxWindow           = 500
	progressMinInterval = 250 * time.Millisecond
)

// QueryClient defines the subset of *subsonic.Client methods used by QueryEngine.
type QueryClient interface {
	GetGenres(ctx context.Context) ([]subsonic.Genre, error)
	GetAlbum(ctx context.Context, id string) (*subsonic.AlbumID3, error)
	GetArtist(ctx context.Context, id string) (*subsonic.ArtistID3, error)
	GetStarred2(ctx context.Context, musicFolderID string) (*subsonic.Starred2, error)
	GetRandomSongs(ctx context.Context, p subsonic.RandomSongsParams) ([]subsonic.Child, error)
	GetSongsByGenre(ctx context.Context, p subsonic.SongsByGenreParams) ([]subsonic.Child, error)
	GetAlbumList2(ctx context.Context, p subsonic.AlbumList2Params) ([]subsonic.AlbumID3, error)
	Search3(ctx context.Context, p subsonic.Search3Params) (*subsonic.SearchResult3, error)
}

var _ QueryClient = (*subsonic.Client)(nil)

// ProgressFunc receives cumulative raw items scanned, throttled to >= 250ms.
type ProgressFunc func(itemsScanned int)

// QueryStats summarizes upstream call metrics for structured slog telemetry.
type QueryStats struct {
	Route         string
	UpstreamCalls int
	PagesScanned  int
	ItemsScanned  int
	ItemsMatched  int
}

// PageResult is the uniform pagination envelope returned by list_* and nested collection tools.
type PageResult struct {
	Items        []map[string]any `json:"items"`
	Returned     int              `json:"returned"`
	Limit        int              `json:"limit"`
	Offset       int              `json:"offset"`
	HasMore      bool             `json:"has_more"`
	ScannedCount int              `json:"scanned_count"`
	Route        string           `json:"route"`
	Total        *int             `json:"total,omitempty"`
	Warnings     []string         `json:"warnings,omitempty"`
}

// CommonFilterParams holds filter, sort, pagination, and projection parameters shared across list_* tools.
type CommonFilterParams struct {
	Query              string
	ArtistID           string
	AlbumID            string
	Starred            *bool
	MinRating          *int
	MinRatingOrStarred *int
	MinPlayCount       *int
	PlayedState        string
	PlayedBefore       string
	PlayedAfter        string
	IncludeNullPlayed  bool
	Genres             []string
	MinYear            *int
	MaxYear            *int
	MusicFolderID      *string
	SortBy             string
	Limit              *int
	Offset             int
	Fields             []string
}

// QueryEngine routes, filters, deduplicates, sorts, and projects list_* queries.
type QueryEngine struct {
	Client               QueryClient
	DefaultMusicFolderID string
	MaxPages             int
	ScanTimeout          time.Duration
	RNG                  *rand.Rand
	Now                  func() time.Time
}

type validatedQuery struct {
	raw           CommonFilterParams
	query         string // trimmed; whitespace-only becomes ""
	queryTokens   []string
	playedState   string // "any", "played", "unplayed"
	playedAfter   *time.Time
	playedBefore  *time.Time
	genresLower   []string
	limit         int
	offset        int
	fields        []string
	tracksPlayed  bool // query filters or sorts on played (excluding played_state)
	isRandom      bool
	isUnsorted    bool
	maxPages      int
	scanTimeout   time.Duration
	now           func() time.Time
	genreResolved bool
	genreExact    string
	genreOK       bool
}

func (e *QueryEngine) validate(p CommonFilterParams, allowedSort, defFields, allowFields []string) (validatedQuery, error) {
	now := e.Now
	if now == nil {
		now = time.Now
	}
	q := validatedQuery{
		raw:         p,
		query:       strings.TrimSpace(p.Query),
		offset:      p.Offset,
		maxPages:    cmp.Or(e.MaxPages, 100),
		scanTimeout: cmp.Or(e.ScanTimeout, 25*time.Second),
		now:         now,
	}
	if q.query != "" {
		q.queryTokens = strings.Fields(strings.ToLower(q.query))
	}
	if p.Limit == nil {
		q.limit = defaultLimit
	} else {
		q.limit = *p.Limit
	}
	if q.limit <= 0 {
		return q, fmt.Errorf("limit must be > 0 (got %d)", q.limit)
	}
	if q.offset < 0 {
		return q, fmt.Errorf("offset must be >= 0 (got %d)", q.offset)
	}
	if q.offset+q.limit > maxWindow {
		return q, fmt.Errorf("offset + limit must be <= %d (got %d)", maxWindow, q.offset+q.limit)
	}
	if p.SortBy != "" && !slices.Contains(allowedSort, p.SortBy) {
		return q, fmt.Errorf("unknown sort_by %q (valid values: %s)", p.SortBy, strings.Join(allowedSort, ", "))
	}
	q.isRandom = p.SortBy == "random"
	q.isUnsorted = p.SortBy == ""
	if q.isRandom && q.offset > 0 {
		return q, fmt.Errorf("offset must be 0 when sort_by=\"random\"")
	}
	if p.MinRating != nil && (*p.MinRating < 1 || *p.MinRating > 5) {
		return q, fmt.Errorf("min_rating must be between 1 and 5 (got %d)", *p.MinRating)
	}
	if p.MinRatingOrStarred != nil && (*p.MinRatingOrStarred < 1 || *p.MinRatingOrStarred > 5) {
		return q, fmt.Errorf("min_rating_or_starred must be between 1 and 5 (got %d)", *p.MinRatingOrStarred)
	}
	if p.MinPlayCount != nil && *p.MinPlayCount < 0 {
		return q, fmt.Errorf("min_play_count must be >= 0 (got %d)", *p.MinPlayCount)
	}
	switch p.PlayedState {
	case "", "any":
		q.playedState = "any"
	case "played", "unplayed":
		q.playedState = p.PlayedState
	default:
		return q, fmt.Errorf("invalid played_state %q (must be any, played, or unplayed)", p.PlayedState)
	}
	if p.IncludeNullPlayed && (p.PlayedBefore == "" || p.PlayedAfter != "") {
		return q, fmt.Errorf("include_null_played=true is only valid when played_before is set and played_after is omitted")
	}
	var err error
	var afterCmp, beforeCmp *time.Time
	if p.PlayedAfter != "" {
		t, _, err := parseFilterDate(p.PlayedAfter, false)
		if err != nil {
			return q, fmt.Errorf("invalid played_after: %w", err)
		}
		q.playedAfter = &t
		afterCmp = &t
	}
	if p.PlayedBefore != "" {
		t, dayStart, err := parseFilterDate(p.PlayedBefore, true)
		if err != nil {
			return q, fmt.Errorf("invalid played_before: %w", err)
		}
		q.playedBefore = &t
		beforeCmp = &dayStart
	}
	if afterCmp != nil && beforeCmp != nil && afterCmp.After(*beforeCmp) {
		return q, fmt.Errorf("played_after (%s) must not be after played_before (%s)", p.PlayedAfter, p.PlayedBefore)
	}
	if p.MinYear != nil && *p.MinYear < 0 {
		return q, fmt.Errorf("min_year must be >= 0 (got %d)", *p.MinYear)
	}
	if p.MaxYear != nil && *p.MaxYear < 0 {
		return q, fmt.Errorf("max_year must be >= 0 (got %d)", *p.MaxYear)
	}
	if p.MinYear != nil && p.MaxYear != nil && *p.MinYear > *p.MaxYear {
		return q, fmt.Errorf("min_year (%d) must not exceed max_year (%d)", *p.MinYear, *p.MaxYear)
	}
	for _, g := range p.Genres {
		tg := strings.TrimSpace(g)
		if tg == "" {
			return q, fmt.Errorf("genres must not contain empty or whitespace-only entries")
		}
		q.genresLower = append(q.genresLower, strings.ToLower(tg))
	}
	q.fields, err = ResolveFields(p.Fields, defFields, allowFields)
	if err != nil {
		return q, err
	}
	q.tracksPlayed = p.PlayedBefore != "" || p.PlayedAfter != "" || p.SortBy == "played_asc" || p.SortBy == "played_desc"
	return q, nil
}

// parseFilterDate returns (comparisonBound, validationInstant, err).
// For YYYY-MM-DD: played_after -> >= day 00:00Z; played_before -> < next day 00:00Z (validationInstant = day 00:00Z).
func parseFilterDate(raw string, isBefore bool) (time.Time, time.Time, error) {
	s := strings.TrimSpace(raw)
	if len(s) == 10 {
		d, err := time.Parse("2006-01-02", s)
		if err == nil {
			day := d.UTC()
			if isBefore {
				return day.Add(24 * time.Hour), day, nil
			}
			return day, day, nil
		}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("expected YYYY-MM-DD or RFC 3339 timestamp, got %q", raw)
	}
	u := t.UTC()
	return u, u, nil
}

func (e *QueryEngine) resolveFolder(p CommonFilterParams, idScoped bool) (string, error) {
	if idScoped {
		if p.MusicFolderID != nil && *p.MusicFolderID != "" {
			return "", fmt.Errorf("music_folder_id cannot be specified on ID-scoped route")
		}
		return "", nil
	}
	if p.MusicFolderID == nil {
		return e.DefaultMusicFolderID, nil
	}
	return *p.MusicFolderID, nil
}

func (e *QueryEngine) resolveCanonicalGenre(ctx context.Context, q *validatedQuery, stats *QueryStats) (string, bool, error) {
	if q.genreResolved {
		return q.genreExact, q.genreOK, nil
	}
	q.genreResolved = true
	if len(q.raw.Genres) != 1 {
		return "", false, nil
	}
	target := strings.TrimSpace(q.raw.Genres[0])
	stats.UpstreamCalls++
	genres, err := e.Client.GetGenres(ctx)
	if err != nil {
		return "", false, err
	}
	var match string
	matches := 0
	for _, g := range genres {
		if strings.EqualFold(strings.TrimSpace(g.Value), target) {
			match = g.Value
			matches++
		}
	}
	if matches == 1 {
		q.genreExact = match
		q.genreOK = true
		return match, true, nil
	}
	return "", false, nil
}

type warningTracker struct {
	withPlayCount int
	withPlayedTS  int
	missingPlayed int
}

func (w *warningTracker) observe(playCount int, played *time.Time) {
	if playCount > 0 {
		w.withPlayCount++
		if played == nil {
			w.missingPlayed++
		}
	}
	if played != nil {
		w.withPlayedTS++
	}
}

func (w *warningTracker) warnings(kind string, active bool) []string {
	if !active || w.withPlayCount == 0 {
		return nil
	}
	if w.withPlayedTS == 0 {
		if kind == "album" {
			return []string{fmt.Sprintf("0 of %d played albums carried played timestamps; try list_tracks or get_album for listening history", w.withPlayCount)}
		}
		return []string{fmt.Sprintf("0 of %d played tracks carried played timestamps; try min_play_count, played_state, or sort_by=\"play_count_asc\"", w.withPlayCount)}
	}
	if w.missingPlayed > 0 {
		return []string{fmt.Sprintf("%d of %d played %ss lacked played timestamps and were treated as null (NULLS LAST, or excluded from played_before when include_null_played is false)", w.missingPlayed, w.withPlayCount, kind)}
	}
	return nil
}

type accumulator[T any] struct {
	q         validatedQuery
	rng       *rand.Rand
	seen      map[string]struct{}
	matched   int
	unsorted  []T
	heap      *TopKHeap[T]
	reservoir *Reservoir[T]
	warnings  warningTracker
	lastEmit  time.Time
}

func newAccumulator[T any](q validatedQuery, rng *rand.Rand, less func(a, b T) bool) *accumulator[T] {
	a := &accumulator[T]{
		q:    q,
		rng:  rng,
		seen: make(map[string]struct{}),
	}
	k := q.offset + q.limit
	switch {
	case q.isRandom:
		a.reservoir = NewReservoir[T](q.limit, rng)
	case q.isUnsorted:
		a.unsorted = make([]T, 0, k+1)
	default:
		a.heap = NewTopKHeap[T](k, less)
	}
	return a
}

func (a *accumulator[T]) addMatch(item T) {
	a.matched++
	switch {
	case a.q.isRandom:
		a.reservoir.Push(item)
	case a.q.isUnsorted:
		if len(a.unsorted) < a.q.offset+a.q.limit+1 {
			a.unsorted = append(a.unsorted, item)
		}
	default:
		a.heap.Push(item)
	}
}

func (a *accumulator[T]) earlyDone() bool {
	return a.q.isUnsorted && len(a.unsorted) >= a.q.offset+a.q.limit+1
}

func (a *accumulator[T]) maybeProgress(fn ProgressFunc, scanned int) {
	if fn == nil {
		return
	}
	now := a.q.now()
	if a.lastEmit.IsZero() || now.Sub(a.lastEmit) >= progressMinInterval {
		a.lastEmit = now
		fn(scanned)
	}
}

func (a *accumulator[T]) finish(route, kind string, scanned int, completed bool, singleRandom bool, project func(T) map[string]any) (PageResult, QueryStats) {
	var selected []T
	hasMore := false
	var total *int

	switch {
	case a.q.isRandom:
		selected = a.reservoir.Items()
		hasMore = false
		if completed && !singleRandom {
			t := a.matched
			total = &t
		}
	case a.q.isUnsorted:
		if a.q.offset < len(a.unsorted) {
			end := min(a.q.offset+a.q.limit, len(a.unsorted))
			selected = a.unsorted[a.q.offset:end]
		}
		hasMore = len(a.unsorted) > a.q.offset+a.q.limit
		if completed {
			t := a.matched
			total = &t
		}
	default:
		all := a.heap.Items()
		if a.q.offset < len(all) {
			end := min(a.q.offset+a.q.limit, len(all))
			selected = all[a.q.offset:end]
		}
		hasMore = a.matched > a.q.offset+a.q.limit
		if completed {
			t := a.matched
			total = &t
		}
	}

	items := make([]map[string]any, 0, len(selected))
	for _, it := range selected {
		items = append(items, project(it))
	}

	res := PageResult{
		Items:        items,
		Returned:     len(items),
		Limit:        a.q.limit,
		Offset:       a.q.offset,
		HasMore:      hasMore,
		ScannedCount: scanned,
		Route:        route,
		Total:        total,
		Warnings:     a.warnings.warnings(kind, a.q.tracksPlayed),
	}
	stats := QueryStats{
		Route:        route,
		ItemsScanned: scanned,
		ItemsMatched: a.matched,
	}
	return res, stats
}

var (
	trackSortValues = []string{
		"played_asc", "played_desc", "play_count_asc", "play_count_desc",
		"rating_desc", "rating_asc", "starred_at_desc",
		"year_desc", "year_asc", "title_asc", "random",
	}
	albumSortValues = []string{
		"played_asc", "played_desc", "play_count_asc", "play_count_desc",
		"rating_desc", "rating_asc", "starred_at_desc",
		"year_desc", "year_asc", "name_asc", "random",
	}
	artistSortValues = []string{
		"name_asc", "album_count_desc", "rating_desc", "starred_at_desc", "random",
	}
	playedStateValues = []string{"any", "played", "unplayed"}
)

// ListTracks executes compound track discovery per Technical Plan §4.
func (e *QueryEngine) ListTracks(callerCtx context.Context, p CommonFilterParams, progress ProgressFunc) (PageResult, QueryStats, error) {
	q, err := e.validate(p, trackSortValues, TrackSlimFields, TrackFullFields)
	if err != nil {
		return PageResult{}, QueryStats{}, err
	}
	ctx, cancel := context.WithTimeout(callerCtx, q.scanTimeout)
	defer cancel()

	var stats QueryStats
	acc := newAccumulator(q, e.RNG, trackLess(q.raw.SortBy))
	process := func(items []subsonic.Child, useLocalQuery bool) int {
		return ingestPage(items, &stats, acc,
			func(w subsonic.Child) string { return w.ID },
			TrackFromWire,
			func(tr Track) { acc.warnings.observe(tr.PlayCount, tr.Played.Time) },
			func(tr Track) bool { return matchTrack(tr, q, useLocalQuery) },
		)
	}
	finish := func(route string, completed, singleRandom bool) (PageResult, QueryStats, error) {
		res, st := acc.finish(route, "track", stats.ItemsScanned, completed, singleRandom, func(t Track) map[string]any {
			return ProjectTrack(t, q.fields, nil)
		})
		st.UpstreamCalls = stats.UpstreamCalls
		st.PagesScanned = stats.PagesScanned
		return res, st, nil
	}

	// 1. album_id -> getAlbum
	if p.AlbumID != "" {
		if _, err := e.resolveFolder(p, true); err != nil {
			return PageResult{}, stats, err
		}
		stats.Route = "getAlbum"
		stats.UpstreamCalls++
		stats.PagesScanned++
		al, err := e.Client.GetAlbum(ctx, p.AlbumID)
		if err != nil {
			return PageResult{}, stats, err
		}
		if al != nil {
			process(al.Song, true)
		}
		return finish("getAlbum", true, false)
	}

	// 2. starred=true -> getStarred2
	if p.Starred != nil && *p.Starred {
		folder, _ := e.resolveFolder(p, false)
		stats.Route = "getStarred2"
		stats.UpstreamCalls++
		stats.PagesScanned++
		st, err := e.Client.GetStarred2(ctx, folder)
		if err != nil {
			return PageResult{}, stats, err
		}
		process(st.Song, true)
		return finish("getStarred2", true, false)
	}

	// 3. artist_id -> getArtist + sequential getAlbum fan-out
	if p.ArtistID != "" {
		if _, err := e.resolveFolder(p, true); err != nil {
			return PageResult{}, stats, err
		}
		stats.Route = "getArtist+getAlbum"
		stats.UpstreamCalls++
		stats.PagesScanned++
		ar, err := e.Client.GetArtist(ctx, p.ArtistID)
		if err != nil {
			return PageResult{}, stats, err
		}
		if ar != nil {
			if !q.isUnsorted && len(ar.Album)+1 > q.maxPages {
				return PageResult{}, stats, scanCapError("getArtist+getAlbum", stats.PagesScanned, stats.ItemsScanned, q.maxPages)
			}
			for _, albumStub := range ar.Album {
				if stats.PagesScanned >= q.maxPages {
					return PageResult{}, stats, scanCapError("getArtist+getAlbum", stats.PagesScanned, stats.ItemsScanned, q.maxPages)
				}
				if err := ctx.Err(); err != nil {
					return PageResult{}, stats, scanTimeoutError("getArtist+getAlbum", stats.PagesScanned, stats.ItemsScanned, err)
				}
				stats.UpstreamCalls++
				stats.PagesScanned++
				al, err := e.Client.GetAlbum(ctx, albumStub.ID)
				if err != nil {
					return PageResult{}, stats, err
				}
				if al != nil {
					process(al.Song, true)
				}
				acc.maybeProgress(progress, stats.ItemsScanned)
				if acc.earlyDone() {
					return finish("getArtist+getAlbum", false, false)
				}
			}
		}
		return finish("getArtist+getAlbum", true, false)
	}

	folder, _ := e.resolveFolder(p, false)

	// 4. random + offset=0 + native getRandomSongs filters only
	if q.isRandom && q.offset == 0 && onlyNativeRandomSongFilters(q) {
		genre := ""
		ok := true
		if len(q.raw.Genres) == 1 {
			genre, ok, err = e.resolveCanonicalGenre(ctx, &q, &stats)
			if err != nil {
				return PageResult{}, stats, err
			}
		}
		if ok {
			stats.Route = "getRandomSongs"
			stats.UpstreamCalls++
			stats.PagesScanned++
			songs, err := e.Client.GetRandomSongs(ctx, subsonic.RandomSongsParams{
				Size:          q.limit,
				FromYear:      p.MinYear,
				ToYear:        p.MaxYear,
				Genre:         genre,
				MusicFolderID: folder,
			})
			if err != nil {
				return PageResult{}, stats, err
			}
			process(songs, true)
			return finish("getRandomSongs", true, true)
		}
	}

	// 5. single-element genres (when query is empty) -> paginated getSongsByGenre
	if q.query == "" && len(q.raw.Genres) == 1 {
		canon, ok, err := e.resolveCanonicalGenre(ctx, &q, &stats)
		if err != nil {
			return PageResult{}, stats, err
		}
		if ok {
			return runPaginated(ctx, &q, &stats, progress, acc, "getSongsByGenre",
				func(offset int) ([]subsonic.Child, error) {
					return e.Client.GetSongsByGenre(ctx, subsonic.SongsByGenreParams{
						Genre:         canon,
						Count:         upstreamPageSize,
						Offset:        offset,
						MusicFolderID: folder,
					})
				},
				func(page []subsonic.Child) int { return process(page, true) },
				finish,
			)
		}
	}

	// 6. non-empty query or default empty-query -> paginated search3
	useLocalQuery := q.query == ""
	return runPaginated(ctx, &q, &stats, progress, acc, "search3",
		func(offset int) ([]subsonic.Child, error) {
			r, err := e.Client.Search3(ctx, subsonic.Search3Params{
				Query:         q.query,
				ArtistCount:   0,
				AlbumCount:    0,
				SongCount:     upstreamPageSize,
				SongOffset:    offset,
				MusicFolderID: folder,
			})
			if err != nil {
				return nil, err
			}
			return r.Song, nil
		},
		func(page []subsonic.Child) int { return process(page, useLocalQuery) },
		finish,
	)
}

func onlyNativeRandomSongFilters(q validatedQuery) bool {
	p := q.raw
	return p.ArtistID == "" && p.AlbumID == "" && q.query == "" &&
		p.Starred == nil && p.MinRating == nil && p.MinRatingOrStarred == nil &&
		p.MinPlayCount == nil && q.playedState == "any" &&
		p.PlayedBefore == "" && p.PlayedAfter == "" && !p.IncludeNullPlayed &&
		len(p.Genres) <= 1
}

// ListAlbums executes compound album discovery per Technical Plan §4.
func (e *QueryEngine) ListAlbums(callerCtx context.Context, p CommonFilterParams, progress ProgressFunc) (PageResult, QueryStats, error) {
	q, err := e.validate(p, albumSortValues, AlbumSlimFields, AlbumFullFields)
	if err != nil {
		return PageResult{}, QueryStats{}, err
	}
	ctx, cancel := context.WithTimeout(callerCtx, q.scanTimeout)
	defer cancel()

	var stats QueryStats
	acc := newAccumulator(q, e.RNG, albumLess(q.raw.SortBy))
	process := func(items []subsonic.AlbumID3, useLocalQuery bool) int {
		return ingestPage(items, &stats, acc,
			func(w subsonic.AlbumID3) string { return w.ID },
			AlbumFromWire,
			func(al Album) { acc.warnings.observe(al.PlayCount, al.Played.Time) },
			func(al Album) bool { return matchAlbum(al, q, useLocalQuery) },
		)
	}
	finish := func(route string, completed, singleRandom bool) (PageResult, QueryStats, error) {
		res, st := acc.finish(route, "album", stats.ItemsScanned, completed, singleRandom, func(a Album) map[string]any {
			return ProjectAlbum(a, q.fields)
		})
		st.UpstreamCalls = stats.UpstreamCalls
		st.PagesScanned = stats.PagesScanned
		return res, st, nil
	}

	// 1. artist_id -> single getArtist
	if p.ArtistID != "" {
		if _, err := e.resolveFolder(p, true); err != nil {
			return PageResult{}, stats, err
		}
		stats.Route = "getArtist"
		stats.UpstreamCalls++
		stats.PagesScanned++
		ar, err := e.Client.GetArtist(ctx, p.ArtistID)
		if err != nil {
			return PageResult{}, stats, err
		}
		if ar != nil {
			process(ar.Album, true)
		}
		return finish("getArtist", true, false)
	}

	folder, _ := e.resolveFolder(p, false)

	// 2. starred=true -> paginated getAlbumList2(type="starred")
	if p.Starred != nil && *p.Starred {
		return runPaginated(ctx, &q, &stats, progress, acc, "getAlbumList2:starred",
			func(offset int) ([]subsonic.AlbumID3, error) {
				return e.Client.GetAlbumList2(ctx, subsonic.AlbumList2Params{
					Type:          "starred",
					Size:          upstreamPageSize,
					Offset:        offset,
					MusicFolderID: folder,
				})
			},
			func(page []subsonic.AlbumID3) int { return process(page, true) },
			finish,
		)
	}

	// 3. random + offset=0 + no other filters (except optional music_folder_id)
	if q.isRandom && q.offset == 0 && onlyAlbumRandomFilters(q) {
		stats.Route = "getAlbumList2:random"
		stats.UpstreamCalls++
		stats.PagesScanned++
		albums, err := e.Client.GetAlbumList2(ctx, subsonic.AlbumList2Params{
			Type:          "random",
			Size:          q.limit,
			MusicFolderID: folder,
		})
		if err != nil {
			return PageResult{}, stats, err
		}
		process(albums, true)
		return finish("getAlbumList2:random", true, true)
	}

	// 4. non-empty query -> paginated search3
	if q.query != "" {
		return runPaginated(ctx, &q, &stats, progress, acc, "search3",
			func(offset int) ([]subsonic.AlbumID3, error) {
				r, err := e.Client.Search3(ctx, subsonic.Search3Params{
					Query:         q.query,
					ArtistCount:   0,
					SongCount:     0,
					AlbumCount:    upstreamPageSize,
					AlbumOffset:   offset,
					MusicFolderID: folder,
				})
				if err != nil {
					return nil, err
				}
				return r.Album, nil
			},
			func(page []subsonic.AlbumID3) int { return process(page, false) },
			finish,
		)
	}

	// 5. min_year/max_year -> paginated getAlbumList2(type="byYear") defaulting 0..9999
	if p.MinYear != nil || p.MaxYear != nil {
		fromY, toY := 0, 9999
		if p.MinYear != nil {
			fromY = *p.MinYear
		}
		if p.MaxYear != nil {
			toY = *p.MaxYear
		}
		return runPaginated(ctx, &q, &stats, progress, acc, "getAlbumList2:byYear",
			func(offset int) ([]subsonic.AlbumID3, error) {
				return e.Client.GetAlbumList2(ctx, subsonic.AlbumList2Params{
					Type:          "byYear",
					Size:          upstreamPageSize,
					Offset:        offset,
					FromYear:      &fromY,
					ToYear:        &toY,
					MusicFolderID: folder,
				})
			},
			func(page []subsonic.AlbumID3) int { return process(page, true) },
			finish,
		)
	}

	// 6. single-element genres -> paginated getAlbumList2(type="byGenre")
	if len(q.raw.Genres) == 1 {
		canon, ok, err := e.resolveCanonicalGenre(ctx, &q, &stats)
		if err != nil {
			return PageResult{}, stats, err
		}
		if ok {
			return runPaginated(ctx, &q, &stats, progress, acc, "getAlbumList2:byGenre",
				func(offset int) ([]subsonic.AlbumID3, error) {
					return e.Client.GetAlbumList2(ctx, subsonic.AlbumList2Params{
						Type:          "byGenre",
						Size:          upstreamPageSize,
						Offset:        offset,
						Genre:         canon,
						MusicFolderID: folder,
					})
				},
				func(page []subsonic.AlbumID3) int { return process(page, true) },
				finish,
			)
		}
	}

	// 7. default -> paginated getAlbumList2(type="alphabeticalByName")
	return runPaginated(ctx, &q, &stats, progress, acc, "getAlbumList2:alphabeticalByName",
		func(offset int) ([]subsonic.AlbumID3, error) {
			return e.Client.GetAlbumList2(ctx, subsonic.AlbumList2Params{
				Type:          "alphabeticalByName",
				Size:          upstreamPageSize,
				Offset:        offset,
				MusicFolderID: folder,
			})
		},
		func(page []subsonic.AlbumID3) int { return process(page, true) },
		finish,
	)
}

func onlyAlbumRandomFilters(q validatedQuery) bool {
	p := q.raw
	return p.ArtistID == "" && q.query == "" && p.Starred == nil &&
		p.MinRating == nil && p.MinRatingOrStarred == nil && p.MinPlayCount == nil &&
		q.playedState == "any" && p.PlayedBefore == "" && p.PlayedAfter == "" &&
		!p.IncludeNullPlayed && len(p.Genres) == 0 && p.MinYear == nil && p.MaxYear == nil
}

// ListArtists executes artist discovery per Technical Plan §4.
func (e *QueryEngine) ListArtists(callerCtx context.Context, p CommonFilterParams, progress ProgressFunc) (PageResult, QueryStats, error) {
	q, err := e.validate(p, artistSortValues, ArtistSlimFields, ArtistFullFields)
	if err != nil {
		return PageResult{}, QueryStats{}, err
	}
	ctx, cancel := context.WithTimeout(callerCtx, q.scanTimeout)
	defer cancel()

	var stats QueryStats
	folder, _ := e.resolveFolder(p, false)
	acc := newAccumulator(q, e.RNG, artistLess(q.raw.SortBy))
	process := func(items []subsonic.ArtistID3, useLocalQuery bool) int {
		return ingestPage(items, &stats, acc,
			func(w subsonic.ArtistID3) string { return w.ID },
			ArtistFromWire,
			nil,
			func(ar Artist) bool { return matchArtist(ar, q, useLocalQuery) },
		)
	}
	finish := func(route string, completed, singleRandom bool) (PageResult, QueryStats, error) {
		res, st := acc.finish(route, "artist", stats.ItemsScanned, completed, singleRandom, func(a Artist) map[string]any {
			return ProjectArtist(a, q.fields)
		})
		st.UpstreamCalls = stats.UpstreamCalls
		st.PagesScanned = stats.PagesScanned
		return res, st, nil
	}

	if p.Starred != nil && *p.Starred {
		stats.Route = "getStarred2"
		stats.UpstreamCalls++
		stats.PagesScanned++
		st, err := e.Client.GetStarred2(ctx, folder)
		if err != nil {
			return PageResult{}, stats, err
		}
		process(st.Artist, true)
		return finish("getStarred2", true, false)
	}

	useLocalQuery := q.query == ""
	return runPaginated(ctx, &q, &stats, progress, acc, "search3",
		func(offset int) ([]subsonic.ArtistID3, error) {
			r, err := e.Client.Search3(ctx, subsonic.Search3Params{
				Query:         q.query,
				ArtistCount:   upstreamPageSize,
				ArtistOffset:  offset,
				AlbumCount:    0,
				SongCount:     0,
				MusicFolderID: folder,
			})
			if err != nil {
				return nil, err
			}
			return r.Artist, nil
		},
		func(page []subsonic.ArtistID3) int { return process(page, useLocalQuery) },
		finish,
	)
}

func ingestPage[W, T any](
	items []W,
	stats *QueryStats,
	acc *accumulator[T],
	idOf func(W) string,
	convert func(W) T,
	observe func(T),
	match func(T) bool,
) int {
	newUnique := 0
	for _, w := range items {
		stats.ItemsScanned++
		id := idOf(w)
		if _, dup := acc.seen[id]; dup {
			continue
		}
		acc.seen[id] = struct{}{}
		newUnique++
		item := convert(w)
		if observe != nil {
			observe(item)
		}
		if match(item) {
			acc.addMatch(item)
			if acc.earlyDone() {
				return newUnique
			}
		}
	}
	return newUnique
}

func runPaginated[W, T any](
	ctx context.Context,
	q *validatedQuery,
	stats *QueryStats,
	progress ProgressFunc,
	acc *accumulator[T],
	route string,
	fetch func(offset int) ([]W, error),
	process func(page []W) int,
	finish func(route string, completed, singleRandom bool) (PageResult, QueryStats, error),
) (PageResult, QueryStats, error) {
	stats.Route = route
	completed, err := paginate(ctx, q, stats, progress, acc, fetch, process)
	if err != nil {
		return PageResult{}, *stats, err
	}
	return finish(route, completed, false)
}

func paginate[W any, T any](
	ctx context.Context,
	q *validatedQuery,
	stats *QueryStats,
	progress ProgressFunc,
	acc *accumulator[T],
	fetch func(offset int) ([]W, error),
	process func(page []W) int,
) (completed bool, err error) {
	offset := 0
	for {
		if stats.PagesScanned >= q.maxPages {
			return false, scanCapError(stats.Route, stats.PagesScanned, stats.ItemsScanned, q.maxPages)
		}
		if err := ctx.Err(); err != nil {
			return false, scanTimeoutError(stats.Route, stats.PagesScanned, stats.ItemsScanned, err)
		}
		stats.UpstreamCalls++
		stats.PagesScanned++
		page, err := fetch(offset)
		if err != nil {
			return false, err
		}
		if len(page) == 0 {
			return true, nil
		}
		newUnique := process(page)
		acc.maybeProgress(progress, stats.ItemsScanned)
		if acc.earlyDone() {
			return false, nil
		}
		if newUnique == 0 {
			return false, fmt.Errorf("zero-progress page on route %s at offset %d (%d pages, %d items scanned); aborting scan", stats.Route, offset, stats.PagesScanned, stats.ItemsScanned)
		}
		offset += len(page)
	}
}

func scanCapError(route string, pages, items, maxPages int) error {
	return fmt.Errorf("scan exceeded --max-pages=%d on route %s (%d pages, %d items scanned); narrow the query with starred, genres, artist_id, album_id, or min_year/max_year", maxPages, route, pages, items)
}

func scanTimeoutError(route string, pages, items int, cause error) error {
	return fmt.Errorf("scan exceeded timeout on route %s (%d pages, %d items scanned): %w; narrow the query with starred, genres, artist_id, album_id, or min_year/max_year", route, pages, items, cause)
}

func matchTrack(t Track, q validatedQuery, useLocalQuery bool) bool {
	if q.raw.AlbumID != "" && t.AlbumID != q.raw.AlbumID {
		return false
	}
	if !matchMedia(t.ArtistID, t.Rating, t.Starred, t.PlayCount, t.Played.Time, t.Genres, t.Year, q) {
		return false
	}
	return !useLocalQuery || matchTokens(q.queryTokens, t.Title, t.Artist, t.Album, t.DisplayArtist)
}

func matchAlbum(a Album, q validatedQuery, useLocalQuery bool) bool {
	if !matchMedia(a.ArtistID, a.Rating, a.Starred, a.PlayCount, a.Played.Time, a.Genres, a.Year, q) {
		return false
	}
	return !useLocalQuery || matchTokens(q.queryTokens, a.Name, a.Artist, a.DisplayArtist)
}

func matchMedia(artistID string, rating *int, starred bool, playCount int, played *time.Time, genres []string, year *int, q validatedQuery) bool {
	return (q.raw.ArtistID == "" || artistID == q.raw.ArtistID) &&
		matchPreference(rating, starred, q) &&
		matchPlayAndDates(playCount, played, q) &&
		matchGenres(genres, q.genresLower) &&
		matchYear(year, q.raw.MinYear, q.raw.MaxYear)
}

func matchArtist(a Artist, q validatedQuery, useLocalQuery bool) bool {
	if !matchPreference(a.Rating, a.Starred, q) {
		return false
	}
	if useLocalQuery && !matchTokens(q.queryTokens, a.Name, a.SortName) {
		return false
	}
	return true
}

func matchPreference(rating *int, starred bool, q validatedQuery) bool {
	if q.raw.Starred != nil && starred != *q.raw.Starred {
		return false
	}
	if q.raw.MinRating != nil {
		if rating == nil || *rating < *q.raw.MinRating {
			return false
		}
	}
	if q.raw.MinRatingOrStarred != nil {
		okRating := rating != nil && *rating >= *q.raw.MinRatingOrStarred
		if !okRating && !starred {
			return false
		}
	}
	return true
}

func matchPlayAndDates(playCount int, played *time.Time, q validatedQuery) bool {
	if q.raw.MinPlayCount != nil && playCount < *q.raw.MinPlayCount {
		return false
	}
	switch q.playedState {
	case "played":
		if playCount == 0 && played == nil {
			return false
		}
	case "unplayed":
		if playCount != 0 || played != nil {
			return false
		}
	}
	if q.playedAfter != nil {
		if played == nil || played.Before(*q.playedAfter) {
			return false
		}
	}
	if q.playedBefore != nil {
		if played == nil {
			if !q.raw.IncludeNullPlayed {
				return false
			}
		} else if !played.Before(*q.playedBefore) {
			return false
		}
	}
	return true
}

func matchGenres(itemGenres, filterLower []string) bool {
	if len(filterLower) == 0 {
		return true
	}
	for _, g := range itemGenres {
		gl := strings.ToLower(g)
		if slices.Contains(filterLower, gl) {
			return true
		}
	}
	return false
}

func matchYear(year, minYear, maxYear *int) bool {
	if minYear == nil && maxYear == nil {
		return true
	}
	if year == nil || *year == 0 {
		return false
	}
	if minYear != nil && *year < *minYear {
		return false
	}
	if maxYear != nil && *year > *maxYear {
		return false
	}
	return true
}

func matchTokens(tokens []string, fields ...string) bool {
	if len(tokens) == 0 {
		return true
	}
	lowered := make([]string, len(fields))
	for i, f := range fields {
		lowered[i] = strings.ToLower(f)
	}
	for _, tok := range tokens {
		found := false
		for _, f := range lowered {
			if strings.Contains(f, tok) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

type mediaSortKey struct {
	id, name  string
	played    *time.Time
	starredAt *time.Time
	playCount int
	rating    *int
	year      *int
}

func cmpMediaSort(sortBy string, a, b mediaSortKey) bool {
	c := 0
	switch sortBy {
	case "played_asc":
		c = cmpOpt(a.played, b.played, false, time.Time.Compare)
	case "played_desc":
		c = cmpOpt(a.played, b.played, true, time.Time.Compare)
	case "play_count_asc":
		c = cmp.Compare(a.playCount, b.playCount)
	case "play_count_desc":
		c = cmp.Compare(b.playCount, a.playCount)
	case "rating_asc":
		c = cmpOpt(a.rating, b.rating, false, cmp.Compare)
	case "rating_desc":
		c = cmpOpt(a.rating, b.rating, true, cmp.Compare)
	case "starred_at_desc":
		c = cmpOpt(a.starredAt, b.starredAt, true, time.Time.Compare)
	case "year_asc":
		c = cmpOpt(a.year, b.year, false, cmp.Compare)
	case "year_desc":
		c = cmpOpt(a.year, b.year, true, cmp.Compare)
	case "title_asc", "name_asc":
		c = strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	}
	if c != 0 {
		return c < 0
	}
	return a.id < b.id
}

func trackLess(sortBy string) func(a, b Track) bool {
	return func(a, b Track) bool {
		return cmpMediaSort(sortBy,
			mediaSortKey{id: a.ID, name: a.Title, played: a.Played.Time, starredAt: a.StarredAt.Time, playCount: a.PlayCount, rating: a.Rating, year: a.Year},
			mediaSortKey{id: b.ID, name: b.Title, played: b.Played.Time, starredAt: b.StarredAt.Time, playCount: b.PlayCount, rating: b.Rating, year: b.Year},
		)
	}
}

func albumLess(sortBy string) func(a, b Album) bool {
	return func(a, b Album) bool {
		return cmpMediaSort(sortBy,
			mediaSortKey{id: a.ID, name: a.Name, played: a.Played.Time, starredAt: a.StarredAt.Time, playCount: a.PlayCount, rating: a.Rating, year: a.Year},
			mediaSortKey{id: b.ID, name: b.Name, played: b.Played.Time, starredAt: b.StarredAt.Time, playCount: b.PlayCount, rating: b.Rating, year: b.Year},
		)
	}
}

func artistLess(sortBy string) func(a, b Artist) bool {
	return func(a, b Artist) bool {
		c := 0
		switch sortBy {
		case "name_asc":
			c = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		case "album_count_desc":
			c = cmp.Compare(b.AlbumCount, a.AlbumCount)
		case "rating_desc":
			c = cmpOpt(a.Rating, b.Rating, true, cmp.Compare)
		case "starred_at_desc":
			c = cmpOpt(a.StarredAt.Time, b.StarredAt.Time, true, time.Time.Compare)
		}
		if c != 0 {
			return c < 0
		}
		return a.ID < b.ID
	}
}

func cmpOpt[T any](a, b *T, desc bool, cmpFn func(T, T) int) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	case desc:
		return cmpFn(*b, *a)
	default:
		return cmpFn(*a, *b)
	}
}
