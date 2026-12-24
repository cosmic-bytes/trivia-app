# Party Music Trivia (LAN Zero-Dependency Edition)

A self-contained, local-network party music trivia web application built in Go. Compiles into a single binary with all HTML, CSS, and vanilla JavaScript embedded (`//go:embed web/*`), requires no Node.js, no external CDNs, no runtime API keys, and no internet connection during a party.

<table>
  <tr>
    <th width="74%">Host Screen (<code>/host</code>)</th>
    <th width="26%">Mobile (<code>/play</code>)</th>
  </tr>
  <tr>
    <td width="74%"><img src="docs/screenshots/host-lobby.jpg" alt="Party Music Trivia host screen lobby" width="100%" /></td>
    <td width="26%"><img src="docs/screenshots/player-controller.jpg" alt="Party Music Trivia mobile player controller" width="100%" /></td>
  </tr>
</table>

## Features

- **Single Binary + Local Assets:** Audio (`.m4a`), album artwork (`.jpg`), and trivia distractors live locally in `./playlists/<playlist-id>/`.
- **Automatic LAN Discovery & Native QR Code:** Detects the host's non-loopback IPv4 LAN address at startup and serves `/qr.png` so guests scan and join immediately on phones.
- **TV/Laptop Host Screen (`/host`):** Playlist selector, Question Mode (`Song Title`, `Artist / Band`, or `Random Mix`), shuffle toggle, host-only `<audio>` playback (avoids mobile autoplay blocks and room echo), 15-second decay timer, live reveal with album cover art, fastest-player callout, and leaderboard.
- **Mobile Phone Controller (`/play`):** High-contrast A/B/C/D buttons, 1-tap lock-in, instant score feedback, and `localStorage` nickname/ID persistence for seamless reconnects.
- **Server-Authoritative Decay Scoring:**
  - Wrong or > 15.0s: `0` points
  - Correct at elapsed seconds $t \in [0, 15]$: $\text{round}(\max(100, 1000 \times (1 - t/15)))$
- **Power Cards Mode:** Optional lobby toggle awarding bottom-50% round performers a card roll (max hand of 3, up to 1 card played per reveal break) to affect the next round:
  - **Buffs**
    - ⚡ **Double Points (`2×`):** Doubles your points on the next round (stacks with other multipliers).
    - ✂️ **50/50 Cut (`50/50`):** Eliminates 2 wrong answer choices on the next round.
    - 🛡️ **Shield (`BLOCK`):** Clears any debuffs already targeting you and blocks all incoming debuffs for the next round.
    - ❄️ **Time Freeze (`5s`):** Freezes your score decay for the first 5 seconds of the next round (full 1,000 base points within 5s, shifted decay afterward; the 15s timeout still applies).
    - 🪞 **Reverse (`REFLECT`):** Secretly arms a trap during the break (hidden from rivals and the host feed until triggered) that bounces existing and incoming debuffs back onto their senders.
    - 🛟 **Second Chance (`2 TRIES`):** Your first wrong answer crosses out that option instead of locking you out.
    - 🎲 **High Roller (`3× / -500`):** Triples your points if correct next round, but costs `-500` points if you miss or time out.
    - 🦜 **Piggyback (`75%`):** Target a rival to also earn 75% of whatever points they score on the next round (without subtracting from them).
    - 💻 **Brute Force (`3s CRACK`):** Automatically eliminates 1 wrong option every 3 seconds until only the answer remains.
    - 🕵️ **Spyware (`SPY`):** Target a rival to see which option they pick live during the next round.
    - 🦃 **Turkey (`+500/+1500`):** Get 2 correct answers in a row for +500 bonus points, or 3 in a row for +1,500 bonus points.
  - **Opponent Debuffs**
    - 📉 **Half Points (`½×`):** Halves a rival's points on the next round (stacks with other multipliers).
    - 🔀 **Word Scramble (`XYZ`):** Scrambles the letters in a rival's choices, randomizes button order, and hides A–D labels.
    - 🌪️ **Button Chaos (`0.2s`):** Continuously shuffles a rival's answer button positions every 0.2 seconds.
    - 🔒 **Lockout (`4s`):** Disables a rival's answer buttons for the first 4 seconds of the next round.
    - 🙃 **Upside Down (`180°`):** Flips a rival's answer buttons upside down for the next round.
    - 👆 **Sticky Buttons (`3× TAP`):** Forces a rival to tap an answer 3 times to lock it in on the next round.
    - 🧊 **Frozen Screen (`SHAKE`):** Freezes a rival's answer buttons in ice—shake to thaw on mobile HTTPS (automatically falls back to rapid tap-to-shatter on desktops or plain LAN HTTP).
    - ⏳ **Quicksand (`SAND`):** Rising sand gradually buries a rival's answer buttons as the timer runs down.
    - 💥 **Popup Flood (`DDOS`):** Floods a rival's screen with 4 fake system error popups they must close before answering.
    - 💣 **Bomb (`6s BOOM`):** Throws a 6-second time bomb at a rival—if they don't answer before it explodes, their options are destroyed.
    - 🦝 **Pickpocket (`40%`):** Steals 40% of the points a rival earns on the next round.
  - **1 vs. Many / Room-Wide**
    - 🏴‍☠️ **Tax Collector (`15% ALL`):** Steals 15% of the points every rival earns on the next round.
    - 🌩️ **EMP (`ALL 2.5s`):** Locks every rival's answer buttons for the first 2.5 seconds of the next round.
    - 🔥 **Blitz Round (`½ TIME`):** Cuts the next round's timer in half for every player in the room.
    - 🛝 **Slide to Answer (`SLIDE`):** Forces every player in the room to drag a slider dot across the button to lock in their answer next round.
    - 🕶️ **Night Vision (`NVG`):** Blacks out the TV and every rival's answer choices (leaving them barely visible) while giving you glowing green Night Vision goggles.
    - 🦠 **Ransomware (`200 PTS`):** Encrypts every rival's choices—each victim can pay you 200 points mid-round to decrypt immediately or guess blind.
    - 💰 **Moneybags (`+50/TAP`):** Replaces time decay for the whole room next round—tap the right answer repeatedly for +50 pts per tap (with a fair rate cap), but a wrong tap wipes all your banked points for the round.
