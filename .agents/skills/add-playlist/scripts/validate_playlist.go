package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Playlist struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Tracks []Track `json:"tracks"`
}

type Track struct {
	ITunesID          int64    `json:"itunes_id"`
	Title             string   `json:"title"`
	Artist            string   `json:"artist"`
	Year              int      `json:"year"`
	AudioFile         string   `json:"audio_file"`
	ArtFile           string   `json:"art_file"`
	TitleDistractors  []string `json:"title_distractors"`
	ArtistDistractors []string `json:"artist_distractors"`
}

var kebabCaseRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func main() {
	inputPath := flag.String("input", "", "Path to playlists/<id>/playlist.json")
	checkAssets := flag.Bool("check-assets", true, "Verify audio/art files exist, are non-empty, and have no orphans")
	flag.Parse()

	if strings.TrimSpace(*inputPath) == "" {
		fmt.Fprintln(os.Stderr, "Usage: go run ./.agents/skills/add-playlist/scripts/validate_playlist.go -input playlists/<id>/playlist.json [-check-assets=true]")
		os.Exit(1)
	}

	raw, err := os.ReadFile(*inputPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: failed reading %s: %v\n", *inputPath, err)
		os.Exit(1)
	}

	var pl Playlist
	if err := json.Unmarshal(raw, &pl); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: invalid JSON in %s: %v\n", *inputPath, err)
		os.Exit(1)
	}

	var errs []string
	addErr := func(format string, args ...any) {
		errs = append(errs, fmt.Sprintf(format, args...))
	}

	baseDir := filepath.Dir(*inputPath)
	absBaseDir, absErr := filepath.Abs(baseDir)
	expectedID := filepath.Base(baseDir)
	if absErr == nil {
		expectedID = filepath.Base(absBaseDir)
	}

	if strings.TrimSpace(pl.ID) == "" {
		addErr("playlist id is empty")
	} else {
		if !kebabCaseRe.MatchString(pl.ID) {
			addErr("playlist id %q must be lowercase kebab-case (^[a-z0-9]+(-[a-z0-9]+)*$)", pl.ID)
		}
		if pl.ID != expectedID {
			addErr("playlist id %q does not match parent folder name %q", pl.ID, expectedID)
		}
	}

	if strings.TrimSpace(pl.Title) == "" {
		addErr("playlist title is empty")
	}

	if len(pl.Tracks) == 0 {
		addErr("playlist has no tracks")
	} else if len(pl.Tracks) < 5 {
		fmt.Fprintf(os.Stderr, "WARNING: playlist %q has only %d tracks (recommended >= 5)\n", pl.ID, len(pl.Tracks))
	}

	maxYear := time.Now().Year() + 1
	seenITunesIDs := make(map[int64]int)
	seenTrackPairs := make(map[string]int)
	referencedAssets := make(map[string]bool)

	for i, tr := range pl.Tracks {
		idx := i + 1

		if tr.ITunesID <= 0 {
			addErr("track %d (%q): itunes_id must be > 0, got %d", idx, tr.Title, tr.ITunesID)
		} else if prev, dup := seenITunesIDs[tr.ITunesID]; dup {
			addErr("track %d (%q): duplicate itunes_id %d (already used by track %d)", idx, tr.Title, tr.ITunesID, prev)
		} else {
			seenITunesIDs[tr.ITunesID] = idx
		}

		titleTrim := strings.TrimSpace(tr.Title)
		artistTrim := strings.TrimSpace(tr.Artist)
		if titleTrim == "" {
			addErr("track %d: title is empty", idx)
		}
		if artistTrim == "" {
			addErr("track %d (%q): artist is empty", idx, tr.Title)
		}
		if titleTrim != "" && artistTrim != "" {
			pairKey := strings.ToLower(titleTrim) + "\x00" + strings.ToLower(artistTrim)
			if prev, dup := seenTrackPairs[pairKey]; dup {
				addErr("track %d (%q - %q): duplicate track already appears at track %d", idx, tr.Title, tr.Artist, prev)
			} else {
				seenTrackPairs[pairKey] = idx
			}
		}

		if tr.Year < 1900 || tr.Year > maxYear {
			addErr("track %d (%q): year %d out of range [1900, %d]", idx, tr.Title, tr.Year, maxYear)
		}

		validateDistractors(idx, tr.Title, "title", tr.Title, tr.TitleDistractors, addErr)
		validateDistractors(idx, tr.Title, "artist", tr.Artist, tr.ArtistDistractors, addErr)

		if tr.ITunesID > 0 {
			expectedAudio := fmt.Sprintf("audio/%d.m4a", tr.ITunesID)
			expectedArt := fmt.Sprintf("art/%d.jpg", tr.ITunesID)
			if tr.AudioFile != expectedAudio {
				addErr("track %d (%q): audio_file is %q, want %q", idx, tr.Title, tr.AudioFile, expectedAudio)
			}
			if tr.ArtFile != expectedArt {
				addErr("track %d (%q): art_file is %q, want %q", idx, tr.Title, tr.ArtFile, expectedArt)
			}
			referencedAssets[filepath.ToSlash(tr.AudioFile)] = true
			referencedAssets[filepath.ToSlash(tr.ArtFile)] = true
		}

		if *checkAssets {
			checkAssetFile(idx, tr.Title, "audio_file", baseDir, tr.AudioFile, addErr)
			checkAssetFile(idx, tr.Title, "art_file", baseDir, tr.ArtFile, addErr)
		}
	}

	if *checkAssets {
		for _, sub := range []string{"audio", "art"} {
			subDir := filepath.Join(baseDir, sub)
			entries, err := os.ReadDir(subDir)
			if err != nil {
				addErr("failed reading %s directory: %v", sub, err)
				continue
			}
			for _, entry := range entries {
				name := entry.Name()
				if strings.HasPrefix(name, ".") {
					continue
				}
				rel := sub + "/" + name
				if entry.IsDir() {
					addErr("unexpected directory %q inside %s/", name, sub)
					continue
				}
				if !referencedAssets[rel] {
					addErr("orphaned file %q is not referenced by playlist.json", rel)
				}
			}
		}
	}

	if len(errs) > 0 {
		fmt.Fprintf(os.Stderr, "Validation failed for %s (%d error(s)):\n", *inputPath, len(errs))
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		os.Exit(1)
	}

	fmt.Printf("OK: %s (%s) — %d tracks valid\n", pl.ID, pl.Title, len(pl.Tracks))
}

