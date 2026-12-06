# Party Music Trivia (LAN Zero-Dependency Edition)

A self-contained, local-network party music trivia web application built in Go. Compiles into a single binary with all HTML, CSS, and vanilla JavaScript embedded (`//go:embed web/*`), requires no Node.js, no external CDNs, no runtime API keys, and no internet connection during a party.

## Features

- **Single Binary + Local Assets:** Audio (`.m4a`), album artwork (`.jpg`), and trivia distractors live locally in `./playlists/<playlist-id>/`.
- **Automatic LAN Discovery & Native QR Code:** Detects the host's non-loopback IPv4 LAN address at startup and serves `/qr.png` so guests scan and join immediately on phones.
- **TV/Laptop Host Screen (`/host`):** Playlist selector, Question Mode (`Song Title`, `Artist / Band`, or `Random Mix`), shuffle toggle, host-only `<audio>` playback (avoids mobile autoplay blocks and room echo), 15-second decay timer, live reveal with album cover art, fastest-player callout, and leaderboard.
- **Mobile Phone Controller (`/play`):** High-contrast A/B/C/D buttons, 1-tap lock-in, instant score feedback, and `localStorage` nickname/ID persistence for seamless reconnects.
- **Server-Authoritative Decay Scoring:**
  - Wrong or > 15.0s: `0` points
  - Correct at elapsed seconds $t \in [0, 15]$: $\text{round}(\max(100, 1000 \times (1 - t/15)))$

## Quick Start

```bash
go mod tidy
go build -o music-trivia .
./music-trivia
```

The terminal prints the LAN URLs to open on the TV/laptop and phones:

```text
  Host Screen:   http://192.168.1.42:8080/host
  Player Join:   http://192.168.1.42:8080/play
```

### CLI Flags

| Flag | Default | Description |
|------|---------|-------------|
| `-port` | `8080` | HTTP server port |
| `-playlists` | `./playlists` | Directory containing playlist folders |
| `-host` | auto-detected | Optional LAN IPv4 override |

## Directory Structure

```text
music-trivia/
├── go.mod
├── main.go
├── main_test.go
├── README.md
├── web/
│   ├── host.html
│   ├── play.html
│   ├── style.css
│   └── app.js
├── scripts/
│   └── prep_playlist.go
└── playlists/
    └── demo-90s-2000s/
        ├── playlist.json
        ├── audio/
        │   └── <itunes_id>.m4a
        └── art/
            └── <itunes_id>.jpg
```

## Playlist JSON Schema

Each playlist lives in `./playlists/<id>/playlist.json` and follows this exact schema:

```json
{
  "id": "demo-90s-2000s",
  "title": "90s & 2000s Crowd Pleasers",
  "tracks": [
    {
      "itunes_id": 1440891171,
      "title": "Mr. Brightside",
      "artist": "The Killers",
      "year": 2003,
      "audio_file": "audio/1440891171.m4a",
      "art_file": "art/1440891171.jpg",
      "title_distractors": [
        "Somebody Told Me",
        "Take Me Out",
        "Last Nite"
      ],
      "artist_distractors": [
        "Franz Ferdinand",
        "The Strokes",
        "Interpol"
      ]
    }
  ]
}
```

## Preparing Playlists Locally (`scripts/prep_playlist.go`)

When you have a `playlist.json` containing track `title`, `artist`, `year`, `title_distractors`, and `artist_distractors`, run the helper script while connected to the internet to fetch real iTunes `trackId`, 30-second `.m4a` previews, and `.jpg` artwork into that playlist folder:

```bash
go run ./scripts/prep_playlist.go -input playlists/<your-playlist-id>/playlist.json
```

Pass `-force` to re-download existing `.m4a` and `.jpg` files.

---

## Reusable AI Agent Prompt: Add a New Playlist

Copy and paste the prompt below to any AI coding assistant when you want to generate a new offline playlist for this app:

```text
Create a new offline music trivia playlist in ./playlists/<PLAYLIST_ID>/ for this Go music-trivia app.

Theme / Era / Vibe: <DESCRIBE YOUR THEME, e.g., "1980s Synthpop & New Wave" or "2010s Pop Bangers">
Number of tracks: <e.g., 15>

Requirements:
1. Create ./playlists/<PLAYLIST_ID>/playlist.json using this exact schema:
   {
     "id": "<PLAYLIST_ID>",
     "title": "<HUMAN_READABLE_TITLE>",
     "tracks": [
       {
         "itunes_id": 0,
         "title": "<Track Title>",
         "artist": "<Artist Name>",
         "year": 1984,
         "audio_file": "",
         "art_file": "",
         "title_distractors": ["...", "...", "..."],
         "artist_distractors": ["...", "...", "..."]
       }
     ]
   }
2. Make sure every track has 3 plausible, era- and genre-matched title_distractors (not the correct title) and 3 plausible artist_distractors (not the correct artist).
3. Run:
   go run ./scripts/prep_playlist.go -input ./playlists/<PLAYLIST_ID>/playlist.json
   which queries https://itunes.apple.com/search?term=...&media=music&entity=song, populates real itunes_id, audio_file, and art_file values, and downloads every 30s .m4a clip to ./playlists/<PLAYLIST_ID>/audio/ and cover art to ./playlists/<PLAYLIST_ID>/art/.
4. Inspect the updated playlist.json and downloaded audio/ and art/ directories to verify every track matched the original artist (not a karaoke/tribute cover) and all .m4a and .jpg files are non-empty.
```
