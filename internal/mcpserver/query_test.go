package mcpserver

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

type fakeQueryClient struct {
	mu           sync.Mutex
	calls        []string
	genres       []subsonic.Genre
	albumByID    map[string]*subsonic.AlbumID3
	artistByID   map[string]*subsonic.ArtistID3
	starred      *subsonic.Starred2
	randomSongs  []subsonic.Child
	songsByGenre func(subsonic.SongsByGenreParams) ([]subsonic.Child, error)
	albumList2   func(subsonic.AlbumList2Params) ([]subsonic.AlbumID3, error)
	search3      func(subsonic.Search3Params) (*subsonic.SearchResult3, error)
	lastSearch3  subsonic.Search3Params
	lastRandom   subsonic.RandomSongsParams
	lastAlbumL2  subsonic.AlbumList2Params
	lastStarred  string
	lastGenre    subsonic.SongsByGenreParams
}

func (f *fakeQueryClient) record(name string) {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
}

func (f *fakeQueryClient) GetGenres(context.Context) ([]subsonic.Genre, error) {
	f.record("getGenres")
	return f.genres, nil
}

func (f *fakeQueryClient) GetAlbum(_ context.Context, id string) (*subsonic.AlbumID3, error) {
	f.record("getAlbum:" + id)
	return f.albumByID[id], nil
}

func (f *fakeQueryClient) GetArtist(_ context.Context, id string) (*subsonic.ArtistID3, error) {
	f.record("getArtist:" + id)
	return f.artistByID[id], nil
}

func (f *fakeQueryClient) GetStarred2(_ context.Context, folder string) (*subsonic.Starred2, error) {
	f.record("getStarred2")
	f.lastStarred = folder
	if f.starred == nil {
		return &subsonic.Starred2{}, nil
	}
	return f.starred, nil
}

func (f *fakeQueryClient) GetRandomSongs(_ context.Context, p subsonic.RandomSongsParams) ([]subsonic.Child, error) {
	f.record("getRandomSongs")
	f.lastRandom = p
	return f.randomSongs, nil
}

func (f *fakeQueryClient) GetSongsByGenre(_ context.Context, p subsonic.SongsByGenreParams) ([]subsonic.Child, error) {
	f.record("getSongsByGenre")
	f.lastGenre = p
	if f.songsByGenre == nil {
		return nil, nil
	}
	return f.songsByGenre(p)
}

func (f *fakeQueryClient) GetAlbumList2(_ context.Context, p subsonic.AlbumList2Params) ([]subsonic.AlbumID3, error) {
	f.record("getAlbumList2:" + p.Type)
	f.lastAlbumL2 = p
	if f.albumList2 == nil {
		return nil, nil
	}
	return f.albumList2(p)
}

func (f *fakeQueryClient) Search3(_ context.Context, p subsonic.Search3Params) (*subsonic.SearchResult3, error) {
	f.record("search3")
	f.lastSearch3 = p
	if f.search3 == nil {
		return &subsonic.SearchResult3{}, nil
	}
	return f.search3(p)
}

func intPtr(v int) *int       { return &v }
func boolPtr(v bool) *bool    { return &v }
func strPtr(v string) *string { return &v }
func optTime(s string) subsonic.OptionalTime {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	u := t.UTC()
	return subsonic.OptionalTime{Time: &u}
}

func TestTopKHeapAndReservoir(t *testing.T) {
	t.Run("TopKHeap keeps top k sorted and breaks ties by id ascending even on desc", func(t *testing.T) {
		type item struct {
			id    string
			score int
		}
		h := NewTopKHeap(3, func(a, b item) bool {
			if a.score != b.score {
				return a.score > b.score
			}
			return a.id < b.id
		})
		for _, it := range []item{
			{id: "z", score: 1},
			{id: "c", score: 5},
			{id: "a", score: 5},
			{id: "b", score: 5},
			{id: "m", score: 3},
		} {
			h.Push(it)
		}
		got := h.Items()
		wantIDs := []string{"a", "b", "c"}
		gotIDs := []string{got[0].id, got[1].id, got[2].id}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("TopKHeap IDs = %v, want %v", gotIDs, wantIDs)
		}
	})

	t.Run("Reservoir sampling is deterministic with injected RNG", func(t *testing.T) {
		run := func() []int {
			r := NewReservoir[int](3, rand.New(rand.NewPCG(1, 2)))
			for i := range 20 {
				r.Push(i)
			}
			return r.Items()
		}
		a, b := run(), run()
		if len(a) != 3 || !slices.Equal(a, b) {
			t.Fatalf("Reservoir mismatch: a=%v b=%v", a, b)
		}
	})
}

