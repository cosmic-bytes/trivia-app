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
	if playlists["alpha-pack"].BaseDir != subFallback || playlists["alpha-pack"].JSONPath != filepath.Join(subFallback, "playlist.json") {
		t.Fatalf("unexpected BaseDir/JSONPath on alpha-pack: %q / %q", playlists["alpha-pack"].BaseDir, playlists["alpha-pack"].JSONPath)
	}
	if playlists["beta"].URLPrefix != "/playlists/" {
		t.Fatalf("unexpected top-level URLPrefix: %q", playlists["beta"].URLPrefix)
	}
	if playlists["beta"].BaseDir != tmp || playlists["beta"].JSONPath != filepath.Join(tmp, "beta.json") {
		t.Fatalf("unexpected BaseDir/JSONPath on beta: %q / %q", playlists["beta"].BaseDir, playlists["beta"].JSONPath)
	}
	if len(playlists["z-pack"].Tracks) != 1 || playlists["z-pack"].Tracks[0].Title != "T1" {
		t.Fatalf("unexpected tracks on z-pack: %+v", playlists["z-pack"].Tracks)
	}
}

func TestReadinessAndClone(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "pack")
	if err := os.MkdirAll(filepath.Join(plDir, "audio"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(plDir, "art"), 0755); err != nil {
		t.Fatal(err)
	}

	pl := &Playlist{
		ID:       "pack",
		Title:    "Pack",
		BaseDir:  plDir,
		JSONPath: filepath.Join(plDir, "playlist.json"),
		Tracks: []Track{
			{
				ITunesID:          1,
				Title:             "One",
				Artist:            "Artist 1",
				AudioFile:         "audio/1.m4a",
				ArtFile:           "art/1.jpg",
				TitleDistractors:  []string{"A", "B", "C"},
				ArtistDistractors: []string{"X", "Y", "Z"},
			},
			{
				ITunesID:  2,
				Title:     "Two",
				Artist:    "Artist 2",
				AudioFile: "audio/2.m4a",
				ArtFile:   "art/2.jpg",
			},
		},
	}

	// 0 ready initially.
	r := CheckReadiness(pl)
	if r.Total != 2 || r.Ready != 0 || r.Missing != 2 {
		t.Fatalf("expected 0/2 ready, got %+v", r)
	}

	// Track 1 audio exists, art is empty -> still not ready.
	if err := os.WriteFile(filepath.Join(plDir, "audio", "1.m4a"), []byte("audio1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "art", "1.jpg"), []byte{}, 0644); err != nil {
		t.Fatal(err)
	}
	r = CheckReadiness(pl)
	if r.Total != 2 || r.Ready != 0 || r.Missing != 2 {
		t.Fatalf("expected empty art file to count as not ready, got %+v", r)
	}

	// Fill Track 1 art -> partial ready (1/2).
	if err := os.WriteFile(filepath.Join(plDir, "art", "1.jpg"), []byte("art1"), 0644); err != nil {
		t.Fatal(err)
	}
	r = CheckReadiness(pl)
	if r.Total != 2 || r.Ready != 1 || r.Missing != 1 {
		t.Fatalf("expected 1/2 ready, got %+v", r)
	}

	// Fill Track 2 audio & art -> all ready (2/2).
	if err := os.WriteFile(filepath.Join(plDir, "audio", "2.m4a"), []byte("audio2"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(plDir, "art", "2.jpg"), []byte("art2"), 0644); err != nil {
		t.Fatal(err)
	}
	r = CheckReadiness(pl)
	if r.Total != 2 || r.Ready != 2 || r.Missing != 0 {
		t.Fatalf("expected 2/2 ready, got %+v", r)
	}

	// Clone deep-copies Tracks and distractors.
	cloned := pl.Clone()
	cloned.Tracks[0].Title = "Mutated"
	cloned.Tracks[0].TitleDistractors[0] = "MutatedD"
	if pl.Tracks[0].Title != "One" || pl.Tracks[0].TitleDistractors[0] != "A" {
		t.Fatalf("Clone did not deep-copy tracks/distractors")
	}
}
