package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

type RotationStep struct {
	CategoryID      int
	CategoryName    string
	SelectionMode   string
	ArtistRepeatMin int
	TitleRepeatMin  int
	TrackRepeatMin  int
	CustomSQL       string
}

func buildSilenceFilter(cfg AppConfig) string {
	if !cfg.TrimStartSilence && !cfg.TrimEndSilence {
		return ""
	}
	thresh := cfg.SilenceThresholdDB
	if thresh >= 0 {
		thresh = -50
	}

	var parts []string
	if cfg.TrimStartSilence {
		parts = append(parts, fmt.Sprintf("start_periods=1:start_duration=0.05:start_threshold=%ddB", thresh))
	}
	if cfg.TrimEndSilence {
		parts = append(parts, fmt.Sprintf("stop_periods=1:stop_duration=0.5:stop_threshold=%ddB", thresh))
	}
	return "silenceremove=" + strings.Join(parts, ":")
}

func getActiveRotationSteps(db *sql.DB) ([]RotationStep, error) {
	rows, err := db.Query(`
		SELECT rs.category_id, c.name, rs.selection_mode,
		       rs.artist_repeat_min, COALESCE(rs.title_repeat_min, 120), rs.track_repeat_min,
		       COALESCE(rs.custom_sql, '')
		FROM rotation_steps rs
		JOIN rotations r ON rs.rotation_id = r.id
		JOIN categories c ON rs.category_id = c.id
		WHERE r.active = 1
		ORDER BY rs.step_order ASC
	`)
	if err != nil {
		fmt.Printf("[Rotation Query Error] %v\n", err)
		return nil, err
	}
	defer rows.Close()

	var steps []RotationStep
	for rows.Next() {
		var s RotationStep
		if err := rows.Scan(&s.CategoryID, &s.CategoryName, &s.SelectionMode, &s.ArtistRepeatMin, &s.TitleRepeatMin, &s.TrackRepeatMin, &s.CustomSQL); err != nil {
			fmt.Printf("[Rotation Scan Error] %v\n", err)
			continue
		}
		steps = append(steps, s)
	}
	return steps, nil
}

func getRecentlyPlayedArtists(db *sql.DB, minutes int, splitMulti bool) map[string]bool {
	blocked := make(map[string]bool)
	if minutes <= 0 {
		return blocked
	}

	rows, err := db.Query(`
		SELECT DISTINCT t.artist FROM play_history h
		JOIN tracks t ON h.track_id = t.id
		WHERE h.played_at > datetime('now', '-' || ? || ' minutes')
	`, minutes)
	if err != nil {
		return blocked
	}
	defer rows.Close()

	for rows.Next() {
		var rawArtist string
		if rows.Scan(&rawArtist) == nil {
			for _, a := range extractArtists(rawArtist, splitMulti) {
				blocked[a] = true
			}
		}
	}
	return blocked
}