func TestRoutePrecedence(t *testing.T) {
	t.Run("list_tracks album_id takes precedence over artist_id and ignores env folder default", func(t *testing.T) {
		fake := &fakeQueryClient{
			albumByID: map[string]*subsonic.AlbumID3{
				"al1": {ID: "al1", Song: []subsonic.Child{
					{ID: "t1", AlbumID: "al1", ArtistID: "ar1"},
					{ID: "t2", AlbumID: "al1", ArtistID: "ar2"},
				}},
			},
		}
		eng := &QueryEngine{Client: fake, DefaultMusicFolderID: "folder-1", MaxPages: 10, ScanTimeout: 5 * time.Second}
		res, _, err := eng.ListTracks(context.Background(), CommonFilterParams{AlbumID: "al1", ArtistID: "ar1"}, nil)
		if err != nil {
			t.Fatalf("ListTracks error: %v", err)
		}
		if res.Route != "getAlbum" || res.Returned != 1 || res.Total == nil || *res.Total != 1 {
			t.Fatalf("unexpected res: %+v", res)
		}
	})

	t.Run("ID-scoped route rejects explicit non-empty music_folder_id", func(t *testing.T) {
		fake := &fakeQueryClient{
			albumByID:  map[string]*subsonic.AlbumID3{"al1": {ID: "al1"}},
			artistByID: map[string]*subsonic.ArtistID3{"ar1": {ID: "ar1"}},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 10, ScanTimeout: 5 * time.Second}
		if _, _, err := eng.ListTracks(context.Background(), CommonFilterParams{AlbumID: "al1", MusicFolderID: strPtr("2")}, nil); err == nil {
			t.Fatalf("expected error for album_id + explicit music_folder_id")
		}
		if _, _, err := eng.ListTracks(context.Background(), CommonFilterParams{ArtistID: "ar1", MusicFolderID: strPtr("2")}, nil); err == nil {
			t.Fatalf("expected error for artist_id + explicit music_folder_id")
		}
		if _, _, err := eng.ListAlbums(context.Background(), CommonFilterParams{ArtistID: "ar1", MusicFolderID: strPtr("2")}, nil); err == nil {
			t.Fatalf("expected error for list_albums artist_id + explicit music_folder_id")
		}
	})

	t.Run("list_tracks starred=false does not call getStarred2 and zeroes unused search3 counts", func(t *testing.T) {
		fake := &fakeQueryClient{
			search3: func(p subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				if p.SongOffset > 0 {
					return &subsonic.SearchResult3{}, nil
				}
				return &subsonic.SearchResult3{Song: []subsonic.Child{{ID: "t1"}}}, nil
			},
		}
		eng := &QueryEngine{Client: fake, DefaultMusicFolderID: "f1", MaxPages: 10, ScanTimeout: 5 * time.Second}
		res, _, err := eng.ListTracks(context.Background(), CommonFilterParams{Starred: boolPtr(false), MusicFolderID: strPtr("")}, nil)
		if err != nil {
			t.Fatalf("ListTracks error: %v", err)
		}
		if res.Route != "search3" || slices.Contains(fake.calls, "getStarred2") {
			t.Fatalf("route=%s calls=%v", res.Route, fake.calls)
		}
		if fake.lastSearch3.ArtistCount != 0 || fake.lastSearch3.AlbumCount != 0 || fake.lastSearch3.SongCount != 500 || fake.lastSearch3.MusicFolderID != "" {
			t.Fatalf("search3 params = %+v", fake.lastSearch3)
		}
	})

	t.Run("canonicalGenre works at max-pages=1 on getRandomSongs and falls through on 0 or multiple matches", func(t *testing.T) {
		fake := &fakeQueryClient{
			genres:      []subsonic.Genre{{Value: "Indie Rock"}},
			randomSongs: []subsonic.Child{{ID: "t1", Genre: "Indie Rock", Year: 2020}},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 1, ScanTimeout: 5 * time.Second}
		res, _, err := eng.ListTracks(context.Background(), CommonFilterParams{
			SortBy:  "random",
			Genres:  []string{"  indie rock  "},
			MinYear: intPtr(2015),
			Limit:   intPtr(5),
		}, nil)
		if err != nil {
			t.Fatalf("ListTracks error: %v", err)
		}
		if res.Route != "getRandomSongs" || res.Total != nil || res.HasMore {
			t.Fatalf("unexpected res: %+v", res)
		}
		if fake.lastRandom.Genre != "Indie Rock" || fake.lastRandom.FromYear == nil || *fake.lastRandom.FromYear != 2015 || fake.lastRandom.ToYear != nil || fake.lastRandom.Size != 5 {
			t.Fatalf("lastRandom = %+v", fake.lastRandom)
		}

		// Multiple case-insensitive matches -> skip genre fast path, fall through to search3.
		fake2 := &fakeQueryClient{
			genres: []subsonic.Genre{{Value: "Rock"}, {Value: "rock"}},
			search3: func(p subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				if p.SongOffset > 0 {
					return &subsonic.SearchResult3{}, nil
				}
				return &subsonic.SearchResult3{Song: []subsonic.Child{{ID: "t2", Genre: "Rock"}}}, nil
			},
		}
		eng2 := &QueryEngine{Client: fake2, MaxPages: 5, ScanTimeout: 5 * time.Second}
		res2, _, err := eng2.ListTracks(context.Background(), CommonFilterParams{Genres: []string{"rock"}}, nil)
		if err != nil {
			t.Fatalf("ListTracks error: %v", err)
		}
		if res2.Route != "search3" || res2.Returned != 1 {
			t.Fatalf("expected fallthrough to search3, got %+v", res2)
		}
	})

	t.Run("artist_id fan-out upfront cap only when sort_by set and unsorted exits early", func(t *testing.T) {
		fake := &fakeQueryClient{
			artistByID: map[string]*subsonic.ArtistID3{
				"ar1": {ID: "ar1", Album: []subsonic.AlbumID3{{ID: "al1"}, {ID: "al2"}, {ID: "al3"}}},
			},
			albumByID: map[string]*subsonic.AlbumID3{
				"al1": {ID: "al1", Song: []subsonic.Child{{ID: "t1", ArtistID: "ar1"}, {ID: "t2", ArtistID: "ar1"}}},
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 2, ScanTimeout: 5 * time.Second}
		if _, _, err := eng.ListTracks(context.Background(), CommonFilterParams{ArtistID: "ar1", SortBy: "title_asc"}, nil); err == nil {
			t.Fatalf("expected upfront max-pages failure when sort_by set")
		}
		res, _, err := eng.ListTracks(context.Background(), CommonFilterParams{ArtistID: "ar1", Limit: intPtr(1)}, nil)
		if err != nil {
			t.Fatalf("unsorted artist_id early exit failed: %v", err)
		}
		if res.Route != "getArtist+getAlbum" || res.Returned != 1 || !res.HasMore || res.Total != nil {
			t.Fatalf("unexpected res: %+v", res)
		}
	})

	t.Run("list_albums routes: byYear defaults 0..9999, random single-call omits total, search3 zeroes unused", func(t *testing.T) {
		fake := &fakeQueryClient{
			albumList2: func(p subsonic.AlbumList2Params) ([]subsonic.AlbumID3, error) {
				if p.Type == "random" {
					return []subsonic.AlbumID3{{ID: "a1"}}, nil
				}
				if p.Offset > 0 {
					return nil, nil
				}
				return []subsonic.AlbumID3{{ID: "a1", Year: 2020}}, nil
			},
			search3: func(p subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				if p.AlbumOffset > 0 {
					return &subsonic.SearchResult3{}, nil
				}
				return &subsonic.SearchResult3{Album: []subsonic.AlbumID3{{ID: "a2", Name: "Rock"}}}, nil
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 5, ScanTimeout: 5 * time.Second}

		resYear, _, err := eng.ListAlbums(context.Background(), CommonFilterParams{MinYear: intPtr(2010)}, nil)
		if err != nil || resYear.Route != "getAlbumList2:byYear" {
			t.Fatalf("byYear res=%+v err=%v", resYear, err)
		}
		if fake.lastAlbumL2.FromYear == nil || *fake.lastAlbumL2.FromYear != 2010 || fake.lastAlbumL2.ToYear == nil || *fake.lastAlbumL2.ToYear != 9999 {
			t.Fatalf("byYear bounds = %+v", fake.lastAlbumL2)
		}

		resRand, _, err := eng.ListAlbums(context.Background(), CommonFilterParams{SortBy: "random", Limit: intPtr(2)}, nil)
		if err != nil || resRand.Route != "getAlbumList2:random" || resRand.Total != nil || resRand.HasMore {
			t.Fatalf("random res=%+v err=%v", resRand, err)
		}

		resQ, _, err := eng.ListAlbums(context.Background(), CommonFilterParams{Query: "Rock"}, nil)
		if err != nil || resQ.Route != "search3" || fake.lastSearch3.ArtistCount != 0 || fake.lastSearch3.SongCount != 0 || fake.lastSearch3.AlbumCount != 500 {
			t.Fatalf("search3 res=%+v params=%+v err=%v", resQ, fake.lastSearch3, err)
		}
	})

	t.Run("list_artists starred uses getStarred2 and whitespace query uses empty search3", func(t *testing.T) {
		fake := &fakeQueryClient{
			starred: &subsonic.Starred2{Artist: []subsonic.ArtistID3{{ID: "ar1", Name: "A", Starred: optTime("2025-01-01T00:00:00Z")}}},
			search3: func(p subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				if p.ArtistOffset > 0 {
					return &subsonic.SearchResult3{}, nil
				}
				return &subsonic.SearchResult3{Artist: []subsonic.ArtistID3{{ID: "ar2", Name: "B"}}}, nil
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 5, ScanTimeout: 5 * time.Second}
		resS, _, err := eng.ListArtists(context.Background(), CommonFilterParams{Starred: boolPtr(true)}, nil)
		if err != nil || resS.Route != "getStarred2" || resS.Returned != 1 {
			t.Fatalf("starred res=%+v err=%v", resS, err)
		}
		resW, _, err := eng.ListArtists(context.Background(), CommonFilterParams{Query: "   \t  "}, nil)
		if err != nil || resW.Route != "search3" || fake.lastSearch3.Query != "" || fake.lastSearch3.AlbumCount != 0 || fake.lastSearch3.SongCount != 0 {
			t.Fatalf("whitespace res=%+v params=%+v err=%v", resW, fake.lastSearch3, err)
		}
	})
}

func TestFiltersValidationAndWarnings(t *testing.T) {
	t.Run("filters include_null_played, played_state, year exclusion, tokenized local query, and NULLS LAST", func(t *testing.T) {
		fake := &fakeQueryClient{
			starred: &subsonic.Starred2{
				Song: []subsonic.Child{
					{ID: "t1", Title: "Blue Night", Artist: "Miles", Year: 1959, PlayCount: 2, Played: optTime("2025-01-10T00:00:00Z"), UserRating: 5, Starred: optTime("2025-01-01T00:00:00Z")},
					{ID: "t2", Title: "Blue Day", Artist: "Miles", Year: 0, PlayCount: 3, Starred: optTime("2025-01-01T00:00:00Z")}, // played=nil, year=0
					{ID: "t3", Title: "Old Track", Artist: "Other", Year: 2020, PlayCount: 0, Starred: optTime("2025-01-01T00:00:00Z")},
				},
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 5, ScanTimeout: 5 * time.Second}

		// played_before + include_null_played=true + played_state="played" -> matches t1 and t2, emits partial warning.
		res, _, err := eng.ListTracks(context.Background(), CommonFilterParams{
			Starred:           boolPtr(true),
			PlayedState:       "played",
			PlayedBefore:      "2025-01-10",
			IncludeNullPlayed: true,
			Query:             "miles blue",
			SortBy:            "played_desc",
		}, nil)
		if err != nil {
			t.Fatalf("ListTracks error: %v", err)
		}
		if res.Returned != 2 || res.Items[0]["id"] != "t1" || res.Items[1]["id"] != "t2" {
			t.Fatalf("items = %+v, want [t1, t2] with NULLS LAST", res.Items)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "1") {
			t.Fatalf("warnings = %v, want 1 missing-played warning", res.Warnings)
		}

		// include_null_played=false with no played_before is a valid no-op.
		if _, _, err := eng.ListTracks(context.Background(), CommonFilterParams{Starred: boolPtr(true), IncludeNullPlayed: false}, nil); err != nil {
			t.Fatalf("include_null_played=false no-op failed: %v", err)
		}

		// min_year/max_year excludes year == 0.
		resY, _, err := eng.ListTracks(context.Background(), CommonFilterParams{Starred: boolPtr(true), MaxYear: intPtr(2025)}, nil)
		if err != nil || resY.Returned != 2 {
			t.Fatalf("year filter res=%+v err=%v, want 2 items excluding year=0", resY, err)
		}
	})

	t.Run("all-missing played emits album vs track warnings", func(t *testing.T) {
		fake := &fakeQueryClient{
			albumList2: func(p subsonic.AlbumList2Params) ([]subsonic.AlbumID3, error) {
				if p.Offset > 0 {
					return nil, nil
				}
				return []subsonic.AlbumID3{{ID: "a1", PlayCount: 5}}, nil
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 5, ScanTimeout: 5 * time.Second}
		res, _, err := eng.ListAlbums(context.Background(), CommonFilterParams{SortBy: "played_asc"}, nil)
		if err != nil {
			t.Fatalf("ListAlbums error: %v", err)
		}
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "list_tracks") {
			t.Fatalf("warnings = %v, want album list_tracks guidance", res.Warnings)
		}
	})

	invalidCases := []struct {
		name string
		p    CommonFilterParams
	}{
		{name: "min_rating 0", p: CommonFilterParams{MinRating: intPtr(0)}},
		{name: "min_rating 6", p: CommonFilterParams{MinRating: intPtr(6)}},
		{name: "min_rating_or_starred 0", p: CommonFilterParams{MinRatingOrStarred: intPtr(0)}},
		{name: "min_play_count negative", p: CommonFilterParams{MinPlayCount: intPtr(-1)}},
		{name: "blank genre element", p: CommonFilterParams{Genres: []string{"  "}}},
		{name: "played_after > played_before", p: CommonFilterParams{PlayedAfter: "2026-02-01", PlayedBefore: "2026-01-01"}},
		{name: "include_null_played true without played_before", p: CommonFilterParams{IncludeNullPlayed: true}},
		{name: "include_null_played true with played_after", p: CommonFilterParams{IncludeNullPlayed: true, PlayedBefore: "2026-02-01", PlayedAfter: "2026-01-01"}},
		{name: "negative min_year", p: CommonFilterParams{MinYear: intPtr(-1)}},
		{name: "min_year > max_year", p: CommonFilterParams{MinYear: intPtr(2020), MaxYear: intPtr(2010)}},
		{name: "limit 0", p: CommonFilterParams{Limit: intPtr(0)}},
		{name: "offset negative", p: CommonFilterParams{Offset: -1}},
		{name: "offset + limit > 500", p: CommonFilterParams{Offset: 450, Limit: intPtr(51)}},
		{name: "random with offset > 0", p: CommonFilterParams{SortBy: "random", Offset: 1}},
		{name: "unknown sort_by", p: CommonFilterParams{SortBy: "bogus"}},
	}
	for _, tc := range invalidCases {
		t.Run("invalid "+tc.name, func(t *testing.T) {
			eng := &QueryEngine{Client: &fakeQueryClient{}, MaxPages: 5, ScanTimeout: 5 * time.Second}
			if _, _, err := eng.ListTracks(context.Background(), tc.p, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	t.Run("unknown sort_by lists valid values", func(t *testing.T) {
		eng := &QueryEngine{Client: &fakeQueryClient{}, MaxPages: 5, ScanTimeout: 5 * time.Second}
		for _, tc := range []struct {
			name string
			fn   func(CommonFilterParams) error
			want string
		}{
			{
				name: "tracks",
				fn: func(p CommonFilterParams) error {
					_, _, err := eng.ListTracks(context.Background(), p, nil)
					return err
				},
				want: `unknown sort_by "bogus" (valid values: ` + strings.Join(trackSortValues, ", ") + `)`,
			},
			{
				name: "albums",
				fn: func(p CommonFilterParams) error {
					_, _, err := eng.ListAlbums(context.Background(), p, nil)
					return err
				},
				want: `unknown sort_by "bogus" (valid values: ` + strings.Join(albumSortValues, ", ") + `)`,
			},
			{
				name: "artists",
				fn: func(p CommonFilterParams) error {
					_, _, err := eng.ListArtists(context.Background(), p, nil)
					return err
				},
				want: `unknown sort_by "bogus" (valid values: ` + strings.Join(artistSortValues, ", ") + `)`,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				err := tc.fn(CommonFilterParams{SortBy: "bogus"})
				if err == nil {
					t.Fatalf("expected error for unknown sort_by")
				}
				if err.Error() != tc.want {
					t.Fatalf("error = %q, want %q", err.Error(), tc.want)
				}
			})
		}
	})
}

func TestPaginationCapsProgressAndRandom(t *testing.T) {
	t.Run("clamped pages, dedup, raw scanned_count, multi-page random has_more=false and total", func(t *testing.T) {
		page := 0
		var progressVals []int
		fake := &fakeQueryClient{
			search3: func(p subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				page++
				switch page {
				case 1:
					return &subsonic.SearchResult3{Song: []subsonic.Child{{ID: "t1"}, {ID: "t2"}}}, nil
				case 2:
					if p.SongOffset != 2 {
						t.Errorf("expected offset=2 for clamped page, got %d", p.SongOffset)
					}
					return &subsonic.SearchResult3{Song: []subsonic.Child{{ID: "t2"}, {ID: "t3"}}}, nil // t2 duplicate
				default:
					return &subsonic.SearchResult3{}, nil
				}
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 5, ScanTimeout: 5 * time.Second, RNG: rand.New(rand.NewPCG(9, 9))}
		res, _, err := eng.ListTracks(context.Background(), CommonFilterParams{
			Query:  "a",
			SortBy: "random",
			Limit:  intPtr(2),
		}, func(n int) {
			progressVals = append(progressVals, n)
		})
		if err != nil {
			t.Fatalf("ListTracks error: %v", err)
		}
		if res.ScannedCount != 4 || res.Returned != 2 || res.HasMore || res.Total == nil || *res.Total != 3 {
			t.Fatalf("unexpected res: %+v", res)
		}
		if len(progressVals) == 0 {
			t.Fatalf("expected at least one progress notification")
		}
	})

	t.Run("zero-progress page returns error immediately", func(t *testing.T) {
		fake := &fakeQueryClient{
			search3: func(subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				return &subsonic.SearchResult3{Song: []subsonic.Child{{ID: "dup"}}}, nil
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 10, ScanTimeout: 5 * time.Second}
		if _, _, err := eng.ListTracks(context.Background(), CommonFilterParams{SortBy: "title_asc"}, nil); err == nil {
			t.Fatalf("expected zero-progress error")
		}
	})

	t.Run("max-pages cap returns error reporting pages and items scanned", func(t *testing.T) {
		n := 0
		fake := &fakeQueryClient{
			search3: func(subsonic.Search3Params) (*subsonic.SearchResult3, error) {
				n++
				return &subsonic.SearchResult3{Song: []subsonic.Child{{ID: "t" + string(rune('a'+n))}}}, nil
			},
		}
		eng := &QueryEngine{Client: fake, MaxPages: 2, ScanTimeout: 5 * time.Second}
		_, _, err := eng.ListTracks(context.Background(), CommonFilterParams{SortBy: "title_asc"}, nil)
		if err == nil || !strings.Contains(err.Error(), "max-pages") {
			t.Fatalf("err = %v, want max-pages cap error", err)
		}
	})
}
