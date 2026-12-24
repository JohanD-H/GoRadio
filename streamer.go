package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type StreamBroadcaster struct {
	mu               sync.RWMutex
	listeners        map[chan []byte]struct{}
	mixMu            sync.Mutex
	musicBuf         []int16 // Bus 1: Main playback / music
	voiceBuf         []int16 // Bus 2: Overlays (SayTime, DJ announcements, Cartwall)
	voiceActiveUntil time.Time
	musicLastFed     time.Time
	prebuf           [][]byte
	prebufBytes      int
	running          bool
	icecastConnected bool
    voicePrimed      bool
	stopCh           chan struct{}
	currentSong      string
	voiceReader      io.Reader
	voiceVolFn       func() int
	voiceDoneCh      chan struct{}

}

var globalStreamer = &StreamBroadcaster{
	listeners: make(map[chan []byte]struct{}),
}

type StreamStats struct {
    StreamEnabled    bool   `json:"stream_enabled"`
    IcecastEnabled   bool   `json:"icecast_enabled"`
    IcecastConnected bool   `json:"icecast_connected"`
    ListenerCount    int    `json:"listener_count"`
    StreamURL        string `json:"stream_url"`
}

func playPCMHeadless(r io.Reader, getVol func() int, isStopped func() bool) error {
	return playPCMHeadlessBus(r, getVol, isStopped, 0)
}

func playPCMHeadlessBus(r io.Reader, getVol func() int, isStopped func() bool, bus int) error {
	const bytesPerSec = 44100 * 4
	buf := make([]byte, 3528) // 20ms per chunk
	startTime := time.Now()
	var totalBytes int64

	for {
		if isStopped() {
			return nil
		}
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			scalePCM16(buf[:n], getVol())
			globalStreamer.FeedBusPCM(bus, buf[:n])

			totalBytes += int64(n)
			expected := time.Duration(float64(totalBytes) / float64(bytesPerSec) * float64(time.Second))
			for !isStopped() {
				rem := expected - time.Since(startTime)
				if rem <= 2*time.Millisecond {
					break
				}
				if rem > 10*time.Millisecond {
					time.Sleep(5 * time.Millisecond)
				} else {
					time.Sleep(1 * time.Millisecond)
				}
			}
		}
		if err != nil {
			return nil
		}
	}
}


// FeedBusPCM appends 44.1kHz stereo s16le PCM to either bus 0 (main music) or bus 1 (voice/overlay).
func (sb *StreamBroadcaster) FeedBusPCM(bus int, pcm []byte) {
	sb.mu.RLock()
	active := sb.running
	sb.mu.RUnlock()
	if !active || len(pcm) < 2 {
		return
	}

	samples := len(pcm) / 2
	sb.mixMu.Lock()
	defer sb.mixMu.Unlock()

	if bus == 1 {
		const maxVoiceSamples = 1323000 // ~15s cap so full SayTime / voice overlays buffer cleanly
		if len(sb.voiceBuf) > maxVoiceSamples {
			sb.voiceBuf = sb.voiceBuf[len(sb.voiceBuf)-maxVoiceSamples:]
		}
		for i := 0; i < samples; i++ {
			sb.voiceBuf = append(sb.voiceBuf, int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2])))
		}
	} else {
		const maxMusicSamples = 88200 // ~1s cap for live music bus
		if len(sb.musicBuf) > maxMusicSamples {
			sb.musicBuf = sb.musicBuf[len(sb.musicBuf)-maxMusicSamples:]
		}
		for i := 0; i < samples; i++ {
			sb.musicBuf = append(sb.musicBuf, int16(binary.LittleEndian.Uint16(pcm[i*2:i*2+2])))
		}
	}
}


// FeedPCM defaults to Bus 0 (main program)
func (sb *StreamBroadcaster) FeedPCM(pcm []byte) {
    sb.FeedBusPCM(0, pcm)
}

