package playlist

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDownloadManagerLifecycleAndConflict(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "pack")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}

	releaseFirst := make(chan struct{})
	firstEntered := make(chan struct{})

	fetcher := &Fetcher{
		Client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				switch {
				case strings.HasPrefix(r.URL.String(), "https://mock.test/lookup"):
					select {
					case <-firstEntered:
					default:
						close(firstEntered)
					}
					select {
					case <-releaseFirst:
					case <-r.Context().Done():
						return nil, r.Context().Err()
					}
					return httpResponse(200, `{"resultCount":1,"results":[{
						"trackId":10,
						"trackName":"Song Ten",
						"artistName":"Artist Ten",
						"previewUrl":"https://cdn.mock.test/10.m4a",
						"artworkUrl100":"https://cdn.mock.test/10/100x100bb.jpg"
					}]}`), nil
				case r.URL.String() == "https://cdn.mock.test/10.m4a":
					return httpResponse(200, "audio-10"), nil
				case r.URL.String() == "https://cdn.mock.test/10/600x600bb.jpg":
					return httpResponse(200, "art-10"), nil
				default:
					return httpResponse(404, "not found"), nil
				}
			}),
		},
		LookupURL:   "https://mock.test/lookup",
		SearchURL:   "https://mock.test/search",
		Concurrency: 1,
		BatchDelay:  0,
	}

	mgr := NewDownloadManager(fetcher, nil)
	if st := mgr.Status(); st.Active || st.Status != "idle" {
		t.Fatalf("expected initial idle status, got %+v", st)
	}

	pl := &Playlist{
		ID:      "pack",
		Title:   "Pack",
		BaseDir: plDir,
		Tracks: []Track{
			{ITunesID: 10, Title: "Song Ten", Artist: "Artist Ten", AudioFile: "audio/10.m4a", ArtFile: "art/10.jpg"},
		},
	}

	st, err := mgr.Start([]*Playlist{pl}, false)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if !st.Active || st.Status != "running" || st.TotalTracks != 1 {
		t.Fatalf("unexpected start status: %+v", st)
	}

	<-firstEntered

	// Second Start while active must fail with ErrDownloadInProgress.
	if _, err := mgr.Start([]*Playlist{pl}, false); !errors.Is(err, ErrDownloadInProgress) {
		t.Fatalf("expected ErrDownloadInProgress, got %v", err)
	}

	close(releaseFirst)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur := mgr.Status()
		if !cur.Active {
			if cur.Status != "completed" || cur.DownloadedTracks != 1 || cur.CompletedTracks != 1 {
				t.Fatalf("unexpected completed status: %+v", cur)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for download completion")
}

func TestDownloadManagerCancel(t *testing.T) {
	tmp := t.TempDir()
	plDir := filepath.Join(tmp, "pack")
	if err := os.MkdirAll(plDir, 0755); err != nil {
		t.Fatal(err)
	}

	started := make(chan struct{})
	fetcher := &Fetcher{
		Client: &http.Client{
			Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				select {
				case <-started:
				default:
					close(started)
				}
				<-r.Context().Done()
				return nil, r.Context().Err()
			}),
		},
		LookupURL:   "https://mock.test/lookup",
		SearchURL:   "https://mock.test/search",
		Concurrency: 1,
		BatchDelay:  0,
	}

	mgr := NewDownloadManager(fetcher, nil)
	pl := &Playlist{
		ID:      "pack",
		Title:   "Pack",
		BaseDir: plDir,
		Tracks: []Track{
			{ITunesID: 10, Title: "Song Ten", Artist: "Artist Ten", AudioFile: "audio/10.m4a", ArtFile: "art/10.jpg"},
		},
	}

	if _, err := mgr.Start([]*Playlist{pl}, false); err != nil {
		t.Fatal(err)
	}
	<-started
	mgr.Cancel()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur := mgr.Status()
		if !cur.Active {
			if cur.Status != "cancelled" {
				t.Fatalf("expected status=cancelled, got %+v", cur)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for download cancellation")
}
