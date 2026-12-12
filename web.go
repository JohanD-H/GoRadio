package main

import (
	"database/sql"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

//go:embed index.html
var indexHTML []byte

func startWebServer(db *sql.DB, engine *PlayerEngine, port int) {
	mux := http.NewServeMux()

	// Serve the embedded Web UI
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})

	// GET /api/status -> Live Now Playing + Upcoming Priority Queue
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"now_playing": engine.GetState(),
			"queue":       engine.GetQueue(),
		}
		_ = json.NewEncoder(w).Encode(resp)
	})

	// POST /api/skip -> Kills current ffplay process to advance immediately
	mux.HandleFunc("/api/skip", func(w http.ResponseWriter, r *http.Request) {
		engine.Skip()
		w.WriteHeader(http.StatusOK)
	})

	// POST /api/queue/clear -> Empties pending priority queue
	mux.HandleFunc("/api/queue/clear", func(w http.ResponseWriter, r *http.Request) {
		engine.ClearQueue()
		w.WriteHeader(http.StatusOK)
	})

	// POST /api/queue/add?id=123 -> Adds a track to the top of the priority queue
	mux.HandleFunc("/api/queue/add", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		if id <= 0 {
			http.Error(w, "invalid track id", http.StatusBadRequest)
			return
		}
		resolved := resolveEventTracks(db, []QueueItem{{TrackID: id}})
		if len(resolved) > 0 {
			engine.InsertTop(resolved)
		}
		w.WriteHeader(http.StatusOK)
	})

	// GET /api/tracks?q=queen -> Search library (returns up to 50 matches)
	mux.HandleFunc("/api/tracks", func(w http.ResponseWriter, r *http.Request) {
		q := "%" + r.URL.Query().Get("q") + "%"
		rows, err := db.Query(`
			SELECT t.id, t.artist, t.title, c.name, t.duration_sec, t.play_count
			FROM tracks t
			LEFT JOIN categories c ON t.category_id = c.id
			WHERE t.artist LIKE ? OR t.title LIKE ?
			ORDER BY t.artist ASC, t.title ASC LIMIT 50
		`, q, q)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type TrackRow struct {
			ID        int     `json:"id"`
			Artist    string  `json:"artist"`
			Title     string  `json:"title"`
			Category  string  `json:"category"`
			Duration  float64 `json:"duration_sec"`
			PlayCount int     `json:"play_count"`
		}
		var list []TrackRow
		for rows.Next() {
			var tr TrackRow
			if err := rows.Scan(&tr.ID, &tr.Artist, &tr.Title, &tr.Category, &tr.Duration, &tr.PlayCount); err == nil {
				list = append(list, tr)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(list)
	})

	// GET /api/events -> List scheduled events
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.Query(`SELECT id, name, trigger_time, script_path, enabled FROM events ORDER BY trigger_time ASC`)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		type EventRow struct {
			ID          int    `json:"id"`
			Name        string `json:"name"`
			TriggerTime string `json:"trigger_time"`
			ScriptPath  string `json:"script_path"`
			Enabled     bool   `json:"enabled"`
		}
		var list []EventRow
		for rows.Next() {
			var ev EventRow
			if err := rows.Scan(&ev.ID, &ev.Name, &ev.TriggerTime, &ev.ScriptPath, &ev.Enabled); err == nil {
				list = append(list, ev)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(list)
	})

	// POST /api/events/run?id=1 -> Run an event script immediately on demand
	mux.HandleFunc("/api/events/run", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		var name, scriptPath string
		if err := db.QueryRow(`SELECT name, script_path FROM events WHERE id = ?`, id).Scan(&name, &scriptPath); err == nil {
			go runEventScript(db, engine, name, scriptPath)
		}
		w.WriteHeader(http.StatusOK)
	})

	addr := fmt.Sprintf(":%d", port)
	fmt.Printf("Web UI available at http://localhost%s\n", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		fmt.Printf("Web server error: %v\n", err)
	}
}