func (sb *StreamBroadcaster) Stats(host string) StreamStats {
    cfg := loadConfig("config.json")
    sb.mu.RLock()
    total := len(sb.listeners)
    icConn := sb.icecastConnected
    sb.mu.RUnlock()

    // Subtract 1 if the external Icecast source goroutine is currently subscribed
    httpListeners := total
    if icConn && httpListeners > 0 {
        httpListeners--
    }
    if host == "" {
        port := cfg.WebPort
        if port <= 0 {
            port = 8080
        }
        host = fmt.Sprintf("localhost:%d", port)
    }
    return StreamStats{
        StreamEnabled:    cfg.StreamEnabled,
        IcecastEnabled:   cfg.IcecastEnabled,
        IcecastConnected: icConn,
        ListenerCount:    httpListeners,
        StreamURL:        fmt.Sprintf("http://%s/stream.mp3", host),
    }
}

// PlayVoiceStream feeds an io.Reader (such as SayTime FFmpeg stdout) directly into the master mixer clock
// with zero secondary sleep loops or buffer drift, blocking until EOF.
func (sb *StreamBroadcaster) PlayVoiceStream(r io.Reader, getVol func() int) {
	sb.mu.RLock()
	active := sb.running
	sb.mu.RUnlock()
	if !active {
		_, _ = io.Copy(io.Discard, r)
		return
	}

	done := make(chan struct{})
	sb.mixMu.Lock()
	// Close any previous voice stream if still open
	if sb.voiceDoneCh != nil {
		select {
		case <-sb.voiceDoneCh:
		default:
			close(sb.voiceDoneCh)
		}
	}
	sb.voiceReader = r
	sb.voiceVolFn = getVol
	sb.voiceDoneCh = done
	sb.mixMu.Unlock()

	<-done
}

// buildICYMetadataFrame formats "StreamTitle='Artist - Title';" into a 16-byte-aligned ICY metadata block.
func buildICYMetadataFrame(song string) []byte {
	clean := strings.ReplaceAll(song, "'", " ")
	clean = strings.ReplaceAll(clean, "\r", " ")
	clean = strings.ReplaceAll(clean, "\n", " ")
	raw := fmt.Sprintf("StreamTitle='%s';", clean)
	if len(raw) > 255*16 {
		raw = raw[:255*16]
	}
	blocks := (len(raw) + 15) / 16
	if blocks == 0 {
		return []byte{0}
	}
	frame := make([]byte, 1+blocks*16)
	frame[0] = byte(blocks)
	copy(frame[1:], raw)
	return frame
}

func (sb *StreamBroadcaster) drainAvailable(maxBytes int, padSilenceBytes int) []byte {
	sb.mixMu.Lock()
	mAvail := len(sb.musicBuf)
	vBufAvail := len(sb.voiceBuf)
	hasVoiceReader := sb.voiceReader != nil

	// Determine target sample count to drain this tick
	take := maxBytes / 2
	if mAvail > 0 {
		if mAvail < take {
			take = mAvail
		}
	} else if hasVoiceReader {
		// Standalone voiceReader (headless mode with no music playing)
	} else if vBufAvail > 0 {
		if vBufAvail < take {
			take = vBufAvail
		}
	} else {
		sb.mixMu.Unlock()
		if padSilenceBytes > 0 {
			return make([]byte, padSilenceBytes)
		}
		return nil
	}

	// 1. If headless voiceReader is active, pull exact matching sample count in lockstep
	var voiceBytes []byte
	if hasVoiceReader && take > 0 {
		buf := make([]byte, take*2)
		n, err := io.ReadFull(sb.voiceReader, buf)
		if n > 0 {
			vol := 100
			if sb.voiceVolFn != nil {
				vol = sb.voiceVolFn()
			}
			scalePCM16(buf[:n], vol)
			voiceBytes = buf[:n]
		}
		if err != nil {
			sb.voiceReader = nil
			sb.voiceVolFn = nil
			if sb.voiceDoneCh != nil {
				close(sb.voiceDoneCh)
				sb.voiceDoneCh = nil
			}
		}
	}

	vReaderSamples := len(voiceBytes) / 2
	outSamples := take
	if mAvail == 0 && hasVoiceReader {
		outSamples = vReaderSamples
	}
	if outSamples <= 0 {
		sb.mixMu.Unlock()
		return nil
	}

	out := make([]byte, outSamples*2)
	for i := 0; i < outSamples; i++ {
		var sum int32
		if i < mAvail {
			sum += int32(sb.musicBuf[i])
		}
		if i < vReaderSamples {
			sum += int32(int16(binary.LittleEndian.Uint16(voiceBytes[i*2 : i*2+2])))
		} else if i < vBufAvail {
			sum += int32(sb.voiceBuf[i])
		}
		if sum > 32767 {
			sum = 32767
		} else if sum < -32768 {
			sum = -32768
		}
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(int16(sum)))
	}

	if mAvail > 0 {
		mTake := min(mAvail, outSamples)
		copy(sb.musicBuf, sb.musicBuf[mTake:])
		sb.musicBuf = sb.musicBuf[:mAvail-mTake]
	}
	if vBufAvail > 0 {
		vTake := min(vBufAvail, outSamples)
		copy(sb.voiceBuf, sb.voiceBuf[vTake:])
		sb.voiceBuf = sb.voiceBuf[:vBufAvail-vTake]
	}
	sb.mixMu.Unlock()
	return out
}

