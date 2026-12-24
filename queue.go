package main

import (
	"fmt"
    "math"
	"os"
    "os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type QueueItem struct {
	TrackID     int     `json:"track_id"`
	FilePath    string  `json:"file_path"`
	Artist      string  `json:"artist"`
	Title       string  `json:"title"`
	Category    string  `json:"category"`
	DurationSec float64 `json:"duration_sec,omitempty"`
	StartSec    float64 `json:"start_sec,omitempty"`
	EndSec      float64 `json:"end_sec,omitempty"`
	Loop        bool    `json:"loop,omitempty"`
}

type NowPlayingState struct {
	IsPlaying    bool      `json:"is_playing"`
	IsPaused     bool      `json:"is_paused"`
	TrackID      int       `json:"track_id"`
	FilePath     string    `json:"file_path"`
	Artist       string    `json:"artist"`
	Title        string    `json:"title"`
	Category     string    `json:"category"`
	DurationSec  float64   `json:"duration_sec"`
	StartSec     float64   `json:"start_sec,omitempty"`
	ElapsedSec   float64   `json:"elapsed_sec"`
	RemainingSec float64   `json:"remaining_sec"`
	SeekOffset   float64   `json:"-"`
	StartedAt    time.Time `json:"-"`
	Volume       int       `json:"volume"`
}

type PlayerEngine struct {
	mu            sync.Mutex
	priorityQueue []QueueItem
	current       NowPlayingState
	backend       AudioBackend
	fadingBackend AudioBackend
	paused        bool
	skipRequested bool
	volume        int
	duckVol       int // >= 0 when temporarily ducked (0 = mute); -1 = normal master volume
}

func (p *PlayerEngine) stopAllBackendsLocked() {
	if p.backend != nil {
		p.backend.Stop()
	}
	if p.fadingBackend != nil {
		p.fadingBackend.Stop()
	}
}

func (p *PlayerEngine) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paused = true
	p.current.IsPlaying = false
	if p.backend != nil {
		p.stopAllBackendsLocked()
	}
}

func (p *PlayerEngine) Pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.current.IsPlaying || p.paused {
		return
	}
	p.current.SeekOffset += time.Since(p.current.StartedAt).Seconds()
	p.paused = true
	if p.backend != nil {
		p.stopAllBackendsLocked()
	}
}

func (p *PlayerEngine) Resume() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paused = false
}

func (p *PlayerEngine) IsPaused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

func (p *PlayerEngine) Skip() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.paused = false
	p.skipRequested = true
	if p.backend != nil {
		p.stopAllBackendsLocked()
	}
}

func (p *PlayerEngine) PlayClips(items []QueueItem, deviceName string, vol int) {
	if len(items) == 0 {
		return
	}
	appCfg := loadConfig("config.json")
	thresh := appCfg.SilenceThresholdDB
	if thresh >= 0 {
		thresh = -50
	}

	if appCfg.PlayerBackend != "mpv" {
		var args []string
		args = append(args, "-v", "quiet")
		var filterParts []string
		var concatInputs strings.Builder

		for i, item := range items {
			args = append(args, "-i", item.FilePath)
			f := fmt.Sprintf("[%d:a]aresample=44100,aformat=channel_layouts=stereo,asetpts=PTS-STARTPTS", i)
			if appCfg.TrimStartSilence {
				f += fmt.Sprintf(",silenceremove=start_periods=1:start_duration=0.05:start_threshold=%ddB", thresh)
			}
			f += fmt.Sprintf("[a%d]", i)
			filterParts = append(filterParts, f)
			fmt.Fprintf(&concatInputs, "[a%d]", i)
		}

		concatStep := fmt.Sprintf("%sconcat=n=%d:v=0:a=1", concatInputs.String(), len(items))
		if appCfg.OutputGainDB > 0 {
			gainLin := math.Pow(10, appCfg.OutputGainDB/20.0)
			concatStep += fmt.Sprintf(",volume=%.4f:eval=once,alimiter=limit=0.95", gainLin)
		}
		concatStep += "[outa]"
		filterParts = append(filterParts, concatStep)

		args = append(args,
			"-filter_complex", strings.Join(filterParts, ";"),
			"-map", "[outa]",
			"-f", "s16le", "-ar", "44100", "-ac", "2", "pipe:1",
		)

		cmd := exec.Command("ffmpeg", args...)
		inheritParentPriority(cmd)
		stdout, err := cmd.StdoutPipe()
		if err == nil {
			if err := cmd.Start(); err == nil {
				if strings.EqualFold(deviceName, "none") || strings.EqualFold(deviceName, "null") {
					globalStreamer.PlayVoiceStream(stdout, func() int { return vol })
				} else {
					_ = playPCMStreamBus(stdout, deviceName, func() int { return vol }, func() bool { return false }, 1)
				}
				_ = cmd.Wait()
				return
			}
		}
	}

	// MPV fallback
	b := newAudioBackend(appCfg.PlayerBackend)
	for _, item := range items {
		silenceAF := ""
		if appCfg.TrimStartSilence {
			silenceAF = fmt.Sprintf("silenceremove=start_periods=1:start_duration=0.05:start_threshold=%ddB", thresh)
		}
		_ = b.Play(item.FilePath, 0, 0, silenceAF, appCfg.OutputGainDB, "", 0, 100, deviceName, func() int { return vol })
	}
}

