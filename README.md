# GoRadio Automation

A lightweight, cross-platform radio broadcast automation system written in Go—inspired by RadioDJ. GoRadio compiles into a single standalone executable with an embedded web interface, SQLite database, flexible rotation engine, scheduled events, time announcements, text-to-speech (TTS) DJ voiceovers, a 10-band graphic equalizer, and a built-in MP3/Icecast streaming server.

**[View Source Code on GitHub](https://github.com/JohanD-H/GoRadio)** · **[Download Releases](https://github.com/JohanD-H/GoRadio/releases)** · **[Report an Issue](https://github.com/JohanD-H/GoRadio/issues)**

---

## Features

- **Single-Binary Architecture:** Uses Go's `//go:embed` to bundle the entire 9-tab Web UI inside the executable and `modernc.org/sqlite` (pure Go, no CGO required) for zero-dependency deployment on Windows, Linux, and macOS.
- **Live Broadcast Console & Universal Multi-Page Cartwall:**
  - Sticky top navigation bar with a high-visibility studio countdown timer, live volume slider, and priority queue view.
  - **Live Broadcast Monitor Bar:** Displays real-time HTTP listener counts, external Icecast connection status, a one-click stream URL copy button, and an inline live monitor player directly on the **Live & Priority Queue** tab.
  - **Live Auto-Play Toggle & Manual Queue Mode:** Switch between continuous rotation playback (**Auto-Play: ON**) and **Manual Queue Mode** (**Auto-Play: OFF**) directly from the Live console. When turned off, the current track finishes cleanly, any manually queued tracks play through, and GoRadio pauses automatic rotation with a clear `MANUAL QUEUE` indicator.
  - **Multi-Page Universal Cartwall (`cartwall.json`):** Create, rename, and switch between multiple named 24-pad cartwalls (e.g., per DJ or show) with custom pad colors, audio looping (`play_audio` instant overlay/bed), instant solo interruption (`play_audio_solo`), priority queuing (`queue_audio`), live streams (`play_stream`), microphone/line-in inputs (`play_linein`), or one-click triggers for saved events, external scripts, rotations, categories, time announcements, volume/output gain presets, and track skips. Includes a live **Edit Pads: OFF / ON** safety toggle, cue-range badges (`✂`), and instant keyboard hotkeys (`1`–`0`, `-`, `=` for Pads **1–12**; `Q`–`P`, `[`, `]` for Pads **13–24**).
  - **Drag-and-Drop Queue & Rotation Management:** Reorder upcoming tracks in the **Priority Queue** (or remove individual items) and rearrange **Rotation Steps** via drag-and-drop (`⋮⋮`) or quick action buttons, plus press `Escape` anytime to close open editor modals.
  - **Unified Logs Tab:** Switch between **System Console Logs** (mirroring `stdout` and `stderr` in real time with auto-scroll and `.txt` download) and **Scheduled Event Execution History** from a single toolbar.
  - **Cue-In / Cue-Out Markers & Audio Previewer:** Set precision `Start (s)` and `End (s)` cue points on audio files in Cartwall pads and Scheduled Events (with optional looping) using the built-in browser `<audio>` cue previewer featuring `0.5x`/`0.75x`/`1.0x` pitch-preserved speed control and up to `300%` Web Audio gain boost.
- **Built-In Live MP3 Broadcaster & Icecast / Shoutcast Source:**
  - **Direct HTTP Stream (`/stream.mp3`):** Streams live 44.1 kHz stereo MP3 audio (`64–320 kbps`) straight from GoRadio's web port with lowercase `icy-metaint` in-stream metadata so VLC, Sonos, Winamp, browsers, and mobile radio apps display live `Artist - Title` updates without needing an external relay server.
  - **External Icecast & Shoutcast Source Client:** Pushes encoded audio directly to external Icecast 2.4+ or Shoutcast v2 servers via HTTP `PUT` with automatic reconnection and live `/admin/metadata` track updates.
  - **Lockstep Real-Time PCM Mixer:** Blends main program audio, crossfades, `SayTime` overlays, DJ voiceovers, and cartwall pads in lockstep into a single shared FFmpeg `libmp3lame` encoder pass.
  - **Headless / No-Sound-Card Mode (`none`):** Select **None / Headless (Stream Only)** in **Settings** (or run on a Linux VPS, Docker container, or headless Raspberry Pi with no ALSA/PulseAudio hardware) to pace audio at exact 1x real-time speed straight to `/stream.mp3` and Icecast.
- **10-Band ISO Graphic Equalizer (`Equalizer` Tab):**
  - Dedicated studio fader console covering `31 Hz` through `16 kHz` (`-12 dB` to `+12 dB`) with instant presets (**Flat**, **FM Broadcast Punch**, **Vocal / Talk Clarity**, **Bass Boost**, **Bright / Air**).
  - Works across both **FFmpeg** (shaping both local output and `/stream.mp3` / Icecast broadcasts on the next track/crossfade) and **MPV** (applying live mid-song over IPC), with automatic `alimiter` protection whenever any band is boosted above `0 dB`.
- **Intelligent Rotation & Separation Engine:**
  - Supports `Least Recently Played`, `Least Played`, `Random`, and **Custom SQL** selection rules.
  - Configurable separation timers (`Minutes`, `Hours`, `Days`, `Weeks`) for **Artist** (including optional multi-artist tag splitting), **Song Title** (prevents covers/remixes from clustering), and **Exact Track (Artist + Title)**.
  - Multi-tier fallback ladder prevents dead air even if strict separation timers block every candidate.
- **Audio Playback, Crossfading & Silence Trimming (`ffmpeg` or `mpv`):**
  - Choose between the built-in **FFmpeg PCM** engine or **MPV (IPC)** backend, routing audio to any OS sound card, Virtual Audio Cable, or **None / Headless (Stream Only)** mode (live streaming requires the **FFmpeg** engine).
  - Configurable **Crossfading** (`0–15s`) for smooth, gap-free transitions between music tracks while automatically bypassing short jingles, spoken announcements, news, and weather bulletins.
  - Live volume control (`0–100%`) persisted across restarts, seamless mid-track Pause/Resume, and visual end-of-track countdown warnings.
  - Optional real-time **Start Silence** and **End Silence** trimming (`silenceremove`) with adjustable dB threshold.
  - **OS Process Priority Control (`Normal`, `Above Normal`, `High`):** Elevates GoRadio's OS CPU priority class (and automatically propagates it to all child `ffmpeg` and `mpv` audio decoder/encoder subprocesses) to prevent audio dropouts on older or lower-power CPUs.
- **Output Gain Boost (`0–24 dB`) with Peak Limiter:** Applies real-time dB amplification (`volume` + `alimiter` at `0.98`) across music tracks, DJ voiceovers, time announcements, and cartwall pads—ideal for driving low-output USB DACs or FM transmitters without digital clipping.
- **Live Streaming Media URLs & Microphone / Line-In Inputs:**
  - **Streaming Media URLs (`http://` / `https://`):** Add Icecast, Shoutcast, or HLS relays directly into any Category (including creating new categories inline) or trigger them from Scheduled Events and Cartwall pads with automatic HTTP reconnection, `-clean` protection, and configurable max-duration cutoffs across both FFmpeg and MPV.
  - **Microphone & Line-In Capture (`linein://`):** Select OS capture devices (DirectShow on Windows, PulseAudio/PipeWire on Linux, AVFoundation on macOS) in Categories, Events, or Cartwall with low-latency capture and timed return to rotation.
- **Flexible Event Scheduler:**
  - Supports `Every X Minutes`, `Hourly`, `Even Hours`, `Odd Hours`, `Daily`, `Weekly` (multi-day), `1st Day of Month`, `Last Day of Month`, `Yearly (MM-DD)`, and `Nth Weekday of Month` (e.g., 1st Sunday of December), plus a live **Next Scheduled Event** countdown banner.
  - **Built-in Actions & Multi-Action Sequences:** Chain multiple actions together in a single event with **`Multi-Action Sequence`** (including optional per-step delays and drag-and-drop ordering), or run standalone actions: `Say Current Time` (`Overlay`, `Pause & Resume`, or `Queue` modes), `Play Track from Category`, `Play Audio File (No Overlay)` (with optional `Start`/`End` cue points and looping), `Play Streaming Media URL`, `Play Microphone / Line-In`, `Switch Active Rotation`, `Enable / Disable Event`, `Enable / Disable Announcements`, `Set Rotation Separation`, `Set Silence Trimming`, `Scan Music Folder`, `Clean Missing Tracks`, `Set Volume`, `Set Output Gain`, and `Skip Current Track`.
  - **External Script Hooks:** Runs PowerShell (`.ps1`), Batch (`.bat`), or Bash (`.sh`) scripts with optional CLI arguments, pipes live playback state (`is_playing`, `remaining_sec`, `artist`, `title`, `category`) via `stdin`, and parses JSON responses on `stdout`.
- **Text-to-Speech (TTS) DJ Announcements (`announcements.json`):**
  - Independent `Pre` and `Post` announcement intervals (e.g., pre-announce every 3rd song, back-announce every 5th song with a full list of `%recent_tracks%`).
  - Supports `Random` or `Sequential` template rotation and `Overlay` (auto-ducking music volume) or `Separate` playback styles.
  - Works out of the box with built-in OS speech engines (Windows SAPI5 / RHVoice, Linux `RHVoice-test` / `espeak-ng`, macOS `say`) or any custom CLI tool such as Balabolka (`balcon.exe`).
- **Play History, Top Tracks & CSV Reporting:**
  - Switch between **Play History** and **Top Played Tracks** from the top toolbar, filter by date range, category and limit (`25` to `500`).
  - One-click **Export .csv** downloads filtered play logs or top-track reports with the selected category and date range automatically embedded in the filename (ideal for music licensing and ASCAP/BMI reporting).
- **Portable Backup & Transfer:**
  - One-click JSON export/import in the Web UI transfers all Station Settings, Equalizer curves, DJ Announcements, Categories, Rotations, Scheduled Events, and Cartwalls cleanly across machines or operating systems.

---

## Prerequisites

- **Go 1.21+** (only required to build from source)
- **FFmpeg / FFprobe (`ffmpeg` & `ffprobe`)** installed and available on your system `PATH` (used for track duration probing, audio decoding, silence trimming, EQ filtering, TTS overlay mixing, and MP3 stream encoding)
- **MPV (`mpv`)** *(Optional)* — can be installed and selected in **Settings** as an alternative live-IPC audio playback backend
- **Windows Audio Note:** Windows defaults to automatically lowering application volume when multiple audio or speech streams play simultaneously. To prevent Windows Volume Mixer from ducking `goradio.exe` or `mpv.exe` during DJ voiceovers or announcements, open **`mmsys.cpl`** (`Win + R` -> `mmsys.cpl`), go to the **Communications** tab, select **Do nothing**, and click **Apply**.

---

## Quick Start

### 1. Build the Executable

```bash
# Linux / macOS
go build -o goradio .

# Windows
go build -o goradio.exe .
```

### 2. Scan Your Music Library

You can scan folders directly from the **Tracks** tab in the Web UI (using the built-in folder browser), or via the command line:

```bash
./goradio -scan "/path/to/Music" -category "Normal"
```

- Omit `-category` to auto-assign categories based on immediate subfolder names.
- Add `-clean` to remove database entries for files that no longer exist on disk.

### 3. Start On-Air Playback & Web UI

```bash
./goradio
```

Open your browser to **`http://localhost:8080`** (or the port configured in `config.json`).

---

## Live Streaming & Icecast / Shoutcast

GoRadio can broadcast directly to listeners on your local network or internet while simultaneously pushing your feed to an external Icecast or Shoutcast server:

1. Open the **Settings** tab in the Web UI and ensure **Audio Engine** is set to **FFmpeg (Built-in PCM - Recommended)**.
2. Under **Live Streaming & Icecast / Shoutcast Output**, check **Enable Live Streaming**, choose your MP3 bitrate (`128 kbps` default), enter your **Station Name** and **Genre**, and click **Save All Settings**.
3. Open **`http://<goradio-ip>:8080/stream.mp3`** in VLC, a web browser, or any internet radio player (or click **Listen Live** on the **Live & Priority Queue** tab).
4. *(Optional)* Check **Push to External Icecast / Shoutcast Server**, enter your server host (e.g., `127.0.0.1`), port (`8000`), mountpoint (`/stream.mp3`), source user (`source`), and source password, then click **Save All Settings** in the top Settings toolbar.
5. *(Optional)* For headless Linux servers, Docker containers, or Raspberry Pis with no physical audio hardware, set **Audio Device** to **None / Headless (Stream Only)** in **Settings**, save, and click **Restart Server**.

---

## Command-Line Flags

| Flag | Description |
| :--- | :--- |
| `-play` | Force Auto-Play ON at launch (overrides `auto_play: false` in `config.json`) |
| `-scan <dir>` | Scan `<dir>` for audio files (`.mp3`, `.flac`, `.wav`, `.ogg`, `.m4a`) and exit |
| `-category <name>` | Assign scanned tracks to `<name>` (optional; defaults to subfolder name) |
| `-clean` | Remove missing/deleted files from `radio.db` before scanning |
| `-devices` | List available audio output device names for `config.json` and exit |
| `-delete` | Reset `radio.db` before running |

---

## Configuration Files

GoRadio automatically generates its configuration files on first launch (see `config.example.json` and `announcements.example.json` for reference), and all settings can also be edited directly from the **Settings** and **Equalizer** tabs in the Web UI:

- **`config.json`**: Stores database path, audio engine (`ffmpeg` or `mpv`), audio output device (`""` for OS default, `"none"` for headless stream-only), crossfade duration, process_priority ("normal", "above_normal", or "high"), web port, auto-play behavior, multi-artist repeat splitting, master volume, output gain boost (`output_gain_db`), 10-band equalizer state (`eq_enabled`, `eq_bands`), `SayTime` folder path, TTS executable/arguments/voice, silence trimming thresholds, and live streaming / Icecast settings (`stream_enabled`, `stream_bitrate`, `stream_name`, `stream_genre`, `icecast_enabled`, `icecast_host`, `icecast_port`, `icecast_mount`, `icecast_user`, `icecast_password`).
- **`cartwall.json`**: Stores named multi-page Cartwall configurations, pad labels, custom colors, action types/parameters, and audio loop settings.
- **`announcements.json`**: Stores DJ voice announcement templates, `Pre`/`Post` frequencies, category filters, and ducking volume.

### Supported Announcement Tokens

- `%artist%` — Current track artist
- `%title%` (or `%track%`) — Current track title
- `%category%` — Current track category
- `%recent_tracks%` — Comma-separated list of the last *N* tracks played (for multi-song post-announcements)

---

## Backup & Transfer

To back up your setup or migrate to another machine (including cross-OS moves such as Windows to Linux/Raspberry Pi):

1. Open the **Settings** tab and click **Export (.json)** in the top Settings toolbar to download a portable `goradio-backup.json` bundle containing your `config.json` (including EQ curves and streaming settings), `announcements.json`, Categories, Rotations (including Custom SQL rules), Scheduled Events, and Cartwalls.
2. On the destination machine, scan your music folders into the local `radio.db`, open **Settings**, and click **Import (.json)** in the top Settings toolbar. Category IDs are mapped automatically by name so all rotation steps and events link cleanly to the destination library.

---

## Time Announcement (`SayTime`) Naming Convention

Place your hourly and minute audio files in `./SayTime` (or configure a custom folder in **Settings**):

- **On the hour (`MM == 00`):** `HRS00_O.mp3` through `HRS23_O.mp3`
- **Off the hour (`MM == 01..59`):** Plays `HRS00.mp3`–`HRS23.mp3` followed by `MIN01.mp3`–`MIN59.mp3`

---

## External Event Script JSON Contract

When a scheduled event executes an external PowerShell or Bash script (including optional CLI arguments such as `GetWeather.ps1 -Mode prepare`), GoRadio pipes the live playback state (`is_playing`, `remaining_sec`, `artist`, `title`, `category`) to the script's `stdin`, and parses any JSON printed to `stdout`:

```json
{
  "switch_rotation": "Daytime",
  "announcements": true,
  "output_gain_db": 12,
  "toggle_events": [
    { "name": "Hourly say time", "enabled": true }
  ],
  "update_separation": {
    "rotation_name": "Daytime",
    "category_name": "Normal",
    "artist_repeat_min": 60,
    "title_repeat_min": 120,
    "track_repeat_min": 1440
  },
  "silence": {
    "trim_start": true,
    "trim_end": true,
    "threshold_db": -50
  },
  "action": "top",
  "tracks": [
    { "category": "Jingles" }
  ]
}
```

---

### Example: Top-of-the-Hour News & Weather Workflow

To prevent network delays or TTS rendering from stalling playback at the top of the hour, split external audio scripts into a **prepare** step (`:45`) and an instant **queue** step (`:00`):

| Event Time | Hours | Script / Arguments | Purpose |
| :--- | :--- | :--- | :--- |
| **`:45`** | Even Hours | `GetNprNews.example.ps1 -Mode prepare` | Downloads and loudness-normalizes the latest NPR hourly newscast ahead of time |
| **`:45`** | Every Hour | `GetWeather-NOAA.example.ps1 -Mode prepare` *(or Open-Meteo)* | Fetches current conditions/forecast and renders `goradio_weather_ready.wav` |
| **`:00`** | Odd Hours | `Invoke-TopOfTheHour.example.ps1 -IncludeNews` | Queues `Jingle` → `News` → `Jingle` → `Weather` → `Jingle` (skips if >15 min remain on current track; plays offline fallback if stale) |
| **`:00`** | Even Hours | `Invoke-TopOfTheHour.example.ps1` | Queues `Jingle` → `Weather` → `Jingle` |

---

## Building from Source

GoRadio is written in pure Go and can be cross-compiled for Windows, Linux, and macOS from any platform without external C dependencies (`CGO_ENABLED=0`). All commands below include `-ldflags="-s -w"` to strip debug symbols and minimize binary size—ideal for space-constrained devices like the Raspberry Pi.

### Running Unit Tests

To verify queue reordering, event schedule evaluation, multi-action sequences, rotation step ordering, and backup export/import round-trips using an isolated in-memory SQLite database:

```bash
go test -v ./...
```

### Windows (PowerShell)
Using PowerShell subshells (`& { ... }`) ensures environment variables do not persist in your terminal session after building:

| Target OS | Architecture | Command |
| :--- | :--- | :--- |
| **Windows** | 64-bit (`amd64`) | `& { $env:GOOS="windows"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -ldflags="-s -w" -o goradio-windows-amd64.exe }` |
| **Linux** | 64-bit (`amd64`) | `& { $env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -ldflags="-s -w" -o goradio-linux-amd64 }` |
| **Linux (Raspberry Pi 3/4/5, Zero 2 W)** | 64-bit (`arm64`) | `& { $env:GOOS="linux"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"; go build -ldflags="-s -w" -o goradio-linux-arm64 }` |
| **Linux (Raspberry Pi 2, 32-bit OS)** | 32-bit (`armv7`) | `& { $env:GOOS="linux"; $env:GOARCH="arm"; $env:GOARM="7"; $env:CGO_ENABLED="0"; go build -ldflags="-s -w" -o goradio-linux-armv7 }` |
| **macOS (Apple Silicon)** | M1–M4 (`arm64`) | `& { $env:GOOS="darwin"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"; go build -ldflags="-s -w" -o goradio-macos-arm64 }` |
| **macOS (Intel)** | 64-bit (`amd64`) | `& { $env:GOOS="darwin"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -ldflags="-s -w" -o goradio-macos-amd64 }` |

### Linux / macOS (Bash / Zsh)

| Target OS | Architecture | Command |
| :--- | :--- | :--- |
| **Windows** | 64-bit (`amd64`) | `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o goradio-windows-amd64.exe` |
| **Linux** | 64-bit (`amd64`) | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o goradio-linux-amd64` |
| **Linux (Raspberry Pi 3/4/5, Zero 2 W)** | 64-bit (`arm64`) | `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o goradio-linux-arm64` |
| **Linux (Raspberry Pi 2, 32-bit OS)** | 32-bit (`armv7`) | `GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 go build -ldflags="-s -w" -o goradio-linux-armv7` |
| **macOS (Apple Silicon)** | M1–M4 (`arm64`) | `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -ldflags="-s -w" -o goradio-macos-arm64` |
| **macOS (Intel)** | 64-bit (`amd64`) | `GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-s -w" -o goradio-macos-amd64` |

> **Note for macOS Users:** Because cross-compiled binaries are not signed with an Apple Developer certificate, macOS Gatekeeper may block the app on first launch. To allow execution, run:
> ```bash
> chmod +x goradio-macos-*
> xattr -d com.apple.quarantine goradio-macos-*
> ```
> **For the very oldest ARMv6 Raspberry Pi models:** Such as the original Raspberry Pi 1 or original Pi Zero, swap `GOARM="7"` for `GOARM="6"`.

---

## Running as a Background Service

### Windows (Option A: Task Scheduler — Recommended for Audio & SAPI5 Voices)

Because Windows isolates Session 0 services from desktop sound cards and certain 32-bit SAPI5 voices, running GoRadio under your user account at logon via Task Scheduler gives the best audio and TTS compatibility without leaving a console window visible:

1. Open **Task Scheduler** -> **Create Task...**
2. **General tab:** Name it `GoRadio`, select **Run only when user is logged on**, and check **Hidden**.
3. **Triggers tab:** Click **New...** -> **Begin the task: At log on**.
4. **Actions tab:** Click **New...** -> **Action: Start a program**:
   - **Program/script:** `C:\Path\To\GoRadio\goradio.exe`
   - **Add arguments:** `-play`
   - **Start in:** `C:\Path\To\GoRadio` *(Important: ensures `config.json`, `radio.db`, and `SayTime` load from the correct folder)*
5. **Settings tab:** Uncheck **Stop the task if it runs longer than 3 days** and check **If the task fails, restart every 1 minute**.

### Windows (Option B: NSSM Windows Service)

If using a virtual audio driver (like VB-Cable) that works in Session 0:

    nssm install GoRadio "C:\Path\To\GoRadio\goradio.exe" "-play"
    nssm set GoRadio AppDirectory "C:\Path\To\GoRadio"
    nssm start GoRadio

### Linux (`systemd`)

Create `/etc/systemd/system/goradio.service` (replace `youruser` and `/opt/goradio` with your actual user and directory):

    [Unit]
    Description=GoRadio Broadcast Automation
    After=network.target sound.target

    [Service]
    Type=simple
    User=youruser
    WorkingDirectory=/opt/goradio
    ExecStart=/opt/goradio/goradio -play
    Restart=always
    RestartSec=3
    KillSignal=SIGINT
    LimitNICE=-10

    [Install]
    WantedBy=multi-user.target

Enable and start the service:

    sudo systemctl daemon-reload
    sudo systemctl enable --now goradio

*(Using `KillSignal=SIGINT` ensures `sudo systemctl stop goradio` triggers GoRadio's graceful shutdown handler to stop active audio playback and checkpoint SQLite cleanly.)*

---

## Restart & Graceful Shutdown

- **Web UI Restart:** Click **Restart Server** in the top-right corner of the **Settings** tab (highlighted automatically whenever **Audio Device** or **Web Port** changes) to cleanly close the database, release the port, and relaunch GoRadio.
- **Terminal Shutdown:** Press `Ctrl+C` to immediately stop active audio playback, checkpoint SQLite WAL journals, and exit cleanly.
- **Web UI Shutdown:** Click **Shutdown Server** in the top-right corner of the **Settings** tab.

## License

This project is licensed under the [MIT License](LICENSE).