func (sb *StreamBroadcaster) StartOrReload(cfg AppConfig) {
	sb.Stop()
	if !cfg.StreamEnabled && !cfg.IcecastEnabled {
		return
	}

	bitrate := cfg.StreamBitrate
	if bitrate <= 0 {
		bitrate = 128
	}

	sb.mixMu.Lock()
    sb.musicBuf = nil;
    sb.voiceBuf = nil
	sb.mixMu.Unlock()

	sb.mu.Lock()
	sb.running = true
	sb.prebuf = nil
	sb.prebufBytes = 0
	sb.stopCh = make(chan struct{})
	stopCh := sb.stopCh
	sb.mu.Unlock()

	// 1. Single shared FFmpeg MP3 encoder driven by a steady 40ms master clock
	go func() {
		// 40ms at 44,100 Hz stereo 16-bit = 44100 * 4 * 0.04 = 7056 bytes (exact integer!)
		const tickInterval = 40 * time.Millisecond
		const chunkBytes = 7056

		for {
			select {
			case <-stopCh:
				return
			default:
			}

			cmd := exec.Command("ffmpeg",
				"-v", "quiet",
				"-f", "s16le", "-ar", "44100", "-ac", "2", "-i", "pipe:0",
				"-codec:a", "libmp3lame", "-b:a", fmt.Sprintf("%dk", bitrate),
				"-flush_packets", "1",
				"-f", "mp3", "pipe:1",
			)
            inheritParentPriority(cmd)
			stdin, err := cmd.StdinPipe()
			if err != nil {
				time.Sleep(2 * time.Second)
				continue
			}
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				time.Sleep(2 * time.Second)
				continue
			}
			if err := cmd.Start(); err != nil {
				fmt.Printf("[Stream Encoder] Failed to start ffmpeg: %v\n", err)
				time.Sleep(3 * time.Second)
				continue
			}

			encDone := make(chan struct{})
			// Wall-clock 10ms mixer: drains exact elapsed real-time samples so music & voice buses stay cushioned
			go func() {
				defer stdin.Close()
				ticker := time.NewTicker(10 * time.Millisecond)
				defer ticker.Stop()
				lastTick := time.Now()
				lastAudio := time.Now()
				for {
					select {
					case <-stopCh:
						return
					case <-encDone:
						return
					case now := <-ticker.C:
						elapsed := now.Sub(lastTick)
						lastTick = now
						if elapsed > 100*time.Millisecond {
							elapsed = 100 * time.Millisecond
						}
						// Exact bytes for elapsed wall-clock time at 44.1kHz stereo 16-bit (aligned to 4-byte stereo frame)
						wantBytes := (int(elapsed.Seconds()*44100) * 4)
						if wantBytes < 4 {
							continue
						}

						frame := sb.drainAvailable(wantBytes, 0)
						if len(frame) > 0 {
							lastAudio = now
							if _, err := stdin.Write(frame); err != nil {
								return
							}
						} else if now.Sub(lastAudio) >= 350*time.Millisecond {
							lastAudio = now
							if _, err := stdin.Write(make([]byte, 7056)); err != nil {
								return
							}
						}
					}
				}
			}()

			// Reader fans out encoded MP3 chunks to all HTTP & Icecast listeners
			buf := make([]byte, 4096)
			for {
				n, rErr := stdout.Read(buf)
				if n > 0 {
					chunk := make([]byte, n)
					copy(chunk, buf[:n])
					sb.broadcast(chunk)
				}
				if rErr != nil {
					break
				}
			}
			close(encDone)
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			_ = cmd.Wait()
		}
	}()

	// 2. External Icecast / Shoutcast source pusher (with automatic reconnect)
	if cfg.IcecastEnabled && strings.TrimSpace(cfg.IcecastHost) != "" {
		go sb.runIcecastSource(cfg, stopCh)
	}
}

