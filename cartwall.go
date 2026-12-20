package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

type CartPad struct {
	Slot        int    `json:"slot"`         // 1..24
	Label       string `json:"label"`        // Button text
	Color       string `json:"color"`        // Hex color (e.g. "#1a73e8")
	ActionType  string `json:"action_type"`  // "play_audio", "queue_audio", "trigger_event", "script", "play_category", "switch_rotation", "say_time", "toggle_announcements", "skip_track"
	ActionParam string `json:"action_param"` // File path, event name, script path, category, rotation, etc.
	Loop        bool   `json:"loop"`         // Loop playback when action_type == "play_audio"
}

type CartwallPage struct {
	ID   int       `json:"id"`
	Name string    `json:"name"`
	Pads []CartPad `json:"pads"`
}

type CartwallManager struct {
	mu      sync.Mutex
	active  map[string]AudioBackend
	stopChs map[string]chan struct{}
}

var cartwall = &CartwallManager{
	active:  make(map[string]AudioBackend),
	stopChs: make(map[string]chan struct{}),
}

func defaultEmptyPads() []CartPad {
	pads := make([]CartPad, 24)
	for i := range pads {
		pads[i] = CartPad{Slot: i + 1, Color: "#262b33"}
	}
	return pads
}

func normalizePads(saved []CartPad) []CartPad {
	pads := defaultEmptyPads()
	for _, p := range saved {
		if p.Slot >= 1 && p.Slot <= len(pads) {
			if p.Color == "" {
				p.Color = "#262b33"
			}
			pads[p.Slot-1] = p
		}
	}
	return pads
}

func loadCartwallPages(path string) []CartwallPage {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []CartwallPage{{ID: 1, Name: "Default Cartwall", Pads: defaultEmptyPads()}}
	}

	var pages []CartwallPage
	if json.Unmarshal(raw, &pages) == nil && len(pages) > 0 && pages[0].Name != "" {
		for i := range pages {
			if pages[i].ID <= 0 {
				pages[i].ID = i + 1
			}
			pages[i].Pads = normalizePads(pages[i].Pads)
		}
		return pages
	}

	// Backward compatibility: migrate legacy single-page []CartPad format
	var legacyPads []CartPad
	if json.Unmarshal(raw, &legacyPads) == nil && len(legacyPads) > 0 {
		migrated := []CartwallPage{{ID: 1, Name: "Default Cartwall", Pads: normalizePads(legacyPads)}}
		_ = saveCartwallPages(path, migrated)
		return migrated
	}

	return []CartwallPage{{ID: 1, Name: "Default Cartwall", Pads: defaultEmptyPads()}}
}

