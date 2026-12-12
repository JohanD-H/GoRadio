package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"time"
)

type RotationStep struct {
	CategoryID      int
	CategoryName    string
	SelectionMode   string
	ArtistRepeatMin int
	TrackRepeatMin  int
}

func getActiveRotationSteps(db *sql.DB) ([]RotationStep, error) {
	rows, err := db.Query(`
		SELECT rs.category_id, c.name, rs.selection_mode, rs.artist_repeat_min, rs.track_repeat_min
		FROM rotation_steps rs
		JOIN rotations r ON rs.rotation_id = r.id
		JOIN categories c ON rs.category_id = c.id
		WHERE r.active = 1
		ORDER BY rs.step_order ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var steps []RotationStep
	for rows.Next() {
		var s RotationStep
		if err := rows.Scan(&s.CategoryID, &s.CategoryName, &s.SelectionMode, &s.ArtistRepeatMin, &s.TrackRepeatMin); err == nil {
			steps = append(steps, s)
		}
	}
	return steps, nil
}

func pickTrackForStep(db *sql.DB, step RotationStep) (id int, path, artist, title string, duration float64, err error) {
	orderClause := "ORDER BY RANDOM()"
	switch step.SelectionMode {
	case "least_recently_played":
		orderClause = "ORDER BY last_played ASC NULLS FIRST, RANDOM()"
	case "least_played":
		orderClause = "ORDER BY play_count ASC, RANDOM()"
	}

	query := fmt.Sprintf(`
		SELECT id, file_path, artist, title, duration_sec FROM tracks
		WHERE enabled = 1
		  AND category_id = ?
		  AND (last_played IS NULL OR last_played < datetime('now', '-' || ? || ' minutes'))
		  AND artist NOT IN (
			  SELECT DISTINCT t.artist FROM play_history h
			  JOIN tracks t ON h.track_id = t.id
			  WHERE h.played_at > datetime('now', '-' || ? || ' minutes')
		  )
		%s LIMIT 1
	`, orderClause)

	err = db.QueryRow(query, step.CategoryID, step.TrackRepeatMin, step.ArtistRepeatMin).Scan(&id, &path, &artist, &title, &duration)

	if err == sql.ErrNoRows {
		fallback := fmt.Sprintf(`SELECT id, file_path, artist, title, duration_sec FROM tracks WHERE enabled = 1 AND category_id = ? %s LIMIT 1`, orderClause)
		err = db.QueryRow(fallback, step.CategoryID).Scan(&id, &path, &artist, &title, &duration)
	}
	if err == sql.ErrNoRows {
		anyTrack := fmt.Sprintf(`SELECT id, file_path, artist, title, duration_sec FROM tracks WHERE enabled = 1 %s LIMIT 1`, orderClause)
		err = db.QueryRow(anyTrack).Scan(&id, &path, &artist, &title, &duration)
	}
	return
}

func startPlaybackLoop(db *sql.DB, engine *PlayerEngine, deviceName string) {
	stepIndex := 0

	if deviceName != "" {
		fmt.Printf("Routing audio output to: %s\n", deviceName)
	}

	for {
		var next QueueItem
		var duration float64

		// 1. Check Priority Queue first (populated by Scheduled Events or Web UI)
		if queued, ok := engine.PopNext(); ok {
			next = queued
			if next.TrackID > 0 {
				_ = db.QueryRow(`SELECT duration_sec FROM tracks WHERE id = ?`, next.TrackID).Scan(&duration)
			}
			if duration <= 0 {
				duration = probeDuration(next.FilePath)
			}
		} else {
			// 2. Otherwise pull next track from active Rotation
			steps, err := getActiveRotationSteps(db)
			if err != nil || len(steps) == 0 {
				steps = []RotationStep{{
					CategoryID: 1, CategoryName: "Default",
					SelectionMode: "least_recently_played", ArtistRepeatMin: 60, TrackRepeatMin: 240,
				}}
			}

			if stepIndex >= len(steps) {
				stepIndex = 0
			}
			currentStep := steps[stepIndex]
			stepIndex++

			id, path, artist, title, dur, err := pickTrackForStep(db, currentStep)
			if err != nil {
				fmt.Printf("No tracks available in category '%s', waiting 5s...\n", currentStep.CategoryName)
				time.Sleep(5 * time.Second)
				continue
			}

			next = QueueItem{
				TrackID:  id,
				FilePath: path,
				Artist:   artist,
				Title:    title,
				Category: currentStep.CategoryName,
			}
			duration = dur
		}

		// 3. Update live NowPlayingState so scripts & Web UI see exact progress
		engine.mu.Lock()
		engine.current = NowPlayingState{
			IsPlaying:   true,
			TrackID:     next.TrackID,
			FilePath:    next.FilePath,
			Artist:      next.Artist,
			Title:       next.Title,
			Category:    next.Category,
			DurationSec: duration,
			StartedAt:   time.Now(),
		}
		engine.mu.Unlock()

		fmt.Printf("[%s] [%s] Now Playing: %s - %s (%.0fs)\n",
			time.Now().Format("15:04:05"), next.Category, next.Artist, next.Title, duration)

		// Log statistics if this track exists in the database
		if next.TrackID > 0 {
			_, _ = db.Exec(`INSERT INTO play_history (track_id) VALUES (?)`, next.TrackID)
			_, _ = db.Exec(`UPDATE tracks SET play_count = play_count + 1, last_played = CURRENT_TIMESTAMP WHERE id = ?`, next.TrackID)
		}

		cmd := exec.Command("ffplay", "-nodisp", "-autoexit", "-loglevel", "quiet", next.FilePath)
		if deviceName != "" {
			cmd.Env = append(os.Environ(), "SDL_AUDIO_DEVICE_NAME="+deviceName)
		}

		engine.mu.Lock()
		engine.activeCmd = cmd
		engine.mu.Unlock()

		_ = cmd.Run()

		engine.mu.Lock()
		engine.activeCmd = nil
		engine.current.IsPlaying = false
		engine.mu.Unlock()
	}
}

// Helper for standalone files injected by event scripts that aren't in SQLite
func probeDuration(path string) float64 {
	cmd := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path)
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	var data ffprobeOutput
	if json.Unmarshal(out, &data) == nil {
		d, _ := strconv.ParseFloat(data.Format.Duration, 64)
		return d
	}
	return 0
}
