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
	"sync/atomic"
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

type prefetchedTrack struct {
	item     QueueItem
	duration float64
	preWav   string
	preMode  string
	duckVol  int
}

// 1. In isMusicTrack:
func isMusicTrack(item QueueItem, dur float64) bool {
	if isStreamURL(item.FilePath) || isLineInURI(item.FilePath) {
		return false
	}
	
    if item.TrackID <= 0 {
		return false // Weather reports, SayTime, and scripted voiceovers never crossfade
	}
	cat := strings.ToLower(strings.TrimSpace(item.Category))
    if strings.Contains(cat, "jingle") || strings.Contains(cat, "weather") || strings.Contains(cat, "news") || strings.Contains(cat, "sweeper") || strings.Contains(cat, "promo") {
        return false
    }
	return dur >= 15.0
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

func appendFadeFilter(baseAF string, fadeInSec float64) string {
	if fadeInSec <= 0 {
		return baseAF
	}
	fade := fmt.Sprintf("afade=t=in:st=0:d=%.2f", fadeInSec)
	if baseAF == "" {
		return fade
	}
	return baseAF + "," + fade
}

var eqFrequencies = []int{31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000}

func buildEQFilter(cfg AppConfig) (string, bool) {
	if !cfg.EQEnabled || len(cfg.EQBands) == 0 {
		return "", false
	}
	var parts []string
	hasBoost := false
	for i, freq := range eqFrequencies {
		if i >= len(cfg.EQBands) {
			break
		}
		g := cfg.EQBands[i]
		if g == 0 {
			continue
		}
		if g > 12 {
			g = 12
		} else if g < -12 {
			g = -12
		}
		if g > 0 {
			hasBoost = true
		}
		parts = append(parts, fmt.Sprintf("equalizer=f=%d:t=q:w=1.41:g=%.1f", freq, g))
	}
	return strings.Join(parts, ","), hasBoost
}

func appendOutputGain(baseAF string, gainDB float64) string {
	eqFilter, hasBoost := buildEQFilter(loadConfig("config.json"))
	if eqFilter != "" {
		if baseAF == "" {
			baseAF = eqFilter
		} else {
			baseAF = baseAF + "," + eqFilter
		}
	}

	if gainDB <= 0 {
		if hasBoost {
			limiter := "alimiter=limit=0.98:attack=2:release=40"
			if baseAF == "" {
				return limiter
			}
			return baseAF + "," + limiter
		}
		return baseAF
	}
	if gainDB > 24 {
		gainDB = 24
	}
	gainFilter := fmt.Sprintf("volume=%.1fdB,alimiter=limit=0.98:attack=2:release=40", gainDB)
	if baseAF == "" {
		return gainFilter
	}
	return baseAF + "," + gainFilter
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

// 2. In pickNextQueueItem:
func pickNextQueueItem(db *sql.DB, engine *PlayerEngine, stepIndex *int, autoPlay bool) (QueueItem, float64, bool) {
	if queued, ok := engine.PopNext(); ok {
		duration := queued.DurationSec
		if duration <= 0 && queued.TrackID > 0 {
			_ = db.QueryRow(`SELECT duration_sec FROM tracks WHERE id = ?`, queued.TrackID).Scan(&duration)
		}
		isLive := isStreamURL(queued.FilePath) || isLineInURI(queued.FilePath)
		if duration <= 0 && !isLive {
			duration = probeDuration(queued.FilePath)
		}
		if duration <= 0 && !isLive {
			duration = probeDuration(queued.FilePath)
		}
		if queued.EndSec > queued.StartSec {
			duration = queued.EndSec - queued.StartSec
		} else if queued.StartSec > 0 && duration > queued.StartSec {
			duration = duration - queued.StartSec
		}
		return queued, duration, true
	}

	// Priority queue is empty: stop here if Auto-Play is Off
	if !autoPlay {
		return QueueItem{}, 0, false
	}

	steps, err := getActiveRotationSteps(db)
	if err != nil || len(steps) == 0 {
		steps = []RotationStep{{
			CategoryID: 1, CategoryName: "Default",
			SelectionMode: "least_recently_played", ArtistRepeatMin: 60, TrackRepeatMin: 240, TitleRepeatMin: 120,
		}}
	}

	if *stepIndex >= len(steps) {
		*stepIndex = 0
	}
	currentStep := steps[*stepIndex]
	*stepIndex++

	id, path, artist, title, dur, err := pickTrackForStep(db, currentStep)
	if err != nil {
		fmt.Printf("No tracks available in category '%s', waiting 5s...\n", currentStep.CategoryName)
		return QueueItem{}, 0, false
	}

	return QueueItem{
		TrackID:  id,
		FilePath: path,
		Artist:   artist,
		Title:    title,
		Category: currentStep.CategoryName,
	}, dur, true
}

func fadeOutAndStop(engine *PlayerEngine, oldBackend AudioBackend, fadeScale *atomic.Int64, fadeSec float64) {
	steps := 20
	if fadeSec <= 0 {
		fadeSec = 4.0
	}
	stepDur := time.Duration((fadeSec*1000)/float64(steps)) * time.Millisecond
	for i := steps - 1; i >= 0; i-- {
		time.Sleep(stepDur)
		fadeScale.Store(int64((i * 100) / steps))
	}
	oldBackend.Stop()
	engine.mu.Lock()
	if engine.fadingBackend == oldBackend {
		engine.fadingBackend = nil
	}
	engine.mu.Unlock()
}

func startPlaybackLoop(db *sql.DB, engine *PlayerEngine, deviceName string) {
	stepIndex := 0
	announcer := &Announcer{}
	var prefetched *prefetchedTrack
	incomingFadeSec := 0.0

	if deviceName != "" {
		fmt.Printf("Routing audio output to: %s\n", deviceName)
	}

	for {
		var next QueueItem
		var duration float64
		var preWav, preMode string
		var duckVol int
		appCfg := loadConfig("config.json")

		if prefetched != nil && !engine.HasQueuedItems() {
			next = prefetched.item
			duration = prefetched.duration
			preWav = prefetched.preWav
			preMode = prefetched.preMode
			duckVol = prefetched.duckVol
			prefetched = nil
		} else {
			prefetched = nil
			var ok bool
			next, duration, ok = pickNextQueueItem(db, engine, &stepIndex, appCfg.AutoPlay)
			if !ok {
				time.Sleep(500 * time.Millisecond)
				continue
			}

			if !isStreamURL(next.FilePath) && !isLineInURI(next.FilePath) {
				// Verify file still exists on disk before logging or playing
				if _, err := os.Stat(next.FilePath); errors.Is(err, os.ErrNotExist) {
					fmt.Printf("[%s] [MISSING FILE] Disabling track: %s\n", time.Now().Format("15:04:05"), next.FilePath)
					if next.TrackID > 0 {
						_, _ = db.Exec(`UPDATE tracks SET enabled = 0 WHERE id = ?`, next.TrackID)
					}
					continue
				}
			}
			preWav, preMode, duckVol = announcer.BuildPreAnnouncement(next, appCfg)
		}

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
			StartSec:    next.StartSec,
			SeekOffset:  next.StartSec,
			StartedAt:   time.Now(),
		}
		engine.mu.Unlock()

		fmt.Printf("[%s] [%s] Now Playing: %s - %s (%.0fs)\n",
			time.Now().Format("15:04:05"), next.Category, next.Artist, next.Title, duration)
        
        globalStreamer.UpdateMetadata(next.Artist, next.Title)

		if next.TrackID > 0 {
			_, _ = db.Exec(`INSERT INTO play_history (track_id) VALUES (?)`, next.TrackID)
			_, _ = db.Exec(`UPDATE tracks SET play_count = play_count + 1, last_played = CURRENT_TIMESTAMP WHERE id = ?`, next.TrackID)
		}

		var crossfadeTriggered atomic.Bool

        // Inner loop handles Pause / Resume via SeekOffset; Volume, Ducking & Crossfade happen live!
		for {
			if engine.IsPaused() {
				time.Sleep(200 * time.Millisecond)
				continue
			}

			engine.mu.Lock()
			skippedWhilePaused := engine.skipRequested
			engine.mu.Unlock()
			if skippedWhilePaused {
				break
			}

			var fadeScale atomic.Int64
			fadeScale.Store(100)

			engine.mu.Lock()
			offset := engine.current.SeekOffset
			engine.current.StartedAt = time.Now()
			backend := newAudioBackend(appCfg.PlayerBackend)
			engine.backend = backend
			engine.mu.Unlock()

			isInitialStart := offset <= next.StartSec+0.05

			silenceAF := ""
			if next.TrackID > 0 {
				silenceAF = buildSilenceFilter(appCfg)
			}
			if isInitialStart && incomingFadeSec > 0 {
				silenceAF = appendFadeFilter(silenceAF, incomingFadeSec)
				incomingFadeSec = 0
			}
			silenceAF = appendOutputGain(silenceAF, appCfg.OutputGainDB)

			overlayPath := ""
			var wavDur float64
			if isInitialStart && preWav != "" && preMode == "overlay" {
				overlayPath = preWav
				wavDur = probeDuration(preWav)
				if wavDur <= 0 {
					wavDur = 4.0
				}
				preWav = "" // consume overlay so pause/resume doesn't replay it
			}

			// Start crossfade watcher when enabled and current track is music
			watchStopCh := make(chan struct{})
			cfSec := appCfg.CrossfadeSec
			if cfSec > 0 && isMusicTrack(next, duration) {
				go func(curBackend AudioBackend, scalePtr *atomic.Int64, fadeWindow float64) {
					ticker := time.NewTicker(250 * time.Millisecond)
					defer ticker.Stop()
					for {
						select {
						case <-watchStopCh:
							return
						case <-ticker.C:
							st := engine.GetState()
							if !st.IsPlaying || st.IsPaused || st.RemainingSec > fadeWindow || st.RemainingSec <= 0.2 {
								continue
							}

							// Do not crossfade into another song if Auto-Play was turned off
							if !loadConfig("config.json").AutoPlay {
								return
							}

							// If a post-announcement is due for the current track, skip crossfade so it plays cleanly
							annCfg := loadAnnouncements("announcements.json")
							postDue := annCfg.Enabled && annCfg.PostEveryN > 0 && len(annCfg.Post) > 0 &&
								announcer.isCategoryAllowed(next.Category, annCfg.Categories) &&
								((announcer.postCounter+1)%annCfg.PostEveryN == 0)
							if postDue {
								return
							}

							// Peek at next track; only crossfade if queued or Auto-Play is ON
							latestCfg := loadConfig("config.json")
							cand, candDur, ok := pickNextQueueItem(db, engine, &stepIndex, latestCfg.AutoPlay)
							if !ok {
								return
							}

							if !isStreamURL(cand.FilePath) && !isLineInURI(cand.FilePath) {
								if _, err := os.Stat(cand.FilePath); errors.Is(err, os.ErrNotExist) {
									if cand.TrackID > 0 {
										_, _ = db.Exec(`UPDATE tracks SET enabled = 0 WHERE id = ?`, cand.TrackID)
									}
									return
								}
							}

							cPreWav, cPreMode, cDuckVol := announcer.BuildPreAnnouncement(cand, latestCfg)
							prefetched = &prefetchedTrack{
								item:     cand,
								duration: candDur,
								preWav:   cPreWav,
								preMode:  cPreMode,
								duckVol:  cDuckVol,
							}

							// If next track requires a "separate" spoken intro or is a jingle/weather report, let current track finish cleanly
							if (cPreWav != "" && cPreMode != "overlay") || !isMusicTrack(cand, candDur) {
								return
							}

							if crossfadeTriggered.CompareAndSwap(false, true) {
								incomingFadeSec = fadeWindow
								engine.mu.Lock()
								if engine.backend == curBackend {
									engine.fadingBackend = curBackend
									engine.backend = nil
								}
								engine.mu.Unlock()

								go fadeOutAndStop(engine, curBackend, scalePtr, fadeWindow)
							}
							return
						}
					}
				}(backend, &fadeScale, cfSec)
			}

			getScaledVol := func() int {
				base := engine.GetEffectiveVolume()
				sc := int(fadeScale.Load())
				if sc >= 100 {
					return base
				}
				if sc <= 0 {
					return 0
				}
				return (base * sc) / 100
			}

			var streamTimer *time.Timer
			if (isStreamURL(next.FilePath) || isLineInURI(next.FilePath)) && duration > 0 {
				streamTimer = time.AfterFunc(time.Duration(duration*float64(time.Second)), func() {
					fmt.Printf("[%s] [Live Cutoff] Reached %.0fs limit for %s\n", time.Now().Format("15:04:05"), duration, next.Title)
					backend.Stop()
				})
			}

			playDoneCh := make(chan error, 1)
			go func() {
				// 2. Pass next.EndSec right after offset
				playDoneCh <- backend.Play(next.FilePath, offset, next.EndSec, silenceAF, appCfg.OutputGainDB, overlayPath, wavDur, duckVol, deviceName, getScaledVol)
			}()

			// Wait either for natural playback end OR for crossfade handoff to Song B
			overrunTicks := 0
			for {
				select {
				case err := <-playDoneCh:
					close(watchStopCh)
					if err != nil && !crossfadeTriggered.Load() {
						fmt.Printf("[Playback Error] %v\n", err)
					}
					goto PlaybackFinished
				case <-time.After(100 * time.Millisecond):
					if crossfadeTriggered.Load() {
						close(watchStopCh)
						goto PlaybackFinished
					}
					st := engine.GetState()
					if st.IsPlaying && !st.IsPaused && st.DurationSec > 0 && st.RemainingSec <= 0 {
						overrunTicks++
						if overrunTicks >= 50 { // 5.0 seconds past -0:00
							fmt.Printf("[%s] [WATCHDOG] Track '%s - %s' stalled at -0:00; forcing backend stop and advancing\n",
								time.Now().Format("15:04:05"), next.Artist, next.Title)
							backend.Stop()
							close(watchStopCh)
							goto PlaybackFinished
						}
					} else {
						overrunTicks = 0
					}
				}
			}

		PlaybackFinished:
			if streamTimer != nil {
				streamTimer.Stop()
			}
			engine.mu.Lock()
			if engine.backend == backend {
				engine.backend = nil
			}
			wasPaused := engine.paused
			wasStopped := !engine.current.IsPlaying || engine.skipRequested

			// 3. If Loop is enabled on a solo cue/event, reset SeekOffset to next.StartSec and repeat!
			shouldLoop := next.Loop && !wasStopped && !wasPaused && !crossfadeTriggered.Load()
			if shouldLoop {
				engine.current.SeekOffset = next.StartSec
			}
			engine.mu.Unlock()

			if shouldLoop {
				continue
			}
			if crossfadeTriggered.Load() || wasStopped || !wasPaused {
				break
			}
		}

		engine.mu.Lock()
		engine.current.IsPlaying = false
		engine.mu.Unlock()

		// Only play post-announcement when we didn't crossfade into the next song
		if !crossfadeTriggered.Load() {
			if postWav := announcer.BuildPostAnnouncement(next, appCfg); postWav != "" {
				engine.PlayClips([]QueueItem{{FilePath: postWav}}, deviceName, engine.GetMasterVolume())
			}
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