func validateDistractors(idx int, trackLabel, fieldName, correct string, distractors []string, addErr func(string, ...any)) {
	if len(distractors) != 3 {
		addErr("track %d (%q): %s_distractors has %d entries, want 3", idx, trackLabel, fieldName, len(distractors))
		return
	}
	seen := make(map[string]bool, 4)
	correctKey := strings.ToLower(strings.TrimSpace(correct))
	if correctKey != "" {
		seen[correctKey] = true
	}
	for j, d := range distractors {
		trimmed := strings.TrimSpace(d)
		if trimmed == "" {
			addErr("track %d (%q): %s_distractors[%d] is empty", idx, trackLabel, fieldName, j)
			continue
		}
		key := strings.ToLower(trimmed)
		if key == correctKey {
			addErr("track %d (%q): %s_distractors[%d] (%q) duplicates correct %s", idx, trackLabel, fieldName, j, d, fieldName)
			continue
		}
		if seen[key] {
			addErr("track %d (%q): duplicate entry %q in %s_distractors", idx, trackLabel, d, fieldName)
			continue
		}
		seen[key] = true
	}
}

func checkAssetFile(idx int, trackLabel, fieldName, baseDir, relPath string, addErr func(string, ...any)) {
	if strings.TrimSpace(relPath) == "" {
		return
	}
	fullPath := filepath.Join(baseDir, filepath.FromSlash(relPath))
	info, err := os.Stat(fullPath)
	if err != nil {
		addErr("track %d (%q): missing %s %q: %v", idx, trackLabel, fieldName, relPath, err)
		return
	}
	if info.IsDir() {
		addErr("track %d (%q): %s %q is a directory", idx, trackLabel, fieldName, relPath)
		return
	}
	if info.Size() == 0 {
		addErr("track %d (%q): %s %q is empty (0 bytes)", idx, trackLabel, fieldName, relPath)
	}
}
