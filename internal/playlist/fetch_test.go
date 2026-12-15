package playlist

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func httpResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func TestFetchPlaylistLookupAndFallback(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "test-pack")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}

	pl := &Playlist{
		ID:       "test-pack",
		Title:    "Test Pack",
		BaseDir:  plDir,
		JSONPath: filepath.Join(plDir, "playlist.json"),
		Tracks: []Track{
			{
				ITunesID:  101,
				Title:     "Song One",
				Artist:    "Artist One",
				AudioFile: "audio/101.m4a",
				ArtFile:   "art/101.jpg",
			},
			{
				ITunesID:  202,
				Title:     "Song Two",
				Artist:    "Artist Two",
				AudioFile: "audio/202.m4a",
				ArtFile:   "art/202.jpg",
			},
		},
	}
	raw, _ := json.MarshalIndent(pl, "", "  ")
	if err := os.WriteFile(pl.JSONPath, raw, 0644); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var lookupCalls int
	var searchCalls int
	var audioDownloads int

	fetcher := &Fetcher{
		Client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				mu.Lock()
				defer mu.Unlock()

				switch {
				case strings.HasPrefix(r.URL.String(), "https://mock.test/lookup"):
					lookupCalls++
					// Only return 101; 202 is delisted so it must fall back to search.
					return httpResponse(200, `{"resultCount":1,"results":[{
						"trackId":101,
						"trackName":"Song One",
						"artistName":"Artist One",
						"previewUrl":"https://cdn.mock.test/audio/101.m4a",
						"artworkUrl100":"https://cdn.mock.test/art/101/100x100bb.jpg"
					}]}`), nil
				case strings.HasPrefix(r.URL.String(), "https://mock.test/search"):
					searchCalls++
					return httpResponse(200, `{"resultCount":1,"results":[{
						"trackId":999,
						"trackName":"Song Two",
						"artistName":"Artist Two",
						"previewUrl":"https://cdn.mock.test/audio/999.m4a",
						"artworkUrl100":"https://cdn.mock.test/art/202/100x100bb.jpg"
					}]}`), nil
				case strings.HasPrefix(r.URL.String(), "https://cdn.mock.test/audio/"):
					audioDownloads++
					return httpResponse(200, "m4a-bytes"), nil
				case r.URL.String() == "https://cdn.mock.test/art/101/600x600bb.jpg":
					return httpResponse(200, "hires-101"), nil
				case r.URL.String() == "https://cdn.mock.test/art/202/600x600bb.jpg":
					// Force 100x100 fallback.
					return httpResponse(404, "not found"), nil
				case r.URL.String() == "https://cdn.mock.test/art/202/100x100bb.jpg":
					return httpResponse(200, "lowres-202"), nil
				default:
					return httpResponse(404, "unexpected url: "+r.URL.String()), nil
				}
			}),
		},
		LookupURL:   "https://mock.test/lookup",
		SearchURL:   "https://mock.test/search",
		Concurrency: 2,
		BatchSize:   100,
		BatchDelay:  0,
	}

	res := fetcher.FetchPlaylist(context.Background(), pl, FetchOptions{}, nil)
	if res.Downloaded != 2 || res.Cached != 0 || res.Failed != 0 {
		t.Fatalf("unexpected fetch result: %+v", res)
	}
	if lookupCalls != 1 || searchCalls != 1 {
		t.Fatalf("expected 1 lookup and 1 search call, got lookup=%d search=%d", lookupCalls, searchCalls)
	}
	if res.TracksUpdated {
		t.Fatalf("expected TracksUpdated=false when audio_file/art_file were already set")
	}

	// Verify both audio files and art files exist at original paths (including 100x100 fallback for 202).
	if b, err := os.ReadFile(filepath.Join(plDir, "art", "101.jpg")); err != nil || string(b) != "hires-101" {
		t.Fatalf("unexpected art 101: %q err=%v", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(plDir, "art", "202.jpg")); err != nil || string(b) != "lowres-202" {
		t.Fatalf("unexpected art 202 fallback: %q err=%v", string(b), err)
	}
	if r := CheckReadiness(pl); r.Ready != 2 || r.Missing != 0 {
		t.Fatalf("expected 2/2 ready after fetch, got %+v", r)
	}

	// Second run without Force should skip both as cached.
	prevAudio := audioDownloads
	res2 := fetcher.FetchPlaylist(context.Background(), pl, FetchOptions{Force: false}, nil)
	if res2.Cached != 2 || res2.Downloaded != 0 || audioDownloads != prevAudio {
		t.Fatalf("expected 2 cached and no downloads, got %+v (audioDownloads=%d->%d)", res2, prevAudio, audioDownloads)
	}

	// Third run with Force=true should re-download both.
	res3 := fetcher.FetchPlaylist(context.Background(), pl, FetchOptions{Force: true}, nil)
	if res3.Downloaded != 2 || res3.Cached != 0 {
		t.Fatalf("expected 2 downloaded on Force=true, got %+v", res3)
	}
}