func (sb *StreamBroadcaster) Stop() {
	sb.mu.Lock()
	if !sb.running {
		sb.mu.Unlock()
		return
	}
	sb.running = false
	close(sb.stopCh)
	sb.mu.Unlock()
}

func (sb *StreamBroadcaster) subscribe() (chan []byte, [][]byte) {
	ch := make(chan []byte, 64)
	sb.mu.Lock()
	sb.listeners[ch] = struct{}{}
	burst := make([][]byte, len(sb.prebuf))
	copy(burst, sb.prebuf)
	sb.mu.Unlock()
	return ch, burst
}

func (sb *StreamBroadcaster) unsubscribe(ch chan []byte) {
	sb.mu.Lock()
	delete(sb.listeners, ch)
	sb.mu.Unlock()
}

func (sb *StreamBroadcaster) broadcast(chunk []byte) {
	sb.mu.Lock()
	// Keep ~32KB (~2 seconds at 128kbps) burst buffer so new listeners start smoothly
	sb.prebuf = append(sb.prebuf, chunk)
	sb.prebufBytes += len(chunk)
	for sb.prebufBytes > 32768 && len(sb.prebuf) > 1 {
		sb.prebufBytes -= len(sb.prebuf[0])
		sb.prebuf = sb.prebuf[1:]
	}
	for ch := range sb.listeners {
		select {
		case ch <- chunk:
		default:
		}
	}
	sb.mu.Unlock()
}

