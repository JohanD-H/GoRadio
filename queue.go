package main

import (
	"sync"
	"time"
    "os/exec"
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
	TrackID      int       `json:"track_id"`
	FilePath     string    `json:"file_path"`
	Artist       string    `json:"artist"`
	Title        string    `json:"title"`
	Category     string    `json:"category"`
	DurationSec  float64   `json:"duration_sec"`
	ElapsedSec   float64   `json:"elapsed_sec"`
	RemainingSec float64   `json:"remaining_sec"`
	StartedAt    time.Time `json:"started_at"`
}

// Add os/exec to imports in queue.go, and add activeCmd to PlayerEngine:
type PlayerEngine struct {
	mu            sync.Mutex
	priorityQueue []QueueItem
	current       NowPlayingState
	activeCmd     *exec.Cmd
}

func (p *PlayerEngine) GetQueue() []QueueItem {
	p.mu.Lock()
	defer p.mu.Unlock()
	copied := make([]QueueItem, len(p.priorityQueue))
	copy(copied, p.priorityQueue)
	return copied
}

func (p *PlayerEngine) Skip() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.activeCmd != nil && p.activeCmd.Process != nil {
		_ = p.activeCmd.Process.Kill()
	}
}

// GetState returns a snapshot with live calculated elapsed & remaining seconds
func (p *PlayerEngine) GetState() NowPlayingState {
	p.mu.Lock()
	defer p.mu.Unlock()

	state := p.current
	if state.IsPlaying && state.DurationSec > 0 {
		state.ElapsedSec = time.Since(state.StartedAt).Seconds()
		state.RemainingSec = state.DurationSec - state.ElapsedSec
		if state.RemainingSec < 0 {
			state.RemainingSec = 0
		}
	}
	return state
}

// InsertTop puts tracks at the very front of the queue (plays immediately after current song)
func (p *PlayerEngine) InsertTop(items []QueueItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.priorityQueue = append(items, p.priorityQueue...)
}

// AppendQueue puts tracks at the end of the priority queue
func (p *PlayerEngine) AppendQueue(items []QueueItem) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.priorityQueue = append(p.priorityQueue, items...)
}

// ClearQueue empties any pending injected items
func (p *PlayerEngine) ClearQueue() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.priorityQueue = nil
}

// PopNext returns the next queued item, or false if the queue is empty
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
