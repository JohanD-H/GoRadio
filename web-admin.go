package main

import (
	"database/sql"
	"encoding/json"
    "fmt"
	"net/http"
	"os"
    "os/exec"
	"path/filepath"
	"runtime"
	"sort"
    "strings"
	"strconv"
    "sync"
	"sync/atomic"
    "time"
)

// Add this helper in web-admin.go (or reuse inside both handlers):
func resolveOrCreateCategoryID(db *sql.DB, catID int, catName string) int {
	name := strings.TrimSpace(catName)
	if name != "" {
		_, _ = db.Exec(`INSERT OR IGNORE INTO categories (name) VALUES (?)`, name)
		var id int
		if err := db.QueryRow(`SELECT id FROM categories WHERE LOWER(name) = LOWER(?)`, name).Scan(&id); err == nil && id > 0 {
			return id
		}
	}
	if catID > 0 {
		return catID
	}
	return 1
}

func registerAdminRoutes(mux *http.ServeMux, db *sql.DB, engine *PlayerEngine, shutdownCh chan struct{}) {
	// Categories list
	// Categories: GET list, PUT rename, DELETE (moves tracks to Category 1)
	mux.HandleFunc("/api/categories", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			var body struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			}
			if json.NewDecoder(r.Body).Decode(&body) == nil && body.ID > 0 && body.Name != "" {
				_, _ = db.Exec(`UPDATE categories SET name = ? WHERE id = ?`, body.Name, body.ID)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			if id <= 1 {
				http.Error(w, "cannot delete default category", http.StatusBadRequest)
				return
			}
			_, _ = db.Exec(`DELETE FROM play_history WHERE track_id IN (SELECT id FROM tracks WHERE category_id = ?)`, id)
			_, _ = db.Exec(`DELETE FROM tracks WHERE category_id = ?`, id)
			_, _ = db.Exec(`DELETE FROM rotation_steps WHERE category_id = ?`, id)
			_, _ = db.Exec(`DELETE FROM categories WHERE id = ?`, id)
			w.WriteHeader(http.StatusOK)

		default:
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
		}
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

		case http.MethodPut:
			var body struct {
				ID   int    `json:"id"`
				Name string `json:"name"`
			}
			if json.NewDecoder(r.Body).Decode(&body) == nil && body.ID > 0 && body.Name != "" {
				_, _ = db.Exec(`UPDATE rotations SET name = ? WHERE id = ?`, body.Name, body.ID)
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

	// Rotation Steps: GET by rotation_id, POST add step, PUT update step, DELETE remove step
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
				CustomSQL       string `json:"custom_sql"`
			}
			if json.NewDecoder(r.Body).Decode(&s) == nil {
				_, _ = db.Exec(`
					INSERT INTO rotation_steps (rotation_id, step_order, category_id, selection_mode, artist_repeat_min, title_repeat_min, track_repeat_min, custom_sql)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					s.RotationID, s.StepOrder, s.CategoryID, s.SelectionMode, s.ArtistRepeatMin, s.TitleRepeatMin, s.TrackRepeatMin, s.CustomSQL)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodPut:
			var s struct {
				ID              int    `json:"id"`
				StepOrder       int    `json:"step_order"`
				CategoryID      int    `json:"category_id"`
				SelectionMode   string `json:"selection_mode"`
				ArtistRepeatMin int    `json:"artist_repeat_min"`
				TitleRepeatMin  int    `json:"title_repeat_min"`
				TrackRepeatMin  int    `json:"track_repeat_min"`
				CustomSQL       string `json:"custom_sql"`
			}
			if json.NewDecoder(r.Body).Decode(&s) == nil && s.ID > 0 {
				_, _ = db.Exec(`
					UPDATE rotation_steps
					SET step_order = ?, category_id = ?, selection_mode = ?,
					    artist_repeat_min = ?, title_repeat_min = ?, track_repeat_min = ?, custom_sql = ?
					WHERE id = ?`,
					s.StepOrder, s.CategoryID, s.SelectionMode, s.ArtistRepeatMin, s.TitleRepeatMin, s.TrackRepeatMin, s.CustomSQL, s.ID)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			_, _ = db.Exec(`DELETE FROM rotation_steps WHERE id = ?`, id)
			w.WriteHeader(http.StatusOK)

		default: // GET
			rotID, _ := strconv.Atoi(r.URL.Query().Get("rotation_id"))
			rows, _ := db.Query(`
				SELECT rs.id, rs.step_order, rs.category_id, c.name, rs.selection_mode,
				       rs.artist_repeat_min, COALESCE(rs.title_repeat_min, 120), rs.track_repeat_min,
				       COALESCE(rs.custom_sql, '')
				FROM rotation_steps rs JOIN categories c ON rs.category_id = c.id
				WHERE rs.rotation_id = ? ORDER BY rs.step_order ASC`, rotID)
			defer rows.Close()
			var list []map[string]any
			for rows.Next() {
				var id, order, catID, artRep, titleRep, trkRep int
				var cat, mode, customSQL string
				if rows.Scan(&id, &order, &catID, &cat, &mode, &artRep, &titleRep, &trkRep, &customSQL) == nil {
					list = append(list, map[string]any{
						"id": id, "step_order": order, "category_id": catID, "category": cat,
						"selection_mode": mode, "artist_repeat_min": artRep,
						"title_repeat_min": titleRep, "track_repeat_min": trkRep,
						"custom_sql": customSQL,
					})
				}
			}
			writeJSON(w, list)
		}
	})

	mux.HandleFunc("/api/rotation-steps/reorder", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			IDs []int `json:"ids"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.IDs) == 0 {
			http.Error(w, "ids required", http.StatusBadRequest)
			return
		}
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		stmt, _ := tx.Prepare(`UPDATE rotation_steps SET step_order = ? WHERE id = ?`)
		defer stmt.Close()
		for i, id := range body.IDs {
			_, _ = stmt.Exec(i+1, id)
		}
		_ = tx.Commit()
		w.WriteHeader(http.StatusOK)
	})

    mux.HandleFunc("/api/rotation-steps/test-sql", func(w http.ResponseWriter, r *http.Request) {
        var body struct{ SQL string `json:"sql"` }
  	    if json.NewDecoder(r.Body).Decode(&body) != nil || strings.TrimSpace(body.SQL) == "" {
  		    http.Error(w, "SQL query required", http.StatusBadRequest)
  		    return
  	    }
  	    // Safety guard: only allow SELECT statements
  	    if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(body.SQL)), "SELECT ") {
  		    http.Error(w, "Only SELECT queries are allowed", http.StatusBadRequest)
  		    return
  	    }
  	    rows, err := db.Query(body.SQL)
  	    if err != nil {
  		    http.Error(w, err.Error(), http.StatusBadRequest)
  		    return
  	    }
  	    defer rows.Close()

  	    var preview []string
  	    for rows.Next() && len(preview) < 5 {
  		    var id int
  		    var path, artist, title string
  		    var dur float64
  		    if err := rows.Scan(&id, &path, &artist, &title, &dur); err != nil {
  			   http.Error(w, "Query must return 5 columns: id, file_path, artist, title, duration_sec", http.StatusBadRequest)
  			   return
  		    }
  		    preview = append(preview, fmt.Sprintf("%s - %s (%.0fs)", artist, title, dur))
  	    }
  	    writeJSON(w, preview)
    })

	// Events: GET list, POST create, PUT update, DELETE remove
	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var ev ScheduledEvent
			if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if ev.Name != "" {
				_, err := db.Exec(`
					INSERT INTO events (name, schedule_type, schedule_value, action_type, action_param, trigger_time, script_path, enabled)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					ev.Name, ev.ScheduleType, ev.ScheduleValue, ev.ActionType, ev.ActionParam, ev.ScheduleValue, ev.ActionParam, ev.Enabled)
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodPut:
			var ev ScheduledEvent
			if json.NewDecoder(r.Body).Decode(&ev) == nil && ev.ID > 0 && ev.Name != "" {
				_, _ = db.Exec(`
					UPDATE events
					SET name = ?, schedule_type = ?, schedule_value = ?, action_type = ?, action_param = ?, enabled = ?
					WHERE id = ?`,
					ev.Name, ev.ScheduleType, ev.ScheduleValue, ev.ActionType, ev.ActionParam, ev.Enabled, ev.ID)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodDelete:
			id, _ := strconv.Atoi(r.URL.Query().Get("id"))
			_, _ = db.Exec(`DELETE FROM events WHERE id = ?`, id)
			w.WriteHeader(http.StatusOK)

		default:
			rows, _ := db.Query(`
				SELECT id, name, COALESCE(schedule_type, 'daily'), COALESCE(schedule_value, ''),
				       COALESCE(action_type, 'script'), COALESCE(action_param, ''), enabled
				FROM events ORDER BY id ASC`)
			defer rows.Close()
			var list []ScheduledEvent
			for rows.Next() {
				var ev ScheduledEvent
				if rows.Scan(&ev.ID, &ev.Name, &ev.ScheduleType, &ev.ScheduleValue, &ev.ActionType, &ev.ActionParam, &ev.Enabled) == nil {
					list = append(list, ev)
				}
			}
			writeJSON(w, list)
		}
	})

	mux.HandleFunc("/api/events/next", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(getNextScheduledEvents(db))
	})

	// Run event immediately on demand
	mux.HandleFunc("/api/events/run", func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		var ev ScheduledEvent
		err := db.QueryRow(`
			SELECT id, name, COALESCE(schedule_type, 'daily'), COALESCE(schedule_value, ''),
			       COALESCE(action_type, 'script'), COALESCE(action_param, ''), enabled
			FROM events WHERE id = ?`, id).Scan(&ev.ID, &ev.Name, &ev.ScheduleType, &ev.ScheduleValue, &ev.ActionType, &ev.ActionParam, &ev.Enabled)
		if err == nil {
			go executeEvent(db, engine, ev)
		}
		w.WriteHeader(http.StatusOK)
	})

	// Play History (configurable limit, category filter & local date range)
	mux.HandleFunc("/api/history", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 50
		}
		if limit > 5000 {
			limit = 5000
		}
		catID, _ := strconv.Atoi(r.URL.Query().Get("category_id"))
		startDate := strings.TrimSpace(r.URL.Query().Get("start"))
		endDate := strings.TrimSpace(r.URL.Query().Get("end"))

		var where []string
		var args []any

		if catID > 0 {
			where = append(where, "t.category_id = ?")
			args = append(args, catID)
		}
		if startDate != "" {
			where = append(where, "date(h.played_at, 'localtime') >= ?")
			args = append(args, startDate)
		}
		if endDate != "" {
			where = append(where, "date(h.played_at, 'localtime') <= ?")
			args = append(args, endDate)
		}

		query := `
			SELECT datetime(h.played_at, 'localtime'), t.artist, t.title, COALESCE(c.name, '')
			FROM play_history h
			JOIN tracks t ON h.track_id = t.id
			LEFT JOIN categories c ON t.category_id = c.id`
		if len(where) > 0 {
			query += " WHERE " + strings.Join(where, " AND ")
		}
		query += " ORDER BY h.id DESC LIMIT ?"
		args = append(args, limit)

		rows, err := db.Query(query, args...)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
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

	// Top Tracks (most played, configurable limit & optional category filter)
	mux.HandleFunc("/api/top-tracks", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if limit <= 0 {
			limit = 50
		}
		if limit > 1000 {
			limit = 1000
		}
		catID, _ := strconv.Atoi(r.URL.Query().Get("category_id"))

		var rows *sql.Rows
		var err error
		if catID > 0 {
			rows, err = db.Query(`
				SELECT t.artist, t.title, COALESCE(c.name, ''), t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE t.play_count > 0 AND t.category_id = ?
				ORDER BY t.play_count DESC LIMIT ?`, catID, limit)
		} else {
			rows, err = db.Query(`
				SELECT t.artist, t.title, COALESCE(c.name, ''), t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE t.play_count > 0
				ORDER BY t.play_count DESC LIMIT ?`, limit)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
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

	// Track Manager: paginated filter by query and/or category_id
	mux.HandleFunc("/api/manage/tracks", func(w http.ResponseWriter, r *http.Request) {
		q := "%" + r.URL.Query().Get("q") + "%"
		catID, _ := strconv.Atoi(r.URL.Query().Get("category_id"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		limit := 100
		offset := (page - 1) * limit

		var total int
		var rows *sql.Rows
		var err error

		if catID > 0 {
			_ = db.QueryRow(`SELECT COUNT(*) FROM tracks WHERE (artist LIKE ? OR title LIKE ?) AND category_id = ?`, q, q, catID).Scan(&total)
			rows, err = db.Query(`
				SELECT t.id, t.artist, t.title, t.category_id, COALESCE(c.name, ''), t.enabled, t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE (t.artist LIKE ? OR t.title LIKE ?) AND t.category_id = ?
				ORDER BY t.artist ASC, t.title ASC LIMIT ? OFFSET ?`, q, q, catID, limit, offset)
		} else {
			_ = db.QueryRow(`SELECT COUNT(*) FROM tracks WHERE artist LIKE ? OR title LIKE ?`, q, q).Scan(&total)
			rows, err = db.Query(`
				SELECT t.id, t.artist, t.title, t.category_id, COALESCE(c.name, ''), t.enabled, t.play_count
				FROM tracks t LEFT JOIN categories c ON t.category_id = c.id
				WHERE t.artist LIKE ? OR t.title LIKE ?
				ORDER BY t.artist ASC, t.title ASC LIMIT ? OFFSET ?`, q, q, limit, offset)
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

		writeJSON(w, map[string]any{
			"tracks": list,
			"total":  total,
			"page":   page,
			"limit":  limit,
		})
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
			cfg := loadConfig("config.json") // preserve fields not in the Settings form (like Volume)
			if json.NewDecoder(r.Body).Decode(&cfg) == nil {
				saveConfig("config.json", cfg)
                applyProcessPriority(cfg.ProcessPriority)
                globalStreamer.StartOrReload(cfg)
                engine.mu.Lock()
                if mpvB, ok := engine.backend.(*MPVBackend); ok {
	               mpvB.UpdateEQ("", cfg.OutputGainDB)
                }
                engine.mu.Unlock()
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
        devs, _ := getAudioDevices()
        if devs == nil {
            devs = []string{}
        }
        writeJSON(w, devs)
    })

	// List OS audio capture (microphone / line-in) devices
	mux.HandleFunc("/api/input-devices", func(w http.ResponseWriter, r *http.Request) {
		devs, _ := getAudioInputDevices()
		if devs == nil {
			devs = []string{}
		}
		writeJSON(w, devs)
	})

	// Add a Microphone / Line-In source into a Category
	mux.HandleFunc("/api/manage/linein", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			Device      string  `json:"device"`
			Title       string  `json:"title"`
			CategoryID  int     `json:"category_id"`
			Category    string  `json:"category"`
			DurationSec float64 `json:"duration_sec"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		dev := strings.TrimSpace(body.Device)
		if dev == "" {
			dev = "default"
		}
        body.CategoryID = resolveOrCreateCategoryID(db, body.CategoryID, body.Category)
		if body.DurationSec <= 0 {
			body.DurationSec = 300 // default 5 minutes
		}
		title := strings.TrimSpace(body.Title)
		if title == "" {
			title = "Line-In (" + dev + ")"
		}
		uri := "linein://" + dev

		_, err := db.Exec(`
			INSERT INTO tracks (file_path, artist, title, album, genre, duration_sec, category_id, enabled)
			VALUES (?, 'Live Input', ?, '', 'Line-In', ?, ?, 1)
			ON CONFLICT(file_path) DO UPDATE SET
				title=excluded.title, duration_sec=excluded.duration_sec, category_id=excluded.category_id, enabled=1`,
			uri, title, body.DurationSec, body.CategoryID,
		)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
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
    
	mux.HandleFunc("/api/event-logs/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		_, _ = db.Exec(`DELETE FROM event_logs`)
		w.WriteHeader(http.StatusOK)
	})

	mux.HandleFunc("/api/volume", func(w http.ResponseWriter, r *http.Request) {
		vol, err := strconv.Atoi(r.URL.Query().Get("val"))
		if err == nil {
			engine.SetVolume(vol)
			cfg := loadConfig("config.json")
			cfg.Volume = engine.GetMasterVolume()
			saveConfig("config.json", cfg)
		}
		w.WriteHeader(http.StatusOK)
	})
    
	// File & Folder Browser API: GET /api/browse?path=...&dirs_only=true
	mux.HandleFunc("/api/browse", func(w http.ResponseWriter, r *http.Request) {
		reqPath := r.URL.Query().Get("path")
		dirsOnly := r.URL.Query().Get("dirs_only") == "true"

		type Entry struct {
			Name  string `json:"name"`
			Path  string `json:"path"`
			IsDir bool   `json:"is_dir"`
		}

		// If path is empty on Windows, list drive letters (C:\, D:\, etc.)
		if reqPath == "" {
			if runtime.GOOS == "windows" {
				var drives []Entry
				for _, d := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ" {
					drivePath := string(d) + `:\`
					if _, err := os.Stat(drivePath); err == nil {
						drives = append(drives, Entry{Name: drivePath, Path: drivePath, IsDir: true})
					}
				}
				writeJSON(w, map[string]any{"current": "", "parent": "", "entries": drives})
				return
			}
			reqPath = "/"
		}

		cleanPath := filepath.Clean(reqPath)
		items, err := os.ReadDir(cleanPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		var entries []Entry
		for _, item := range items {
			if dirsOnly && !item.IsDir() {
				continue
			}
			entries = append(entries, Entry{
				Name:  item.Name(),
				Path:  filepath.ToSlash(filepath.Join(cleanPath, item.Name())),
				IsDir: item.IsDir(),
			})
		}

		// Sort folders first, then files alphabetically
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir != entries[j].IsDir {
				return entries[i].IsDir
			}
			return entries[i].Name < entries[j].Name
		})

		parent := filepath.ToSlash(filepath.Dir(cleanPath))
		if parent == filepath.ToSlash(cleanPath) {
			parent = "" // At drive root on Windows -> go back to drive list
		}

		writeJSON(w, map[string]any{
			"current": filepath.ToSlash(cleanPath),
			"parent":  parent,
			"entries": entries,
		})
	})

	// Announcements: GET or POST update announcements.json
	mux.HandleFunc("/api/announcements", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var cfg AnnouncementConfig
			if json.NewDecoder(r.Body).Decode(&cfg) == nil {
				saveAnnouncements("announcements.json", cfg)
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		writeJSON(w, loadAnnouncements("announcements.json"))
	})

	// Test TTS voice immediately using current UI values (or saved config)
	mux.HandleFunc("/api/tts/test", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Text     string `json:"text"`
			TTSBin   string `json:"tts_bin"`
			TTSArgs  string `json:"tts_args"`
			TTSVoice string `json:"tts_voice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Text == "" {
			body.Text = "Now playing: Queen, Bohemian Rhapsody."
		}

		appCfg := loadConfig("config.json")
		if body.TTSBin != "" || body.TTSVoice != "" || body.TTSArgs != "" {
			appCfg.TTSBin = body.TTSBin
			appCfg.TTSArgs = body.TTSArgs
			appCfg.TTSVoice = body.TTSVoice
		}

		outWav := filepath.Join(os.TempDir(), "goradio_tts_test.wav")
		if err := synthesizeSpeech(body.Text, outWav, appCfg); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		go engine.PlayClips([]QueueItem{{FilePath: outWav}}, appCfg.AudioDevice, engine.GetVolume())
		w.WriteHeader(http.StatusOK)
	})
    
	mux.HandleFunc("/api/tts/voices", func(w http.ResponseWriter, r *http.Request) {
		bin := r.URL.Query().Get("bin")
		if bin == "" {
			bin = loadConfig("config.json").TTSBin
		}
		writeJSON(w, getAvailableVoices(bin))
	})

	var shutdownOnce sync.Once
	mux.HandleFunc("/api/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusOK)
		go func() {
			time.Sleep(150 * time.Millisecond) // let HTTP 200 reach the browser first
			shutdownOnce.Do(func() { close(shutdownCh) })
		}()
	})
    
	mux.HandleFunc("/api/restart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		restartRequested.Store(true)
		w.WriteHeader(http.StatusOK)
		go func() {
			time.Sleep(150 * time.Millisecond)
			shutdownOnce.Do(func() { close(shutdownCh) })
		}()
	})

	type BackupRotationStep struct {
		StepOrder       int    `json:"step_order"`
		CategoryName    string `json:"category_name"`
		SelectionMode   string `json:"selection_mode"`
		ArtistRepeatMin int    `json:"artist_repeat_min"`
		TitleRepeatMin  int    `json:"title_repeat_min"`
		TrackRepeatMin  int    `json:"track_repeat_min"`
		CustomSQL       string `json:"custom_sql"`
	}

	type BackupRotation struct {
		Name   string               `json:"name"`
		Active bool                 `json:"active"`
		Steps  []BackupRotationStep `json:"steps"`
	}

	type BackupBundle struct {
		Version       int                `json:"version"`
		ExportedAt    string             `json:"exported_at"`
		Config        AppConfig          `json:"config"`
		Announcements AnnouncementConfig `json:"announcements"`
		Categories    []string           `json:"categories"`
		Rotations     []BackupRotation   `json:"rotations"`
		Events        []ScheduledEvent   `json:"events"`
        Cartwall      []CartwallPage     `json:"cartwall"`
	}

	// Export portable settings + rotations + events as a single JSON download
	mux.HandleFunc("/api/backup/export", func(w http.ResponseWriter, r *http.Request) {
        bundle := BackupBundle{
	       ExportedAt:    time.Now().Format(time.RFC3339),
	       Config:        loadConfig("config.json"),
	       Announcements: loadAnnouncements("announcements.json"),
	       Cartwall:      loadCartwallPages("cartwall.json"),
		}

		// Categories
		if rows, err := db.Query(`SELECT name FROM categories ORDER BY id ASC`); err == nil {
			for rows.Next() {
				var name string
				if rows.Scan(&name) == nil {
					bundle.Categories = append(bundle.Categories, name)
				}
			}
			rows.Close()
		}

		// Rotations + Steps (close rotRows BEFORE querying steps so MaxOpenConns(1) never deadlocks)
		var baseRots []struct {
			ID     int
			Name   string
			Active bool
		}
		if rotRows, err := db.Query(`SELECT id, name, active FROM rotations ORDER BY id ASC`); err == nil {
			for rotRows.Next() {
				var r struct {
					ID     int
					Name   string
					Active bool
				}
				if rotRows.Scan(&r.ID, &r.Name, &r.Active) == nil {
					baseRots = append(baseRots, r)
				}
			}
			rotRows.Close()
		}

		for _, r := range baseRots {
			rot := BackupRotation{Name: r.Name, Active: r.Active}
			stepRows, sErr := db.Query(`
				SELECT rs.step_order, COALESCE(c.name, 'Normal'), rs.selection_mode,
				       rs.artist_repeat_min, COALESCE(rs.title_repeat_min, 120),
				       rs.track_repeat_min, COALESCE(rs.custom_sql, '')
				FROM rotation_steps rs
				LEFT JOIN categories c ON rs.category_id = c.id
				WHERE rs.rotation_id = ? ORDER BY rs.step_order ASC`, r.ID)
			if sErr == nil {
				for stepRows.Next() {
					var st BackupRotationStep
					if stepRows.Scan(&st.StepOrder, &st.CategoryName, &st.SelectionMode,
						&st.ArtistRepeatMin, &st.TitleRepeatMin, &st.TrackRepeatMin, &st.CustomSQL) == nil {
						rot.Steps = append(rot.Steps, st)
					}
				}
				stepRows.Close()
			}
			bundle.Rotations = append(bundle.Rotations, rot)
		}

		// Build ID -> Name map for upgrading legacy toggle_event params during export
		idToName := make(map[int]string)
		if mapRows, err := db.Query(`SELECT id, name FROM events`); err == nil {
			for mapRows.Next() {
				var id int
				var name string
				if mapRows.Scan(&id, &name) == nil {
					idToName[id] = name
				}
			}
			mapRows.Close()
		}

		// Scheduled Events
		if evRows, err := db.Query(`
			SELECT name, COALESCE(schedule_type, 'daily'), COALESCE(schedule_value, ''),
			       COALESCE(action_type, 'script'), COALESCE(action_param, ''), enabled
			FROM events ORDER BY id ASC`); err == nil {
			for evRows.Next() {
				var ev ScheduledEvent
				if evRows.Scan(&ev.Name, &ev.ScheduleType, &ev.ScheduleValue, &ev.ActionType, &ev.ActionParam, &ev.Enabled) == nil {
					if ev.ActionType == "toggle_event" && strings.HasPrefix(strings.TrimSpace(ev.ActionParam), "{") {
						var opts struct {
							EventID   int    `json:"event_id"`
							EventName string `json:"event_name"`
							Enabled   bool   `json:"enabled"`
						}
						if json.Unmarshal([]byte(ev.ActionParam), &opts) == nil && opts.EventName == "" && opts.EventID > 0 {
							if resolvedName, ok := idToName[opts.EventID]; ok {
								if b, mErr := json.Marshal(map[string]any{
									"event_name": resolvedName,
									"enabled":    opts.Enabled,
								}); mErr == nil {
									ev.ActionParam = string(b)
								}
							}
						}
					}
					bundle.Events = append(bundle.Events, ev)
				}
			}
			evRows.Close()
		}

		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="goradio-backup.json"`)
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(bundle)
	})

	// Import portable settings + rotations + events from JSON bundle
	mux.HandleFunc("/api/backup/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var bundle BackupBundle
		if err := json.NewDecoder(r.Body).Decode(&bundle); err != nil {
			http.Error(w, "Invalid backup JSON: "+err.Error(), http.StatusBadRequest)
			return
		}

		// 1. Restore config.json & announcements.json (preserving local db_path)
		curCfg := loadConfig("config.json")
		bundle.Config.DBPath = curCfg.DBPath
		saveConfig("config.json", bundle.Config)
		applyProcessPriority(bundle.Config.ProcessPriority)
		saveAnnouncements("announcements.json", bundle.Announcements)

		// Reload live streamer and MPV EQ so imported settings take effect immediately
		globalStreamer.StartOrReload(bundle.Config)
		engine.mu.Lock()
		if mpvB, ok := engine.backend.(*MPVBackend); ok {
			mpvB.UpdateEQ("", bundle.Config.OutputGainDB)
		}
		engine.mu.Unlock()

		// 2. Ensure all categories exist and build Name -> Local ID map
		catMap := make(map[string]int)
		for _, catName := range bundle.Categories {
			catName = strings.TrimSpace(catName)
			if catName == "" {
				continue
			}
			_, _ = db.Exec(`INSERT OR IGNORE INTO categories (name) VALUES (?)`, catName)
		}
		if rows, err := db.Query(`SELECT id, name FROM categories`); err == nil {
			for rows.Next() {
				var id int
				var name string
				if rows.Scan(&id, &name) == nil {
					catMap[strings.ToLower(name)] = id
				}
			}
			rows.Close()
		}

		// 3. Replace rotations & steps cleanly
		if len(bundle.Rotations) > 0 {
			_, _ = db.Exec(`DELETE FROM rotation_steps`)
			_, _ = db.Exec(`DELETE FROM rotations`)
			for _, rot := range bundle.Rotations {
				res, err := db.Exec(`INSERT INTO rotations (name, active) VALUES (?, ?)`, rot.Name, rot.Active)
				if err != nil {
					continue
				}
				rotID, _ := res.LastInsertId()
				for _, st := range rot.Steps {
					catID := catMap[strings.ToLower(st.CategoryName)]
					if catID == 0 {
						catID = 1 // fallback to Normal
					}
					_, _ = db.Exec(`
						INSERT INTO rotation_steps (rotation_id, step_order, category_id, selection_mode, artist_repeat_min, title_repeat_min, track_repeat_min, custom_sql)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
						rotID, st.StepOrder, catID, st.SelectionMode, st.ArtistRepeatMin, st.TitleRepeatMin, st.TrackRepeatMin, st.CustomSQL)
				}
			}
		}

		// 4. Replace scheduled events cleanly
		if len(bundle.Events) > 0 {
			_, _ = db.Exec(`DELETE FROM events`)
			for _, ev := range bundle.Events {
				_, _ = db.Exec(`
					INSERT INTO events (name, schedule_type, schedule_value, action_type, action_param, trigger_time, script_path, enabled)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					ev.Name, ev.ScheduleType, ev.ScheduleValue, ev.ActionType, ev.ActionParam, ev.ScheduleValue, ev.ActionParam, ev.Enabled)
			}
		}

        if len(bundle.Cartwall) > 0 {
	       cartwall.StopAll()
	       _ = saveCartwallPages("cartwall.json", bundle.Cartwall)
        }

		w.WriteHeader(http.StatusOK)
	})
    
    mux.HandleFunc("/api/logs", func(w http.ResponseWriter, r *http.Request) {
        if r.Method == http.MethodDelete {
            appConsole.Clear()
            w.WriteHeader(http.StatusNoContent)
            return
        }
        w.Header().Set("Content-Type", "application/json")
        _ = json.NewEncoder(w).Encode(appConsole.GetLines())
    })
    
	// Add a Streaming Media URL into a Category
	mux.HandleFunc("/api/manage/streams", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			URL         string  `json:"url"`
			Title       string  `json:"title"`
			Artist      string  `json:"artist"`
			CategoryID  int     `json:"category_id"`
			Category    string  `json:"category"`
			DurationSec float64 `json:"duration_sec"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		cleanURL := strings.TrimSpace(body.URL)
		if !isStreamURL(cleanURL) {
			http.Error(w, "URL must start with http:// or https://", http.StatusBadRequest)
			return
		}
        body.CategoryID = resolveOrCreateCategoryID(db, body.CategoryID, body.Category)
		if body.DurationSec <= 0 {
			body.DurationSec = 3600 // default 1 hour max cutoff
		}
		title := strings.TrimSpace(body.Title)
		if title == "" {
			title = cleanURL
		}
		artist := strings.TrimSpace(body.Artist)
		if artist == "" {
			artist = "Live Stream"
		}

		_, err := db.Exec(`
			INSERT INTO tracks (file_path, artist, title, album, genre, duration_sec, category_id, enabled)
			VALUES (?, ?, ?, '', 'Stream', ?, ?, 1)
			ON CONFLICT(file_path) DO UPDATE SET
				artist=excluded.artist, title=excluded.title, duration_sec=excluded.duration_sec, category_id=excluded.category_id, enabled=1`,
			cleanURL, artist, title, body.DurationSec, body.CategoryID,
		)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	// Stream a local audio file to the Web UI for cue-point previewing
	mux.HandleFunc("/api/audio-preview", func(w http.ResponseWriter, r *http.Request) {
		reqPath := strings.TrimSpace(r.URL.Query().Get("path"))
		if reqPath == "" {
			http.Error(w, "path required", http.StatusBadRequest)
			return
		}
		cleanPath := filepath.Clean(reqPath)
		ext := strings.ToLower(filepath.Ext(cleanPath))
		if !audioExts[ext] {
			http.Error(w, "unsupported audio format", http.StatusBadRequest)
			return
		}
		http.ServeFile(w, r, cleanPath)
	})
    
    mux.HandleFunc("/stream.mp3", globalStreamer.ServeHTTP)

    mux.HandleFunc("/api/stream/status", func(w http.ResponseWriter, r *http.Request) {
        w.Header().Set("Content-Type", "application/json")
        _ = json.NewEncoder(w).Encode(globalStreamer.Stats(r.Host))
    })
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func restartSelf(db *sql.DB, engine *PlayerEngine) {
	fmt.Println("[System] Restarting GoRadio...")
	globalStreamer.Stop()
	if engine != nil {
		engine.Stop()
	}
	if db != nil {
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = db.Close()
	}

	exe, err := os.Executable()
	if err == nil {
		cmd := exec.Command(exe, os.Args[1:]...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin
		_ = cmd.Start()
	}
	os.Exit(0)
}
