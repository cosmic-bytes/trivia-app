package playlist

import (
	"context"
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

func TestTriviaPackLoadReadinessCloneAndFetchSkip(t *testing.T) {
	tmp := t.TempDir()

	// Explicit trivia pack via pack.json fallback, with one text-only and one image question.
	packDir := filepath.Join(tmp, "science-pack")
	if err := os.MkdirAll(filepath.Join(packDir, "images"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(packDir, "pack.json"), []byte(`{
		"id": "science-pack",
		"title": "Science Trivia",
		"kind": "trivia",
		"round_seconds": 22,
		"questions": [
			{
				"prompt": "What is H2O?",
				"category": "Chemistry",
				"difficulty": "easy",
				"answer": "Water",
				"distractors": ["Oxygen", "Hydrogen", "Salt"],
				"explanation": "Water consists of two hydrogen atoms and one oxygen atom."
			},
			{
				"prompt": "Identify this planet.",
				"category": "Astronomy",
				"answer": "Saturn",
				"distractors": ["Jupiter", "Mars", "Venus"],
				"image_file": "images/saturn.webp"
			}
		]
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	// Inferred trivia pack omitting kind, using playlist.json.
	inferredDir := filepath.Join(tmp, "inferred-trivia")
	if err := os.MkdirAll(inferredDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inferredDir, "playlist.json"), []byte(`{
		"title": "Inferred Trivia",
		"questions": [
			{
				"prompt": "Capital of Japan?",
				"answer": "Tokyo",
				"distractors": ["Osaka", "Kyoto", "Nagoya"]
			}
		]
	}`), 0644); err != nil {
		t.Fatal(err)
	}

	playlists, order, err := Load(tmp)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(order) != 2 {
		t.Fatalf("expected 2 packs, got %v", order)
	}

	inferred := playlists["inferred-trivia"]
	if inferred == nil || inferred.EffectiveKind() != KindTrivia || inferred.Kind != KindTrivia {
		t.Fatalf("expected inferred trivia kind, got %+v", inferred)
	}
	if r := CheckReadiness(inferred); r.Total != 1 || r.Ready != 1 || r.Missing != 0 {
		t.Fatalf("expected text-only trivia pack to be 1/1 ready, got %+v", r)
	}

	sci := playlists["science-pack"]
	if sci == nil || sci.EffectiveKind() != KindTrivia || sci.RoundSeconds != 22 {
		t.Fatalf("unexpected science pack metadata: %+v", sci)
	}
	if r := CheckReadiness(sci); r.Total != 2 || r.Ready != 1 || r.Missing != 1 {
		t.Fatalf("expected 1/2 ready while saturn.webp is missing, got %+v", r)
	}

	// Create image file -> 2/2 ready.
	if err := os.WriteFile(filepath.Join(packDir, "images", "saturn.webp"), []byte("webp-bytes"), 0644); err != nil {
		t.Fatal(err)
	}
	if r := CheckReadiness(sci); r.Total != 2 || r.Ready != 2 || r.Missing != 0 {
		t.Fatalf("expected 2/2 ready once image exists, got %+v", r)
	}

	// Clone deep-copies Questions and Distractors.
	cloned := sci.Clone()
	cloned.Questions[0].Answer = "Changed"
	cloned.Questions[0].Distractors[0] = "ChangedD"
	if sci.Questions[0].Answer != "Water" || sci.Questions[0].Distractors[0] != "Oxygen" {
		t.Fatalf("Clone did not deep-copy questions/distractors")
	}

	// FetchPlaylist should skip trivia packs without creating audio/ or art/ dirs.
	fetcher := NewFetcher()
	res := fetcher.FetchPlaylist(context.Background(), sci, FetchOptions{}, nil)
	if res.Downloaded != 0 || res.Failed != 0 || res.Cached != 0 || res.Total != 0 {
		t.Fatalf("expected FetchPlaylist to no-op on trivia pack, got %+v", res)
	}
	if _, err := os.Stat(filepath.Join(packDir, "audio")); !os.IsNotExist(err) {
		t.Fatalf("expected FetchPlaylist not to create audio dir for trivia pack")
	}
}
