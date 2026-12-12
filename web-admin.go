package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
    "sync/atomic"
)

func registerAdminRoutes(mux *http.ServeMux, db *sql.DB, engine *PlayerEngine) {
	// Categories list
	mux.HandleFunc("/api/categories", func(w http.ResponseWriter, r *http.Request) {
		rows, _ := db.Query(`SELECT id, name FROM categories ORDER BY id ASC`)
		defer rows.Close()
		var list []map[string]any
		for rows.Next() {
			var id int
			var name string
			if rows.Scan(&id, &name) == nil {
				list = append(list, map[string]any{"id": id, "name": name})
			}
		}
		writeJSON(w, list)
	})

	// Rotations: GET list, POST create new, DELETE remove rotation + its steps
	mux.HandleFunc("/api/rotations", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var body struct{ Name string `json:"name"` }
			if json.NewDecoder(r.Body).Decode(&body) == nil && body.Name != "" {
				_, _ = db.Exec(`INSERT OR IGNORE INTO rotations (name, active) VALUES (?, 0)`, body.Name)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			if id > 0 {
				_, _ = db.Exec(`DELETE FROM rotation_steps WHERE rotation_id = ?`, id)
				_, _ = db.Exec(`DELETE FROM rotations WHERE id = ?`, id)
			}
			w.WriteHeader(http.StatusOK)

		default:
			rows, _ := db.Query(`SELECT id, name, active FROM rotations ORDER BY id ASC`)
			defer rows.Close()
			var list []map[string]any
			for rows.Next() {
				var id int
				var name string
				var active bool
				if rows.Scan(&id, &name, &active) == nil {
					list = append(list, map[string]any{"id": id, "name": name, "active": active})
				}
			}
			writeJSON(w, list)
		}
	})

	// Activate rotation
	mux.HandleFunc("/api/rotations/activate", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		_, _ = db.Exec(`UPDATE rotations SET active = 0`)
		_, _ = db.Exec(`UPDATE rotations SET active = 1 WHERE id = ?`, id)
		w.WriteHeader(http.StatusOK)
	})

	// Rotation Steps: GET by rotation_id, POST add step, DELETE remove step
	mux.HandleFunc("/api/rotation-steps", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var s struct {
				RotationID      int    `json:"rotation_id"`
				StepOrder       int    `json:"step_order"`
				CategoryID      int    `json:"category_id"`
				SelectionMode   string `json:"selection_mode"`
				ArtistRepeatMin int    `json:"artist_repeat_min"`
				TitleRepeatMin  int    `json:"title_repeat_min"`
				TrackRepeatMin  int    `json:"track_repeat_min"`
			}
			if json.NewDecoder(r.Body).Decode(&s) == nil {
				_, _ = db.Exec(`
					INSERT INTO rotation_steps (rotation_id, step_order, category_id, selection_mode, artist_repeat_min, title_repeat_min, track_repeat_min)
					VALUES (?, ?, ?, ?, ?, ?, ?)`,
					s.RotationID, s.StepOrder, s.CategoryID, s.SelectionMode, s.ArtistRepeatMin, s.TitleRepeatMin, s.TrackRepeatMin)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			_, _ = db.Exec(`DELETE FROM rotation_steps WHERE id = ?`, id)
			w.WriteHeader(http.StatusOK)

		default:
			rotID, _ := strconv.Atoi(r.URL.Query().Get("rotation_id"))
			rows, _ := db.Query(`
				SELECT rs.id, rs.step_order, c.name, rs.selection_mode,
				       rs.artist_repeat_min, COALESCE(rs.title_repeat_min, 120), rs.track_repeat_min
				FROM rotation_steps rs JOIN categories c ON rs.category_id = c.id
				WHERE rs.rotation_id = ? ORDER BY rs.step_order ASC`, rotID)
			defer rows.Close()
			var list []map[string]any
			for rows.Next() {
				var id, order, artRep, titleRep, trkRep int
				var cat, mode string
				if rows.Scan(&id, &order, &cat, &mode, &artRep, &titleRep, &trkRep) == nil {
					list = append(list, map[string]any{
						"id": id, "step_order": order, "category": cat, "selection_mode": mode,
						"artist_repeat_min": artRep, "title_repeat_min": titleRep, "track_repeat_min": trkRep,
					})
				}
			}
			writeJSON(w, list)
		}
	})


	// Events: GET list, POST create, DELETE remove
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var ev struct {
				Name        string `json:"name"`
				TriggerTime string `json:"trigger_time"`
				ScriptPath  string `json:"script_path"`
			}
			if json.NewDecoder(r.Body).Decode(&ev) == nil && ev.Name != "" {
				_, _ = db.Exec(`INSERT INTO events (name, trigger_time, script_path, enabled) VALUES (?, ?, ?, 1)`,
					ev.Name, ev.TriggerTime, ev.ScriptPath)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			_, _ = db.Exec(`DELETE FROM events WHERE id = ?`, id)
			w.WriteHeader(http.StatusOK)

		default:
			rows, _ := db.Query(`SELECT id, name, trigger_time, script_path, enabled FROM events ORDER BY trigger_time ASC`)
			defer rows.Close()
			var list []map[string]any
			for rows.Next() {
				var id int
				var name, trig, script string
				var enabled bool
				if rows.Scan(&id, &name, &trig, &script, &enabled) == nil {
					list = append(list, map[string]any{
						"id": id, "name": name, "trigger_time": trig, "script_path": script, "enabled": enabled,
					})
				}
			}
			writeJSON(w, list)
		}
	})

	// Run event script manually
	mux.HandleFunc("/api/events/run", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		var name, scriptPath string
		if db.QueryRow(`SELECT name, script_path FROM events WHERE id = ?`, id).Scan(&name, &scriptPath) == nil {
			go runEventScript(db, engine, name, scriptPath)
		}
		w.WriteHeader(http.StatusOK)
	})

	// Play History (last 50 played)
	mux.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		rows, _ := db.Query(`
			SELECT datetime(h.played_at, 'localtime'), t.artist, t.title, COALESCE(c.name, '')
			FROM play_history h
			JOIN tracks t ON h.track_id = t.id
			LEFT JOIN categories c ON t.category_id = c.id
			ORDER BY h.id DESC LIMIT 50`)
		defer rows.Close()
		var list []map[string]any
		for rows.Next() {
			var playedAt, artist, title, cat string
			if rows.Scan(&playedAt, &artist, &title, &cat) == nil {
				list = append(list, map[string]any{
					"played_at": playedAt, "artist": artist, "title": title, "category": cat,
				})
			}
		}
		writeJSON(w, list)
	})

	// Top Tracks (most played)
	mux.HandleFunc("/api/top-tracks", func(w http.ResponseWriter, r *http.Request) {
		rows, _ := db.Query(`
			SELECT t.artist, t.title, COALESCE(c.name, ''), t.play_count
			FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
			WHERE t.play_count > 0 ORDER BY t.play_count DESC LIMIT 50`)
		defer rows.Close()
		var list []map[string]any
		for rows.Next() {
			var artist, title, cat string
			var count int
			if rows.Scan(&artist, &title, &cat, &count) == nil {
				list = append(list, map[string]any{
					"artist": artist, "title": title, "category": cat, "play_count": count,
				})
			}
		}
		writeJSON(w, list)
	})

	// Track Manager: filter by query and/or category_id
	mux.HandleFunc("/api/manage/tracks", func(w http.ResponseWriter, r *http.Request) {
		q := "%" + r.URL.Query().Get("q") + "%"
		catID, _ := strconv.Atoi(r.URL.Query().Get("category_id"))

		var rows *sql.Rows
		var err error
		if catID > 0 {
			rows, err = db.Query(`
				SELECT t.id, t.artist, t.title, t.category_id, COALESCE(c.name, ''), t.enabled, t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE (t.artist LIKE ? OR t.title LIKE ?) AND t.category_id = ?
				ORDER BY t.artist ASC, t.title ASC LIMIT 100`, q, q, catID)
		} else {
			rows, err = db.Query(`
				SELECT t.id, t.artist, t.title, t.category_id, COALESCE(c.name, ''), t.enabled, t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE t.artist LIKE ? OR t.title LIKE ?
				ORDER BY t.artist ASC, t.title ASC LIMIT 100`, q, q)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var list []map[string]any
		for rows.Next() {
			var id, cID, plays int
			var artist, title, catName string
			var enabled bool
			if rows.Scan(&id, &artist, &title, &cID, &catName, &enabled, &plays) == nil {
				list = append(list, map[string]any{
					"id": id, "artist": artist, "title": title,
					"category_id": cID, "category": catName,
					"enabled": enabled, "play_count": plays,
				})
			}
		}
		writeJSON(w, list)
	})

	// Update track category or enabled flag
	mux.HandleFunc("/api/manage/tracks/update", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID         int  `json:"id"`
			CategoryID int  `json:"category_id"`
			Enabled    bool `json:"enabled"`
		}
		if json.NewDecoder(r.Body).Decode(&body) == nil && body.ID > 0 {
			_, _ = db.Exec(`UPDATE tracks SET category_id = ?, enabled = ? WHERE id = ?`,
				body.CategoryID, body.Enabled, body.ID)
		}
		w.WriteHeader(http.StatusOK)
	})

	// Create a new category from the UI
	mux.HandleFunc("/api/categories/create", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Name string `json:"name"` }
		if json.NewDecoder(r.Body).Decode(&body) == nil && body.Name != "" {
			_, _ = db.Exec(`INSERT OR IGNORE INTO categories (name) VALUES (?)`, body.Name)
		}
		w.WriteHeader(http.StatusOK)
	})

	// Config: GET or POST update config.json
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var cfg AppConfig
			if json.NewDecoder(r.Body).Decode(&cfg) == nil {
				saveConfig("config.json", cfg)
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		writeJSON(w, loadConfig("config.json"))
	})
    
	var isScanning atomic.Bool

	// Manual Folder Scan: POST to start, GET to check status
	mux.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			writeJSON(w, map[string]any{"scanning": isScanning.Load()})
			return
		}

		var body struct {
			Directory string `json:"directory"`
			Category  string `json:"category"`
			Clean     bool   `json:"clean"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || body.Directory == "" {
			http.Error(w, "directory required", http.StatusBadRequest)
			return
		}

		if !isScanning.CompareAndSwap(false, true) {
			http.Error(w, "scan already in progress", http.StatusConflict)
			return
		}

		go func() {
			defer isScanning.Store(false)
			if body.Clean {
				_ = cleanMissingTracks(db)
			}
			_ = scanDirectory(db, body.Directory, body.Category, false)
		}()

		w.WriteHeader(http.StatusAccepted)
	})

	// Bulk-Move / Bulk-Enable Tracks
	mux.HandleFunc("/api/manage/tracks/bulk", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			IDs        []int `json:"ids"`
			CategoryID int   `json:"category_id"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.IDs) == 0 || body.CategoryID <= 0 {
			http.Error(w, "ids and category_id required", http.StatusBadRequest)
			return
		}

		tx, err := db.Begin()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		stmt, _ := tx.Prepare(`UPDATE tracks SET category_id = ? WHERE id = ?`)
		defer stmt.Close()

		for _, id := range body.IDs {
			_, _ = stmt.Exec(body.CategoryID, id)
		}
		_ = tx.Commit()
		w.WriteHeader(http.StatusOK)
	})

	// List OS audio output devices for the Settings dropdown
	mux.HandleFunc("/api/devices", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, getAudioDevices())
	})

	// Recent Event Execution Logs (last 30)
	mux.HandleFunc("/api/event-logs", func(w http.ResponseWriter, r *http.Request) {
		rows, _ := db.Query(`
			SELECT datetime(ran_at, 'localtime'), event_name, status, details
			FROM event_logs ORDER BY id DESC LIMIT 30`)
		defer rows.Close()
		var list []map[string]any
		for rows.Next() {
			var ranAt, name, status, details string
			if rows.Scan(&ranAt, &name, &status, &details) == nil {
				list = append(list, map[string]any{
					"ran_at": ranAt, "event_name": name, "status": status, "details": details,
				})
			}
		}
		writeJSON(w, list)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