func pickTrackForStep(db *sql.DB, step RotationStep) (id int, path, artist, title string, duration float64, err error) {
	splitMulti := loadConfig("config.json").SplitMultiArtists
	blockedArtists := getRecentlyPlayedArtists(db, step.ArtistRepeatMin, splitMulti)

	if step.SelectionMode == "custom_sql" && strings.TrimSpace(step.CustomSQL) != "" {
		rows, qErr := db.Query(step.CustomSQL)
		if qErr != nil {
			fmt.Printf("[Custom SQL Error] %v\n", qErr)
		} else {
			defer rows.Close()
			for rows.Next() {
				var cID int
				var cPath, cArtist, cTitle string
				var cDur float64
				if rows.Scan(&cID, &cPath, &cArtist, &cTitle, &cDur) != nil {
					continue
				}
				var ok int
				errCheck := db.QueryRow(`
					SELECT 1 FROM tracks
					WHERE id = ? AND enabled = 1
					  AND (last_played IS NULL OR last_played < datetime('now', '-' || ? || ' minutes'))
					  AND LOWER(TRIM(title)) NOT IN (
						  SELECT DISTINCT LOWER(TRIM(t.title)) FROM play_history h
						  JOIN tracks t ON h.track_id = t.id
						  WHERE h.played_at > datetime('now', '-' || ? || ' minutes')
					  )
					  AND (LOWER(TRIM(artist)) || '|' || LOWER(TRIM(title))) NOT IN (
						  SELECT DISTINCT (LOWER(TRIM(t.artist)) || '|' || LOWER(TRIM(t.title))) FROM play_history h
						  JOIN tracks t ON h.track_id = t.id
						  WHERE h.played_at > datetime('now', '-' || ? || ' minutes')
					  )
				`, cID, step.TrackRepeatMin, step.TitleRepeatMin, step.TrackRepeatMin).Scan(&ok)
				if errCheck != nil {
					continue
				}
				conflict := false
				for _, a := range extractArtists(cArtist, splitMulti) {
					if blockedArtists[a] {
						conflict = true
						break
					}
				}
				if !conflict {
					return cID, cPath, cArtist, cTitle, cDur, nil
				}
			}
		}
	}

	orderClause := "ORDER BY RANDOM()"
	switch step.SelectionMode {
	case "least_recently_played":
		orderClause = "ORDER BY last_played ASC NULLS FIRST, RANDOM()"
	case "least_played":
		orderClause = "ORDER BY play_count ASC, RANDOM()"
	}

	splitMulti = loadConfig("config.json").SplitMultiArtists
	blockedArtists = getRecentlyPlayedArtists(db, step.ArtistRepeatMin, splitMulti)

	query := fmt.Sprintf(`
		SELECT id, file_path, artist, title, duration_sec FROM tracks
		WHERE enabled = 1
		  AND category_id = ?
		  AND (last_played IS NULL OR last_played < datetime('now', '-' || ? || ' minutes'))
		  AND LOWER(TRIM(title)) NOT IN (
			  SELECT DISTINCT LOWER(TRIM(t.title)) FROM play_history h
			  JOIN tracks t ON h.track_id = t.id
			  WHERE h.played_at > datetime('now', '-' || ? || ' minutes')
		  )
		  AND (LOWER(TRIM(artist)) || '|' || LOWER(TRIM(title))) NOT IN (
			  SELECT DISTINCT (LOWER(TRIM(t.artist)) || '|' || LOWER(TRIM(t.title))) FROM play_history h
			  JOIN tracks t ON h.track_id = t.id
			  WHERE h.played_at > datetime('now', '-' || ? || ' minutes')
		  )
		%s LIMIT 30
	`, orderClause)

	rows, qErr := db.Query(query, step.CategoryID, step.TrackRepeatMin, step.TitleRepeatMin, step.TrackRepeatMin)
	if qErr == nil {
		defer rows.Close()
		for rows.Next() {
			var cID int
			var cPath, cArtist, cTitle string
			var cDur float64
			if rows.Scan(&cID, &cPath, &cArtist, &cTitle, &cDur) == nil {
				conflict := false
				for _, a := range extractArtists(cArtist, splitMulti) {
					if blockedArtists[a] {
						conflict = true
						break
					}
				}
				if !conflict {
					return cID, cPath, cArtist, cTitle, cDur, nil
				}
			}
		}
	}

	fallback := fmt.Sprintf(`SELECT id, file_path, artist, title, duration_sec FROM tracks WHERE enabled = 1 AND category_id = ? %s LIMIT 1`, orderClause)
	err = db.QueryRow(fallback, step.CategoryID).Scan(&id, &path, &artist, &title, &duration)

	if err == sql.ErrNoRows {
		anyTrack := fmt.Sprintf(`SELECT id, file_path, artist, title, duration_sec FROM tracks WHERE enabled = 1 %s LIMIT 1`, orderClause)
		err = db.QueryRow(anyTrack).Scan(&id, &path, &artist, &title, &duration)
	}
	return
}