func (p *PlayerEngine) GetVolume() int {
	return p.GetEffectiveVolume()
}

func (p *PlayerEngine) GetMasterVolume() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.volume
}

func (p *PlayerEngine) GetEffectiveVolume() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.duckVol >= 0 && p.duckVol < p.volume {
		return p.duckVol
	}
	return p.volume
}

// SetDuckVolume temporarily lowers playback volume (>= 0) without overwriting master volume.
// Pass -1 to restore normal master volume.
func (p *PlayerEngine) SetDuckVolume(vol int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.duckVol = vol
}

func (p *PlayerEngine) SetVolume(vol int) {
	if vol < 0 {
		vol = 0
	}
	if vol > 100 {
		vol = 100
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = vol
	p.current.Volume = vol
}

func (p *PlayerEngine) GetState() NowPlayingState {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := p.current
	state.IsPaused = p.paused
	state.Volume = p.volume

	if state.IsPlaying && state.DurationSec > 0 {
		if p.paused {
			state.ElapsedSec = state.SeekOffset - state.StartSec
		} else {
			state.ElapsedSec = (state.SeekOffset - state.StartSec) + time.Since(state.StartedAt).Seconds()
		}
		if state.ElapsedSec < 0 {
			state.ElapsedSec = 0
		}
		state.RemainingSec = state.DurationSec - state.ElapsedSec
		if state.RemainingSec < 0 {
			state.RemainingSec = 0
		}
	}
	return state
}

func (p *PlayerEngine) InsertTop(items []QueueItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.priorityQueue = append(items, p.priorityQueue...)
}

func (p *PlayerEngine) AppendQueue(items []QueueItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.priorityQueue = append(p.priorityQueue, items...)
}

func (p *PlayerEngine) ClearQueue() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.priorityQueue = nil
}

func (p *PlayerEngine) MoveQueueItem(idx, delta int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	target := idx + delta
	if idx < 0 || idx >= len(p.priorityQueue) || target < 0 || target >= len(p.priorityQueue) || idx == target {
		return
	}
	item := p.priorityQueue[idx]
	// Remove from old position
	without := append([]QueueItem{}, p.priorityQueue[:idx]...)
	without = append(without, p.priorityQueue[idx+1:]...)
	// Insert at new position
	res := make([]QueueItem, 0, len(p.priorityQueue))
	res = append(res, without[:target]...)
	res = append(res, item)
	res = append(res, without[target:]...)
	p.priorityQueue = res
}

func (p *PlayerEngine) RemoveQueueItem(idx int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if idx < 0 || idx >= len(p.priorityQueue) {
		return
	}
	p.priorityQueue = append(p.priorityQueue[:idx], p.priorityQueue[idx+1:]...)
}

func (p *PlayerEngine) GetQueue() []QueueItem {
	p.mu.Lock()
	defer p.mu.Unlock()
	copied := make([]QueueItem, len(p.priorityQueue))
	copy(copied, p.priorityQueue)
	return copied
}

func (p *PlayerEngine) PopNext() (QueueItem, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.priorityQueue) == 0 {
		return QueueItem{}, false
	}
	next := p.priorityQueue[0]
	p.priorityQueue = p.priorityQueue[1:]
	return next, true
}

