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
	if _, err := client.Search3(ctx, subsonic.Search3Params{Query: "", SongCount: 10}); err != nil {
		t.Fatalf("Search3(query=\"\"): %v", err)
	}
	if _, err := client.GetAlbumList2(ctx, subsonic.AlbumList2Params{Type: "alphabeticalByName", Size: 10}); err != nil {
		t.Fatalf("GetAlbumList2(alphabeticalByName, 10): %v", err)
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