func startPlaybackLoop(db *sql.DB, engine *PlayerEngine, deviceName string) {
	stepIndex := 0
	announcer := &Announcer{}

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
					SelectionMode: "least_recently_played", ArtistRepeatMin: 60, TrackRepeatMin: 240, TitleRepeatMin: 120,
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

		// Verify file still exists on disk before logging or playing
		if _, err := os.Stat(next.FilePath); errors.Is(err, os.ErrNotExist) {
			fmt.Printf("[%s] [MISSING FILE] Disabling track: %s\n", time.Now().Format("15:04:05"), next.FilePath)
			if next.TrackID > 0 {
				_, _ = db.Exec(`UPDATE tracks SET enabled = 0 WHERE id = ?`, next.TrackID)
			}
			continue
		}

		appCfg := loadConfig("config.json")
		preWav, preMode, duckVol := announcer.BuildPreAnnouncement(next, appCfg)

		// 1. "separate" mode: play pre-announcement cleanly before the song starts
		if preWav != "" && preMode != "overlay" {
			engine.PlayClips([]QueueItem{{FilePath: preWav}}, deviceName, engine.GetMasterVolume())
			preWav = ""
		}

		// 2. Update live NowPlayingState
		engine.mu.Lock()
		engine.skipRequested = false
		engine.current = NowPlayingState{
			IsPlaying:   true,
			TrackID:     next.TrackID,
			FilePath:    next.FilePath,
			Artist:      next.Artist,
			Title:       next.Title,
			Category:    next.Category,
			DurationSec: duration,
			SeekOffset:  0,
			StartedAt:   time.Now(),
		}
		engine.mu.Unlock()

		fmt.Printf("[%s] [%s] Now Playing: %s - %s (%.0fs)\n",
			time.Now().Format("15:04:05"), next.Category, next.Artist, next.Title, duration)

		if next.TrackID > 0 {
			_, _ = db.Exec(`INSERT INTO play_history (track_id) VALUES (?)`, next.TrackID)
			_, _ = db.Exec(`UPDATE tracks SET play_count = play_count + 1, last_played = CURRENT_TIMESTAMP WHERE id = ?`, next.TrackID)
		}

		// Inner loop handles Pause / Resume via SeekOffset; Volume & Ducking happen live inside the backend!
		for {
			if engine.IsPaused() {
				time.Sleep(200 * time.Millisecond)
				continue
			}

			engine.mu.Lock()
			offset := engine.current.SeekOffset
			engine.current.StartedAt = time.Now()
			backend := newAudioBackend(appCfg.PlayerBackend)
			engine.backend = backend
			engine.mu.Unlock()

			silenceAF := ""
			if next.TrackID > 0 {
				silenceAF = buildSilenceFilter(appCfg)
			}

			overlayPath := ""
			var wavDur float64
			if offset <= 0.5 && preWav != "" && preMode == "overlay" {
				overlayPath = preWav
				wavDur = probeDuration(preWav)
				if wavDur <= 0 {
					wavDur = 4.0
				}
				preWav = "" // consume overlay so pause/resume doesn't replay it
			}
			if err := backend.Play(next.FilePath, offset, silenceAF, overlayPath, wavDur, duckVol, deviceName, engine.GetEffectiveVolume); err != nil {
				fmt.Printf("[Playback Error] %v\n", err)
			}

			engine.mu.Lock()
			engine.backend = nil
			wasPaused := engine.paused
			wasStopped := !engine.current.IsPlaying
			engine.mu.Unlock()

			if wasStopped || !wasPaused {
				break
			}
		}

		engine.mu.Lock()
		engine.current.IsPlaying = false
		engine.duckVol = -1
		engine.mu.Unlock()

		if postWav := announcer.BuildPostAnnouncement(next, appCfg); postWav != "" {
			engine.PlayClips([]QueueItem{{FilePath: postWav}}, deviceName, engine.GetMasterVolume())
		}
	}
}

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

