package main

import (
	"fmt"
	"sync"
	"time"
)

type QueueItem struct {
	TrackID  int    `json:"track_id,omitempty"`
	FilePath string `json:"file_path"`
	Artist   string `json:"artist"`
	Title    string `json:"title"`
	Category string `json:"category"`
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
	ElapsedSec   float64   `json:"elapsed_sec"`
	RemainingSec float64   `json:"remaining_sec"`
	StartedAt    time.Time `json:"started_at"`
	SeekOffset   float64   `json:"-"`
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
	appCfg := loadConfig("config.json")
	thresh := appCfg.SilenceThresholdDB
	if thresh >= 0 {
		thresh = -50
	}

	b := newAudioBackend(appCfg.PlayerBackend)
	for _, item := range items {
		silenceAF := ""
		if appCfg.TrimStartSilence {
			silenceAF = fmt.Sprintf("silenceremove=start_periods=1:start_duration=0.05:start_threshold=%ddB", thresh)
		}
		_ = b.Play(item.FilePath, 0, silenceAF, appCfg.OutputGainDB, "", 0, 100, deviceName, func() int { return vol })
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
			state.ElapsedSec = state.SeekOffset
		} else {
			state.ElapsedSec = state.SeekOffset + time.Since(state.StartedAt).Seconds()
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