- **Session Scoreboard:** Tracks cumulative scores across completed games in memory with an optional host reset.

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

### Downloading Songs & Artwork (Prebuilt Releases)

Release archives bundle the `playlists/*/playlist.json` track manifests without copyrighted `.m4a` audio or `.jpg` cover art. Before hosting a game offline, fetch the media locally while connected to the internet in either of two ways:

1. **From the Host Lobby (`/host`):** Start `./music-trivia`, open the Host Screen, select a playlist, and click **Download Playlist** (or **Download All**). Live progress is shown right in the lobby.
2. **From the CLI (no Go toolchain required):**
   ```bash
   ./music-trivia fetch -list              # Check which playlists are downloaded
   ./music-trivia fetch                    # Download audio & art for all playlists
   ./music-trivia fetch demo-90s-2000s     # Download one or more specific playlists
   ./music-trivia fetch -force             # Re-download existing files
   ```

### CLI Flags

| Flag | Default | Description |
|------|---------|-------------|
| `-port` | `8080` | HTTP server port |
| `-playlists` | `./playlists` | Directory containing playlist folders |
| `-host` | auto-detected | Optional LAN IPv4 override |
| `-host-pin` | `""` | Optional PIN protecting `/host`, host WebSocket, and `/api/downloads` (also reads `HOST_PIN` env var) |
| `-no-downloads` | `false` | Disable HTTP playlist downloads (`/api/downloads`) at runtime |

### Public Hosting (Tailscale Funnel)

When exposing the server publicly via Tailscale Funnel:

```bash
HOST_PIN=1234 ./music-trivia -no-downloads
```

- `/qr.png` automatically encodes the `https://<your-node>.ts.net/play` Funnel URL from forwarded headers.
- `HOST_PIN` / `-host-pin` requires a PIN (with `HttpOnly` session cookies and rate limiting) before unlocking host controls, while players on `/play` can still join normally.
- `-no-downloads` keeps `/playlists/` read-only over HTTP (only `.m4a`, `.jpg`, `.jpeg`, and `.png` assets are served; directory listings and `playlist.json` are blocked).

## Directory Structure

```text
music-trivia/
├── go.mod
├── main.go
├── main_test.go
├── README.md
├── internal/
│   ├── cards/
│   │   ├── catalog.go
│   │   ├── effects.go
│   │   └── cards_test.go
│   ├── game/
│   │   ├── cards.go
│   │   ├── cards_test.go
│   │   ├── client.go
│   │   ├── game_test.go
│   │   ├── hub.go
│   │   ├── player.go
│   │   ├── protocol.go
│   │   ├── round.go
│   │   ├── scoring.go
│   │   └── state.go
│   ├── playlist/
│   │   ├── playlist.go
│   │   └── playlist_test.go
│   └── server/
│       ├── lan.go
│       ├── router.go
│       └── server_test.go
├── web/
│   ├── host.html
│   ├── play.html
│   ├── style.css
│   ├── app.js
│   └── cards.js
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
