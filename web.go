package main

import (
	"database/sql"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
    "net/http/pprof"
	"strconv"
)

//go:embed web
var webAssets embed.FS

func startWebServer(db *sql.DB, engine *PlayerEngine, port int, shutdownCh chan struct{}) {
	mux := http.NewServeMux()

	// Serve index.html, style.css, and app.js directly from embedded web/ folder
	webRoot, _ := fs.Sub(webAssets, "web")
	mux.Handle("/", http.FileServer(http.FS(webRoot)))

    mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
	   w.Header().Set("Content-Type", "application/json")
	   _ = json.NewEncoder(w).Encode(map[string]any{
		  "version":     version,
		  "now_playing": engine.GetState(),
		  "queue":       engine.GetQueue(),
	   })
    })

	mux.HandleFunc("/api/pause", func(w http.ResponseWriter, r *http.Request) {
		engine.Pause()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/resume", func(w http.ResponseWriter, r *http.Request) {
		engine.Resume()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/skip", func(w http.ResponseWriter, r *http.Request) {
		engine.Skip()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/clear", func(w http.ResponseWriter, r *http.Request) {
		engine.ClearQueue()
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/add", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		if id > 0 {
			if resolved := resolveEventTracks(db, []QueueItem{{TrackID: id}}); len(resolved) > 0 {
				engine.InsertTop(resolved)
			}
		}
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/queue/move", func(w http.ResponseWriter, r *http.Request) {
		idx, _ := strconv.Atoi(r.URL.Query().Get("index"))
		delta, _ := strconv.Atoi(r.URL.Query().Get("delta"))
		target := idx + delta

		engine.mu.Lock()
		if idx >= 0 && idx < len(engine.priorityQueue) && target >= 0 && target < len(engine.priorityQueue) {
			engine.priorityQueue[idx], engine.priorityQueue[target] = engine.priorityQueue[target], engine.priorityQueue[idx]
		}
		engine.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/queue/remove", func(w http.ResponseWriter, r *http.Request) {
		idx, _ := strconv.Atoi(r.URL.Query().Get("index"))

		engine.mu.Lock()
		if idx >= 0 && idx < len(engine.priorityQueue) {
			engine.priorityQueue = append(engine.priorityQueue[:idx], engine.priorityQueue[idx+1:]...)
		}
		engine.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("/api/tracks", func(w http.ResponseWriter, r *http.Request) {
		q := "%" + r.URL.Query().Get("q") + "%"
		catID, _ := strconv.Atoi(r.URL.Query().Get("category_id"))

		var rows *sql.Rows
		var err error
		if catID > 0 {
			rows, err = db.Query(`
				SELECT t.id, t.artist, t.title, COALESCE(c.name, ''), t.duration_sec, t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE (t.artist LIKE ? OR t.title LIKE ?) AND t.category_id = ?
				ORDER BY t.artist ASC, t.title ASC LIMIT 50
			`, q, q, catID)
		} else {
			rows, err = db.Query(`
				SELECT t.id, t.artist, t.title, COALESCE(c.name, ''), t.duration_sec, t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE t.artist LIKE ? OR t.title LIKE ?
				ORDER BY t.artist ASC, t.title ASC LIMIT 50
			`, q, q)
		}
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
			if rows.Scan(&tr.ID, &tr.Artist, &tr.Title, &tr.Category, &tr.Duration, &tr.PlayCount) == nil {
				list = append(list, tr)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(list)
	})
    
	mux.Handle("/debug/goroutine", pprof.Handler("goroutine"))

    registerCartwallRoutes(mux, db, engine)

	// Register Rotation, Event, and Stats routes from web_admin.go
	registerAdminRoutes(mux, db, engine, shutdownCh)

	addr := fmt.Sprintf(":%d", port)
	fmt.Printf("Web UI available at http://localhost%s\n", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		fmt.Printf("Web server error: %v\n", err)
	}
}