// PlayStandaloneFile plays a local audio file on the main deck (no overlay),
// working identically across both FFmpeg and MPV backends.
// mode:
//   - "now" / "immediate" -> inserts at top of priority queue and skips current track immediately
//   - "top" / "next"      -> inserts at top of priority queue (plays right after current track)
//   - "queue" / "append"  -> appends to the end of the priority queue
func (p *PlayerEngine) PlayStandaloneFile(filePath string, mode string) error {
	return p.PlayStandaloneCueFile(filePath, mode, 0, 0, false)
}

func (p *PlayerEngine) PlayStandaloneCueFile(filePath string, mode string, startSec, endSec float64, loop bool) error {
	trimmed := strings.TrimSpace(filePath)
	if trimmed == "" {
		return fmt.Errorf("audio file path is empty")
	}
	cleanPath := filepath.Clean(trimmed)
	if _, err := os.Stat(cleanPath); err != nil {
		return fmt.Errorf("audio file not found (%s): %w", cleanPath, err)
	}
	if startSec < 0 {
		startSec = 0
	}
	if endSec > 0 && endSec <= startSec {
		return fmt.Errorf("end cue (%.2fs) must be greater than start cue (%.2fs)", endSec, startSec)
	}

	title := strings.TrimSuffix(filepath.Base(cleanPath), filepath.Ext(cleanPath))
	item := QueueItem{
		TrackID:  0,
		FilePath: cleanPath,
		Artist:   "Audio File",
		Title:    title,
		Category: "Audio File",
		StartSec: startSec,
		EndSec:   endSec,
		Loop:     loop,
	}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "now", "immediate":
		p.InsertTop([]QueueItem{item})
		p.Skip()
	case "queue", "append":
		p.AppendQueue([]QueueItem{item})
	default:
		p.InsertTop([]QueueItem{item})
	}
	return nil
}

func (p *PlayerEngine) HasQueuedItems() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.priorityQueue) > 0
}

func isStreamURL(path string) bool {
	p := strings.ToLower(strings.TrimSpace(path))
	return strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://")
}

func isLineInURI(path string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(path)), "linein://")
}

func parseLineInDevice(uri string) string {
	dev := strings.TrimSpace(uri)
	if len(dev) >= 9 && strings.EqualFold(dev[:9], "linein://") {
		dev = strings.TrimSpace(dev[9:])
	}
	if dev == "" {
		return "default"
	}
	return dev
}

// PlayLineIn switches the main deck to a live Microphone / Line-In source for durationSec seconds.
func (p *PlayerEngine) PlayLineIn(device string, title string, durationSec float64, mode string) error {
	dev := strings.TrimSpace(device)
	if dev == "" {
		dev = "default"
	}
	if durationSec <= 0 {
		durationSec = 300 // default 5 minutes
	}
	if strings.TrimSpace(title) == "" {
		title = "Line-In (" + dev + ")"
	}

	item := QueueItem{
		TrackID:     0,
		FilePath:    "linein://" + dev,
		Artist:      "Live Input",
		Title:       title,
		Category:    "Line-In",
		DurationSec: durationSec,
	}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "queue", "append":
		p.AppendQueue([]QueueItem{item})
	case "next", "top":
		p.InsertTop([]QueueItem{item})
	default: // "now" / immediate
		p.InsertTop([]QueueItem{item})
		p.Skip()
	}
	return nil
}

// PlayStreamURL plays an HTTP(S) audio stream on the main deck across FFmpeg or MPV.
// durationSec: max playback length in seconds (<= 0 defaults to 3600s / 1 hour so it doesn't block forever).
// mode: "now" (interrupt current track), "next" (top of queue), or "queue" (append).
func (p *PlayerEngine) PlayStreamURL(rawURL string, title string, durationSec float64, mode string) error {
	cleanURL := strings.TrimSpace(rawURL)
	if !isStreamURL(cleanURL) {
		return fmt.Errorf("invalid stream URL (must start with http:// or https://): %s", cleanURL)
	}
	if durationSec <= 0 {
		durationSec = 3600 // default 1 hour max cutoff for live streams
	}
	if strings.TrimSpace(title) == "" {
		title = cleanURL
	}

	item := QueueItem{
		TrackID:     0,
		FilePath:    cleanURL,
		Artist:      "Live Stream",
		Title:       title,
		Category:    "Stream",
		DurationSec: durationSec,
	}

	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "now", "immediate":
		p.InsertTop([]QueueItem{item})
		p.Skip()
	case "queue", "append":
		p.AppendQueue([]QueueItem{item})
	default:
		p.InsertTop([]QueueItem{item})
	}
	return nil
}