func saveCartwallPages(path string, pages []CartwallPage) error {
	data, err := json.MarshalIndent(pages, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func slotKey(pageID, slot int) string {
	return fmt.Sprintf("%d:%d", pageID, slot)
}

func (cm *CartwallManager) IsKeyActive(key string) bool {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	_, ok := cm.active[key]
	return ok
}

func (cm *CartwallManager) ActiveKeys() []string {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	var out []string
	for k := range cm.active {
		out = append(out, k)
	}
	return out
}

func (cm *CartwallManager) StopKey(key string) {
	cm.mu.Lock()
	ch, hasCh := cm.stopChs[key]
	if hasCh {
		close(ch)
		delete(cm.stopChs, key)
	}
	b, hasB := cm.active[key]
	if hasB {
		delete(cm.active, key)
	}
	cm.mu.Unlock()

	if hasB && b != nil {
		b.Stop()
	}
}

func (cm *CartwallManager) StopAll() {
	for _, k := range cm.ActiveKeys() {
		cm.StopKey(k)
	}
}

func (cm *CartwallManager) TriggerSlot(db *sql.DB, engine *PlayerEngine, pageID, slot int) (string, error) {
	pages := loadCartwallPages("cartwall.json")
	var page *CartwallPage
	for i := range pages {
		if pages[i].ID == pageID {
			page = &pages[i]
			break
		}
	}
	if page == nil {
		page = &pages[0]
		pageID = page.ID
	}
	if slot < 1 || slot > len(page.Pads) {
		return "", fmt.Errorf("invalid slot")
	}

	pad := page.Pads[slot-1]
	if pad.Label == "" && pad.ActionParam == "" && pad.ActionType == "" {
		return "empty", nil
	}

	key := slotKey(pageID, slot)
	if cm.IsKeyActive(key) {
		cm.StopKey(key)
		fmt.Printf("[%s] [%s #%d] Stopped: %s\n", time.Now().Format("15:04:05"), page.Name, slot, pad.Label)
		return "stopped", nil
	}

	cfg := loadConfig("config.json")

	switch pad.ActionType {
	case "play_audio":
		if pad.ActionParam == "" {
			return "", fmt.Errorf("no audio file configured")
		}
		stopCh := make(chan struct{})
		b := newAudioBackend(cfg.PlayerBackend)

		cm.mu.Lock()
		cm.active[key] = b
		cm.stopChs[key] = stopCh
		cm.mu.Unlock()

		fmt.Printf("[%s] [%s #%d] Playing: %s (loop=%v)\n", time.Now().Format("15:04:05"), page.Name, slot, pad.Label, pad.Loop)

		go func(filePath string, loop bool, backend AudioBackend, sCh chan struct{}) {
			defer func() {
				cm.mu.Lock()
				if cm.active[key] == backend {
					delete(cm.active, key)
					delete(cm.stopChs, key)
				}
				cm.mu.Unlock()
			}()

			for {
				gainDB := loadConfig("config.json").OutputGainDB
				_ = backend.Play(filePath, 0, "", gainDB, "", 0, 100, cfg.AudioDevice, engine.GetMasterVolume)
				if !loop {
					return
				}
				select {
				case <-sCh:
					return
				default:
					nextB := newAudioBackend(cfg.PlayerBackend)
					cm.mu.Lock()
					if _, stillActive := cm.stopChs[key]; !stillActive {
						cm.mu.Unlock()
						return
					}
					cm.active[key] = nextB
					cm.mu.Unlock()
					backend = nextB
				}
			}
		}(pad.ActionParam, pad.Loop, b, stopCh)

		return "playing", nil

	case "play_audio_solo", "play_file_now":
		if pad.ActionParam == "" {
			return "", fmt.Errorf("no audio file configured")
		}
		if err := engine.PlayStandaloneFile(pad.ActionParam, "now"); err != nil {
			return "", err
		}
		fmt.Printf("[%s] [%s #%d] Playing Solo (No Overlay): %s\n", time.Now().Format("15:04:05"), page.Name, slot, pad.Label)
		return "playing_solo", nil

	case "play_stream":
		if pad.ActionParam == "" {
			return "", fmt.Errorf("no stream URL configured")
		}
		if err := engine.PlayStreamURL(pad.ActionParam, pad.Label, 0, "now"); err != nil {
			return "", err
		}
		fmt.Printf("[%s] [%s #%d] Playing Stream: %s\n", time.Now().Format("15:04:05"), page.Name, slot, pad.Label)
		return "playing_stream", nil

	case "queue_audio":
		if pad.ActionParam == "" {
			return "", fmt.Errorf("no audio file configured")
		}
		item := QueueItem{
			FilePath: pad.ActionParam,
			Artist:   page.Name,
			Title:    pad.Label,
			Category: "Cartwall",
		}
		engine.mu.Lock()
		engine.priorityQueue = append([]QueueItem{item}, engine.priorityQueue...)
		engine.mu.Unlock()
		fmt.Printf("[%s] [%s #%d] Queued Top: %s\n", time.Now().Format("15:04:05"), page.Name, slot, pad.Label)
		return "queued", nil

	case "trigger_event":
		var ev ScheduledEvent
		var en int
		err := db.QueryRow(`
			SELECT id, name, schedule_type, schedule_value, action_type, action_param, enabled
			FROM events WHERE name = ? LIMIT 1
		`, pad.ActionParam).Scan(&ev.ID, &ev.Name, &ev.ScheduleType, &ev.ScheduleValue, &ev.ActionType, &ev.ActionParam, &en)
		if err != nil {
			return "", fmt.Errorf("event not found: %s", pad.ActionParam)
		}
		ev.Enabled = en == 1
		fmt.Printf("[%s] [%s #%d] Triggering Event: %s\n", time.Now().Format("15:04:05"), page.Name, slot, ev.Name)
		go executeEvent(db, engine, ev)
		return "triggered", nil

	default:
		ev := ScheduledEvent{
			Name:        fmt.Sprintf("%s: %s", page.Name, pad.Label),
			ActionType:  pad.ActionType,
			ActionParam: pad.ActionParam,
			Enabled:     true,
		}
		fmt.Printf("[%s] [%s #%d] Executing (%s): %s\n", time.Now().Format("15:04:05"), page.Name, slot, pad.ActionType, pad.Label)
		go executeEvent(db, engine, ev)
		return "triggered", nil
	}
}

func registerCartwallRoutes(mux *http.ServeMux, db *sql.DB, engine *PlayerEngine) {
	mux.HandleFunc("/api/cartwall", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		pages := loadCartwallPages("cartwall.json")

		if r.Method == http.MethodPost {
			var req struct {
				PageID int     `json:"page_id"`
				Pad    CartPad `json:"pad"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			for i := range pages {
				if pages[i].ID == req.PageID {
					if req.Pad.Slot >= 1 && req.Pad.Slot <= len(pages[i].Pads) {
						pages[i].Pads[req.Pad.Slot-1] = req.Pad
						_ = saveCartwallPages("cartwall.json", pages)
					}
					break
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"pages":  pages,
				"active": cartwall.ActiveKeys(),
			})
			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"pages":  pages,
			"active": cartwall.ActiveKeys(),
		})
	})

	mux.HandleFunc("/api/cartwall/pages", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		pages := loadCartwallPages("cartwall.json")

		switch r.Method {
		case http.MethodPost:
			var req struct {
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Name == "" {
				http.Error(w, "name required", http.StatusBadRequest)
				return
			}
			maxID := 0
			for _, p := range pages {
				if p.ID > maxID {
					maxID = p.ID
				}
			}
			newPage := CartwallPage{ID: maxID + 1, Name: req.Name, Pads: defaultEmptyPads()}
			pages = append(pages, newPage)
			_ = saveCartwallPages("cartwall.json", pages)
			_ = json.NewEncoder(w).Encode(map[string]any{"pages": pages, "selected_id": newPage.ID})

		case http.MethodPut:
			var req struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			for i := range pages {
				if pages[i].ID == req.ID && req.Name != "" {
					pages[i].Name = req.Name
					break
				}
			}
			_ = saveCartwallPages("cartwall.json", pages)
			_ = json.NewEncoder(w).Encode(map[string]any{"pages": pages})

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			if len(pages) <= 1 {
				http.Error(w, "cannot delete the last cartwall", http.StatusBadRequest)
				return
			}
			var filtered []CartwallPage
			for _, p := range pages {
				if p.ID != id {
					filtered = append(filtered, p)
				}
			}
			pages = filtered
			_ = saveCartwallPages("cartwall.json", pages)
			_ = json.NewEncoder(w).Encode(map[string]any{"pages": pages, "selected_id": pages[0].ID})
		}
	})

	mux.HandleFunc("/api/cartwall/fire", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PageID int `json:"page_id"`
			Slot   int `json:"slot"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		status, err := cartwall.TriggerSlot(db, engine, req.PageID, req.Slot)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": status,
			"active": cartwall.ActiveKeys(),
		})
	})

	mux.HandleFunc("/api/cartwall/stop-all", func(w http.ResponseWriter, r *http.Request) {
		cartwall.StopAll()
        w.WriteHeader(http.StatusNoContent)
    })
}