// ServeHTTP streams /stream.mp3 directly to any browser, VLC, or smart speaker (with optional ICY metadata)
func (sb *StreamBroadcaster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	cfg := loadConfig("config.json")
	if !cfg.StreamEnabled {
		http.Error(w, "Built-in HTTP stream is disabled in Settings", http.StatusServiceUnavailable)
		return
	}
	name := cfg.StreamName
	if name == "" {
		name = "GoRadio Live"
	}
	br := cfg.StreamBitrate
	if br <= 0 {
		br = 128
	}

	const metaInt = 16000
	// Check header case-insensitively (some clients send "Icy-Metadata: 1" or "icy-metadata: 1")
	wantsICY := strings.TrimSpace(r.Header.Get("Icy-MetaData")) == "1"

	// Bypass Go's header canonicalization so VLC sees exact lowercase "icy-*" keys
	h := w.Header()
	h["Content-Type"] = []string{"audio/mpeg"}
	h["Cache-Control"] = []string{"no-cache, no-store"}
	h["Connection"] = []string{"close"}
	h["icy-name"] = []string{name}
	if cfg.StreamGenre != "" {
		h["icy-genre"] = []string{cfg.StreamGenre}
	}
	h["icy-br"] = []string{fmt.Sprintf("%d", br)}
	h["icy-pub"] = []string{"0"}
	if wantsICY {
		h["icy-metaint"] = []string{fmt.Sprintf("%d", metaInt)}
	}
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	ch, burst := sb.subscribe()

	// Format client IP cleanly (strip port)
	clientIP := r.RemoteAddr
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		clientIP = host
	}
	if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
		clientIP = strings.TrimSpace(strings.Split(fwd, ",")[0])
	}

	sb.mu.RLock()
	activeCount := len(sb.listeners)
	if sb.icecastConnected && activeCount > 0 {
		activeCount--
	}
	sb.mu.RUnlock()

	fmt.Printf("[%s] [Stream] Listener connected: %s (ICY=%v, active=%d)\n",
		time.Now().Format("15:04:05"), clientIP, wantsICY, activeCount)

	defer func() {
		sb.unsubscribe(ch)
		sb.mu.RLock()
		remCount := len(sb.listeners)
		if sb.icecastConnected && remCount > 0 {
			remCount--
		}
		sb.mu.RUnlock()
		fmt.Printf("[%s] [Stream] Listener disconnected: %s (active=%d)\n",
			time.Now().Format("15:04:05"), clientIP, remCount)
	}()

	bytesUntilMeta := metaInt
	lastSentSong := ""

	writeAudio := func(data []byte) error {
		if !wantsICY {
			_, err := w.Write(data)
			return err
		}
		for len(data) > 0 {
			if len(data) < bytesUntilMeta {
				if _, err := w.Write(data); err != nil {
					return err
				}
				bytesUntilMeta -= len(data)
				return nil
			}
			// Write exact remaining audio bytes up to the metaInt boundary
			if _, err := w.Write(data[:bytesUntilMeta]); err != nil {
				return err
			}
			data = data[bytesUntilMeta:]
			bytesUntilMeta = metaInt

			// Inject ICY metadata block (full title on change, single 0x00 byte otherwise)
			sb.mu.RLock()
			curSong := sb.currentSong
			sb.mu.RUnlock()

			var metaFrame []byte
			if curSong != lastSentSong {
				metaFrame = buildICYMetadataFrame(curSong)
				lastSentSong = curSong
			} else {
				metaFrame = []byte{0}
			}
			if _, err := w.Write(metaFrame); err != nil {
				return err
			}
		}
		return nil
	}

	// Flush initial burst buffer so VLC / mobile radio apps start immediately with metadata
	for _, b := range burst {
		if err := writeAudio(b); err != nil {
			return
		}
	}
	if flusher != nil {
		flusher.Flush()
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case chunk := <-ch:
			if err := writeAudio(chunk); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

// UpdateMetadata pushes live "Artist - Title" to external Icecast/Shoutcast servers
func (sb *StreamBroadcaster) UpdateMetadata(artist, title string) {
	song := strings.TrimSpace(title)
	if strings.TrimSpace(artist) != "" {
		song = strings.TrimSpace(artist) + " - " + song
	}
	sb.mu.Lock()
	sb.currentSong = song
	sb.mu.Unlock()

	cfg := loadConfig("config.json")
	if !cfg.IcecastEnabled || strings.TrimSpace(cfg.IcecastHost) == "" || song == "" {
		return
	}

	go func(c AppConfig, trackText string) {
		port := c.IcecastPort
		if port <= 0 {
			port = 8000
		}
		mount := c.IcecastMount
		if mount == "" {
			mount = "/stream.mp3"
		}
		if !strings.HasPrefix(mount, "/") {
			mount = "/" + mount
		}
		user := c.IcecastUser
		if user == "" {
			user = "source"
		}

		// Icecast2 standard /admin/metadata endpoint
		u := fmt.Sprintf("http://%s:%d/admin/metadata?mount=%s&mode=updinfo&song=%s",
			strings.TrimSpace(c.IcecastHost), port, url.QueryEscape(mount), url.QueryEscape(trackText))
		req, err := http.NewRequest(http.MethodGet, u, nil)
		if err != nil {
			return
		}
		req.SetBasicAuth(user, c.IcecastPassword)
		req.Header.Set("User-Agent", "GoRadio/1.0")
		client := &http.Client{Timeout: 4 * time.Second}
		if resp, err := client.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}(cfg, song)
}

func (sb *StreamBroadcaster) runIcecastSource(cfg AppConfig, stopCh <-chan struct{}) {
	port := cfg.IcecastPort
	if port <= 0 {
		port = 8000
	}
	mount := strings.TrimSpace(cfg.IcecastMount)
	if mount == "" {
		mount = "/stream.mp3"
	}
	if !strings.HasPrefix(mount, "/") {
		mount = "/" + mount
	}
	user := strings.TrimSpace(cfg.IcecastUser)
	if user == "" {
		user = "source"
	}
	name := cfg.StreamName
	if name == "" {
		name = "GoRadio Live"
	}
	br := cfg.StreamBitrate
	if br <= 0 {
		br = 128
	}

	addr := net.JoinHostPort(strings.TrimSpace(cfg.IcecastHost), fmt.Sprintf("%d", port))
	auth := base64.StdEncoding.EncodeToString([]byte(user + ":" + cfg.IcecastPassword))

	for {
		select {
		case <-stopCh:
			return
		default:
		}

		conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err != nil {
			fmt.Printf("[Icecast] Connect failed (%s): %v (retrying in 5s)\n", addr, err)
			select {
			case <-stopCh:
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}

		// Icecast 2.4+ HTTP/1.1 PUT source handshake (compatible with Icecast & Shoutcast v2)
		var hdr bytes.Buffer
		fmt.Fprintf(&hdr, "PUT %s HTTP/1.1\r\n", mount)
		fmt.Fprintf(&hdr, "Host: %s\r\n", addr)
		fmt.Fprintf(&hdr, "Authorization: Basic %s\r\n", auth)
		fmt.Fprintf(&hdr, "Content-Type: audio/mpeg\r\n")
		fmt.Fprintf(&hdr, "Ice-Public: 0\r\n")
		fmt.Fprintf(&hdr, "Ice-Name: %s\r\n", name)
		if cfg.StreamGenre != "" {
			fmt.Fprintf(&hdr, "Ice-Genre: %s\r\n", cfg.StreamGenre)
		}
		fmt.Fprintf(&hdr, "Ice-Audio-Info: bitrate=%d;samplerate=44100;channels=2\r\n", br)
		fmt.Fprintf(&hdr, "Expect: 100-continue\r\n\r\n")

		if _, err := conn.Write(hdr.Bytes()); err != nil {
			_ = conn.Close()
            sb.mu.Lock(); sb.icecastConnected = false; sb.mu.Unlock()
			time.Sleep(5 * time.Second)
			continue
		}

		// Read initial 100 Continue / 200 OK response line
		_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		respBuf := make([]byte, 512)
		n, err := conn.Read(respBuf)
		_ = conn.SetReadDeadline(time.Time{})
		if err != nil || (!strings.Contains(string(respBuf[:n]), "100") && !strings.Contains(string(respBuf[:n]), "200")) {
			fmt.Printf("[Icecast] Handshake rejected by %s: %s\n", addr, strings.TrimSpace(string(respBuf[:n])))
			_ = conn.Close()
            sb.mu.Lock(); sb.icecastConnected = false; sb.mu.Unlock()
			time.Sleep(5 * time.Second)
			continue
		}

		fmt.Printf("[Icecast] Connected and streaming to http://%s%s\n", addr, mount)
        sb.mu.Lock(); sb.icecastConnected = true; sb.mu.Unlock()
		sb.mu.RLock()
		cur := sb.currentSong
		sb.mu.RUnlock()
		if cur != "" {
			parts := strings.SplitN(cur, " - ", 2)
			if len(parts) == 2 {
				sb.UpdateMetadata(parts[0], parts[1])
			} else {
				sb.UpdateMetadata("", cur)
			}
		}

		ch, burst := sb.subscribe()
		for _, b := range burst {
			_, _ = conn.Write(b)
		}
		writeFailed := false
		for !writeFailed {
			select {
			case <-stopCh:
				sb.unsubscribe(ch)
				_ = conn.Close()
                sb.mu.Lock(); sb.icecastConnected = false; sb.mu.Unlock()
				return
			case chunk := <-ch:
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if _, err := conn.Write(chunk); err != nil {
					fmt.Printf("[Icecast] Stream disconnected: %v (reconnecting...)\n", err)
					writeFailed = true
				}
			}
		}
		sb.unsubscribe(ch)
		_ = conn.Close()
        sb.mu.Lock(); sb.icecastConnected = false; sb.mu.Unlock()
		time.Sleep(3 * time.Second)
	}
}

var _ = io.EOF
