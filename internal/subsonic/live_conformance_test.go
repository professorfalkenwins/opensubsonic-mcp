//go:build live

package subsonic_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/tomgray/opensubsonic-mcp/internal/config"
	"github.com/tomgray/opensubsonic-mcp/internal/subsonic"
)

func loadLiveClient(t *testing.T) *subsonic.Client {
	t.Helper()
	if os.Getenv("OPENSUBSONIC_LIVE_TEST") != "1" {
		t.Skip("set OPENSUBSONIC_LIVE_TEST=1 to run live conformance tests")
	}
	cfg, _, err := config.Load(os.LookupEnv)
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	client, err := subsonic.NewClient(subsonic.Options{
		BaseURL:  cfg.BaseURL,
		Username: cfg.Username,
		Password: cfg.Password,
		APIKey:   cfg.APIKey,
	})
	if err != nil {
		t.Fatalf("subsonic.NewClient: %v", err)
	}
	return client
}

func TestLiveReadEndpoints(t *testing.T) {
	client := loadLiveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := client.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	if _, err := client.GetOpenSubsonicExtensions(ctx); err != nil {
		t.Fatalf("GetOpenSubsonicExtensions: %v", err)
	}
	res, err := client.Search3(ctx, subsonic.Search3Params{Query: "", SongCount: 10, ArtistCount: 1})
	if err != nil {
		t.Fatalf("Search3(query=\"\"): %v", err)
	}
	if _, err := client.GetAlbumList2(ctx, subsonic.AlbumList2Params{Type: "alphabeticalByName", Size: 10}); err != nil {
		t.Fatalf("GetAlbumList2(alphabeticalByName, 10): %v", err)
	}
	caps, err := client.Capabilities(ctx)
	if err != nil {
		t.Fatalf("Capabilities: %v", err)
	}
	if len(res.Song) > 0 {
		if _, err := client.GetSimilarSongs(ctx, subsonic.SimilarSongsParams{ID: res.Song[0].ID, Count: 5}); err != nil {
			t.Fatalf("GetSimilarSongs: %v", err)
		}
		if caps.SonicSimilarity {
			if _, err := client.GetSonicSimilarTracks(ctx, subsonic.SonicSimilarTracksParams{ID: res.Song[0].ID, Count: 5}); err != nil {
				t.Fatalf("GetSonicSimilarTracks: %v", err)
			}
			if len(res.Song) >= 2 {
				if _, err := client.FindSonicPath(ctx, subsonic.SonicPathParams{StartSongID: res.Song[0].ID, EndSongID: res.Song[1].ID, Count: 10}); err != nil {
					t.Fatalf("FindSonicPath: %v", err)
				}
			}
		}
	}
	if len(res.Artist) > 0 {
		ar := res.Artist[0]
		if _, err := client.GetSimilarSongs2(ctx, subsonic.SimilarSongsParams{ID: ar.ID, Count: 5}); err != nil {
			t.Fatalf("GetSimilarSongs2: %v", err)
		}
		if _, err := client.GetArtistInfo2(ctx, subsonic.ArtistInfo2Params{ID: ar.ID}); err != nil {
			t.Fatalf("GetArtistInfo2: %v", err)
		}
		topParams := subsonic.TopSongsParams{Artist: ar.Name, Count: 5}
		if caps.TopSongsByArtistID {
			topParams = subsonic.TopSongsParams{ID: ar.ID, Count: 5}
		}
		if _, err := client.GetTopSongs(ctx, topParams); err != nil {
			t.Fatalf("GetTopSongs: %v", err)
		}
	}
}

func TestLivePlaylistLifecycle(t *testing.T) {
	client := loadLiveClient(t)
	if os.Getenv("OPENSUBSONIC_LIVE_TEST_WRITES") != "1" {
		t.Skip("set OPENSUBSONIC_LIVE_TEST=1 and OPENSUBSONIC_LIVE_TEST_WRITES=1 to run live write conformance tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	name := fmt.Sprintf("opensubsonic-mcp-test-%d", time.Now().UnixNano())
	pl, err := client.CreatePlaylist(ctx, name, nil)
	if err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	if pl == nil || pl.ID == "" {
		t.Fatalf("CreatePlaylist returned empty playlist ID")
	}
	t.Cleanup(func() {
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cleanCancel()
		if err := client.DeletePlaylist(cleanCtx, pl.ID); err != nil {
			t.Errorf("cleanup DeletePlaylist(%q): %v", pl.ID, err)
		}
	})

	fetched, err := client.GetPlaylist(ctx, pl.ID)
	if err != nil {
		t.Fatalf("GetPlaylist: %v", err)
	}
	if fetched == nil || fetched.Name != name {
		t.Fatalf("GetPlaylist returned %+v, want name %q", fetched, name)
	}

	comment := "conformance check"
	if err := client.UpdatePlaylist(ctx, subsonic.UpdatePlaylistParams{
		PlaylistID: pl.ID,
		Comment:    &comment,
	}); err != nil {
		t.Fatalf("UpdatePlaylist: %v", err)
	}
}