func TestFetchPlaylistPartialFailureAndCancellation(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "partial")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}

	pl := &Playlist{
		ID:      "partial",
		Title:   "Partial Pack",
		BaseDir: plDir,
		Tracks: []Track{
			{ITunesID: 1, Title: "Good", Artist: "A", AudioFile: "audio/1.m4a", ArtFile: "art/1.jpg"},
			{ITunesID: 2, Title: "Bad", Artist: "B", AudioFile: "audio/2.m4a", ArtFile: "art/2.jpg"},
		},
	}

	fetcher := &Fetcher{
		Client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch {
				case strings.HasPrefix(r.URL.String(), "https://mock.test/lookup"):
					return httpResponse(200, `{"resultCount":2,"results":[
						{"trackId":1,"trackName":"Good","artistName":"A","previewUrl":"https://cdn.mock.test/1.m4a","artworkUrl100":"https://cdn.mock.test/1/100x100bb.jpg"},
						{"trackId":2,"trackName":"Bad","artistName":"B","previewUrl":"https://cdn.mock.test/2.m4a","artworkUrl100":"https://cdn.mock.test/2/100x100bb.jpg"}
					]}`), nil
				case r.URL.String() == "https://cdn.mock.test/1.m4a":
					return httpResponse(200, "audio-1"), nil
				case r.URL.String() == "https://cdn.mock.test/1/600x600bb.jpg":
					return httpResponse(200, "art-1"), nil
				default:
					return httpResponse(404, "missing"), nil
				}
			}),
		},
		LookupURL:   "https://mock.test/lookup",
		SearchURL:   "https://mock.test/search",
		Concurrency: 2,
		BatchDelay:  0,
	}

	res := fetcher.FetchPlaylist(context.Background(), pl, FetchOptions{}, nil)
	if res.Downloaded != 1 || res.Failed != 1 || len(res.Failures) != 1 {
		t.Fatalf("expected 1 downloaded, 1 failed; got %+v", res)
	}

	// Cancellation leaves no leftover temp files.
	ctx, cancel := context.WithCancel(context.Background())
	slowFetcher := &Fetcher{
		Client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				cancel()
				<-r.Context().Done()
				return nil, r.Context().Err()
			}),
		},
		LookupURL:   "https://mock.test/lookup",
		SearchURL:   "https://mock.test/search",
		Concurrency: 1,
		BatchDelay:  0,
	}

	plCancel := &Playlist{
		ID:      "cancel",
		Title:   "Cancel Pack",
		BaseDir: filepath.Join(tmp, "cancel"),
		Tracks: []Track{
			{ITunesID: 3, Title: "Slow", Artist: "C", AudioFile: "audio/3.m4a", ArtFile: "art/3.jpg"},
		},
	}
	_ = slowFetcher.FetchPlaylist(ctx, plCancel, FetchOptions{}, nil)
	time.Sleep(10 * time.Millisecond)

	matches, _ := filepath.Glob(filepath.Join(plCancel.BaseDir, "*", ".dl-*.tmp"))
	if len(matches) != 0 {
		t.Fatalf("expected no leftover temp files, found %v", matches)
	}
}
