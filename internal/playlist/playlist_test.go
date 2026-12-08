package playlist

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadMissingDir(t *testing.T) {
	playlists, order, err := Load(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil {
		t.Fatalf("expected nil error for missing dir, got %v", err)
	}
	if len(playlists) != 0 || len(order) != 0 {
		t.Fatalf("expected empty playlists for missing dir, got %v %v", playlists, order)
	}
}

func TestLoadSubdirsTopLevelFallbacksAndOrdering(t *testing.T) {
	tmp := t.TempDir()

	// Subdirectory playlist with explicit ID/Title.
	subZ := filepath.Join(tmp, "z-pack")
	if err := os.MkdirAll(subZ, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subZ, "playlist.json"), []byte(`{
		"id": "z-pack",
		"title": "Zebra Hits",
		"tracks": [{"title": "T1", "artist": "A1"}]
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	// Subdirectory playlist omitting ID and Title -> falls back to folder name.
	subFallback := filepath.Join(tmp, "alpha-pack")
	if err := os.MkdirAll(subFallback, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subFallback, "playlist.json"), []byte(`{
		"tracks": []
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	// Top-level .json playlist omitting ID -> falls back to filename stem.
	if err := os.WriteFile(filepath.Join(tmp, "beta.json"), []byte(`{
		"title": "beta mix",
		"tracks": [{"title": "T2", "artist": "A2"}]
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	// Hidden directory and invalid JSON should be ignored gracefully.
	if err := os.MkdirAll(filepath.Join(tmp, ".hidden"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".hidden", "playlist.json"), []byte(`{"id":"hidden","title":"AAA"}`), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "broken.json"), []byte(`{bad json`), 0644); err != nil {
		t.Fatal(err)
	}

	playlists, order, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(order) != 3 {
		t.Fatalf("expected 3 playlists, got %v", order)
	}

	// Case-insensitive title ordering: alpha-pack, beta mix, Zebra Hits.
	wantOrder := []string{"alpha-pack", "beta", "z-pack"}
	for i, id := range wantOrder {
		if order[i] != id {
			t.Fatalf("order[%d] = %q, want %q (full: %v)", i, order[i], id, order)
		}
	}

	if playlists["alpha-pack"].Title != "alpha-pack" {
		t.Fatalf("expected fallback title 'alpha-pack', got %q", playlists["alpha-pack"].Title)
	}
	if playlists["alpha-pack"].URLPrefix != "/playlists/alpha-pack/" {
		t.Fatalf("unexpected subdir URLPrefix: %q", playlists["alpha-pack"].URLPrefix)
	}
	if playlists["beta"].URLPrefix != "/playlists/" {
		t.Fatalf("unexpected top-level URLPrefix: %q", playlists["beta"].URLPrefix)
	}
	if len(playlists["z-pack"].Tracks) != 1 || playlists["z-pack"].Tracks[0].Title != "T1" {
		t.Fatalf("unexpected tracks on z-pack: %+v", playlists["z-pack"].Tracks)
	}
}
