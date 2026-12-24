package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
    "os"
	"os/exec"
    "path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type ScriptScanAction struct {
	Directory string `json:"directory"`
	Category  string `json:"category"`
	Clean     bool   `json:"clean"`
}

type ScriptEventToggle struct {
	ID      int    `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Enabled bool   `json:"enabled"`
}

type ScriptSeparationUpdate struct {
	RotationName    string `json:"rotation_name"`     // blank = currently active rotation
	CategoryName    string `json:"category_name"`     // blank = all steps in that rotation
	ArtistRepeatMin *int   `json:"artist_repeat_min"` // pointer so 0 is valid & omitted means unchanged
	TitleRepeatMin  *int   `json:"title_repeat_min"`
	TrackRepeatMin  *int   `json:"track_repeat_min"`
}

type ScriptSilenceUpdate struct {
	TrimStart   *bool `json:"trim_start,omitempty"`
	TrimEnd     *bool `json:"trim_end,omitempty"`
	ThresholdDB *int  `json:"threshold_db,omitempty"`
}

type ScriptResponse struct {
	Action           string                  `json:"action"`
	SwitchRotation   string                  `json:"switch_rotation"`
	Tracks           []QueueItem             `json:"tracks"`
	Scan             *ScriptScanAction       `json:"scan,omitempty"`
	ToggleEvents     []ScriptEventToggle     `json:"toggle_events,omitempty"`
	Announcements    *bool                   `json:"announcements,omitempty"`
	UpdateSeparation *ScriptSeparationUpdate `json:"update_separation,omitempty"`
	Silence          *ScriptSilenceUpdate    `json:"silence,omitempty"`
	OutputGainDB     *float64                `json:"output_gain_db,omitempty"`
}

type ScheduledEvent struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	ScheduleType  string `json:"schedule_type"`
	ScheduleValue string `json:"schedule_value"`
	ActionType    string `json:"action_type"`
	ActionParam   string `json:"action_param"`
	Enabled       bool   `json:"enabled"`
}

type NextEventInfo struct {
	Names      []string `json:"names"`
	NextRunAt  string   `json:"next_run_at"`
	SecondsIn  int      `json:"seconds_in"`
}

func getNextScheduledEvents(db *sql.DB) NextEventInfo {
	rows, err := db.Query(`
		SELECT id, name, schedule_type, schedule_value, action_type, action_param, enabled
		FROM events WHERE enabled = 1
	`)
	if err != nil {
		return NextEventInfo{}
	}
	defer rows.Close()

	var events []ScheduledEvent
	for rows.Next() {
		var ev ScheduledEvent
		var en int
		if rows.Scan(&ev.ID, &ev.Name, &ev.ScheduleType, &ev.ScheduleValue, &ev.ActionType, &ev.ActionParam, &en) == nil {
			ev.Enabled = en == 1
			events = append(events, ev)
		}
	}
	if len(events) == 0 {
		return NextEventInfo{}
	}

	now := time.Now()
	startMin := now.Truncate(time.Minute).Add(time.Minute)

	// Check next 45 days minute-by-minute (~64,800 iterations, < 2ms in Go)
	maxMins := 45 * 24 * 60
	for i := 0; i < maxMins; i++ {
		cand := startMin.Add(time.Duration(i) * time.Minute)
		var matched []string
		for _, ev := range events {
			if isEventDue(cand, ev.ScheduleType, ev.ScheduleValue) {
				matched = append(matched, ev.Name)
			}
		}
		if len(matched) > 0 {
			dayLabel := cand.Format("Mon, Jan 2")
			if cand.Format("2006-01-02") == now.Format("2006-01-02") {
				dayLabel = "Today"
			} else if cand.Format("2006-01-02") == now.AddDate(0, 0, 1).Format("2006-01-02") {
				dayLabel = "Tomorrow"
			}
			secs := int(cand.Sub(now).Seconds())
			if secs < 0 {
				secs = 0
			}
			return NextEventInfo{
				Names:     matched,
				NextRunAt: fmt.Sprintf("%s at %s", dayLabel, cand.Format("15:04")),
				SecondsIn: secs,
			}
		}
	}
	return NextEventInfo{}
}

func applyOutputGainUpdate(gainDB float64) float64 {
	if gainDB < 0 {
		gainDB = 0
	}
	if gainDB > 24 {
		gainDB = 24
	}
	cfg := loadConfig("config.json")
	cfg.OutputGainDB = gainDB
	saveConfig("config.json", cfg)
	return gainDB
}

func applySilenceUpdate(upd ScriptSilenceUpdate) {
	cfg := loadConfig("config.json")
	if upd.TrimStart != nil {
		cfg.TrimStartSilence = *upd.TrimStart
	}
	if upd.TrimEnd != nil {
		cfg.TrimEndSilence = *upd.TrimEnd
	}
	if upd.ThresholdDB != nil && *upd.ThresholdDB < 0 {
		cfg.SilenceThresholdDB = *upd.ThresholdDB
	}
	saveConfig("config.json", cfg)
}

func startEventScheduler(db *sql.DB, engine *PlayerEngine) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	lastTriggeredMinute := ""

	for now := range ticker.C {
		minuteKey := now.Format("2006-01-02 15:04")
		if now.Second() != 0 || minuteKey == lastTriggeredMinute {
			continue
		}
		lastTriggeredMinute = minuteKey

		rows, err := db.Query(`
			SELECT id, name, COALESCE(schedule_type, 'daily'), COALESCE(schedule_value, ''),
			       COALESCE(action_type, 'script'), COALESCE(action_param, ''), enabled
			FROM events WHERE enabled = 1 ORDER BY id ASC
		`)
		if err != nil {
			continue
		}

		var dueEvents []ScheduledEvent
		for rows.Next() {
			var ev ScheduledEvent
			if rows.Scan(&ev.ID, &ev.Name, &ev.ScheduleType, &ev.ScheduleValue, &ev.ActionType, &ev.ActionParam, &ev.Enabled) == nil {
				if isEventDue(now, ev.ScheduleType, ev.ScheduleValue) {
					dueEvents = append(dueEvents, ev)
				}
			}
		}
		rows.Close()

		if len(dueEvents) > 0 {
			go func(events []ScheduledEvent) {
				for i, ev := range events {
					if i > 0 {
						time.Sleep(3 * time.Second)
					}
					executeEvent(db, engine, ev)
				}
			}(dueEvents)
		}
	}
}

func isEventDue(now time.Time, schedType, schedVal string) bool {
	hhmm := now.Format("15:04")
	mm := now.Format("04")

	switch schedType {
	case "interval":
		cleaned := strings.TrimPrefix(strings.TrimSpace(schedVal), ":")
		mins, err := strconv.Atoi(cleaned)
		if err != nil || mins <= 0 {
			return false
		}
		totalMinsToday := now.Hour()*60 + now.Minute()
		return totalMinsToday%mins == 0

	case "hourly":
		// Accepts ":00" or "00"
		targetMin := strings.TrimPrefix(strings.TrimSpace(schedVal), ":")
		if len(targetMin) == 1 {
			targetMin = "0" + targetMin
		}
		return mm == targetMin

	case "even_hours":
		targetMin := strings.TrimPrefix(strings.TrimSpace(schedVal), ":")
		if len(targetMin) == 1 {
			targetMin = "0" + targetMin
		}
		return now.Hour()%2 == 0 && mm == targetMin

	case "odd_hours":
		targetMin := strings.TrimPrefix(strings.TrimSpace(schedVal), ":")
		if len(targetMin) == 1 {
			targetMin = "0" + targetMin
		}
		return now.Hour()%2 == 1 && mm == targetMin

	case "daily":
		return hhmm == strings.TrimSpace(schedVal)

	case "weekly":
		// Format: "Sun,Mon@08:00" or "0,1@08:00"
		parts := strings.Split(schedVal, "@")
		if len(parts) != 2 || strings.TrimSpace(parts[1]) != hhmm {
			return false
		}
		dayShort := now.Format("Mon") // "Sun", "Mon", "Tue", ...
		dayNum := strconv.Itoa(int(now.Weekday()))
		for _, d := range strings.Split(parts[0], ",") {
			d = strings.TrimSpace(d)
			if strings.EqualFold(d, dayShort) || d == dayNum {
				return true
			}
		}
		return false

	case "monthly_first":
		return now.Day() == 1 && hhmm == strings.TrimSpace(schedVal)

	case "monthly_last":
		// Tomorrow is the 1st -> today is the last day of the month (handles 28/29/30/31 automatically!)
		isLastDay := now.AddDate(0, 0, 1).Day() == 1
		return isLastDay && hhmm == strings.TrimSpace(schedVal)

	case "yearly":
		// Format: "12-25@00:01" (also tolerates "12/25/2026@00:01" if user typed a year)
		parts := strings.Split(schedVal, "@")
		if len(parts) != 2 || hhmm != strings.TrimSpace(parts[1]) {
			return false
		}
		dt := strings.ReplaceAll(strings.TrimSpace(parts[0]), "/", "-")
		if len(dt) > 5 {
			dt = dt[:5] // strip trailing -YYYY
		}
		return now.Format("01-02") == dt

	case "nth_weekday":
		// Format: "12:1:Mon@00:00" -> Month(1-12) : Nth(1-4 or -1 for Last) : Weekday(Sun..Sat) @ HH:MM
		parts := strings.Split(schedVal, "@")
		if len(parts) != 2 || hhmm != strings.TrimSpace(parts[1]) {
			return false
		}
		spec := strings.Split(parts[0], ":")
		if len(spec) != 3 {
			return false
		}
		month, _ := strconv.Atoi(strings.TrimSpace(spec[0]))
		nth, _ := strconv.Atoi(strings.TrimSpace(spec[1]))
		dayStr := strings.TrimSpace(spec[2])

		if int(now.Month()) != month || !strings.EqualFold(now.Format("Mon"), dayStr) {
			return false
		}
		if nth == -1 {
			// Last occurrence of this weekday in the month (adding 7 days enters next month)
			return now.AddDate(0, 0, 7).Month() != now.Month()
		}
		// 1st occurrence is days 1..7, 2nd is 8..14, 3rd is 15..21, 4th is 22..28
		occurrence := (now.Day()-1)/7 + 1
		return occurrence == nth

	}
	return false
}

func findFileIgnoreCase(dir, targetName string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(e.Name(), targetName) {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

func buildSayTimeQueue(dir string, targetTime time.Time) ([]QueueItem, error) {
	hr := targetTime.Hour()   // 00..23
	min := targetTime.Minute() // 00..59

	if min == 0 {
		// On the whole hour: look for HRSxx_O.mp3 (or hrs05_0.mp3 fallback)
		exactName := fmt.Sprintf("HRS%02d_O.mp3", hr)
		path := findFileIgnoreCase(dir, exactName)
		if path == "" {
			path = findFileIgnoreCase(dir, fmt.Sprintf("HRS%02d_0.mp3", hr))
		}
		if path == "" {
			return nil, fmt.Errorf("missing file %s in %s", exactName, dir)
		}
		return []QueueItem{{
			FilePath: path,
			Artist:   "Time Announcement",
			Title:    fmt.Sprintf("%02d:00", hr),
			Category: "SayTime",
		}}, nil
	}

	// Off the hour: combine HRSxx.mp3 + MINyy.mp3
	hrName := fmt.Sprintf("HRS%02d.mp3", hr)
	minName := fmt.Sprintf("MIN%02d.mp3", min)
	hrPath := findFileIgnoreCase(dir, hrName)
	minPath := findFileIgnoreCase(dir, minName)

	if hrPath == "" || minPath == "" {
		return nil, fmt.Errorf("missing %s or %s in %s", hrName, minName, dir)
	}

	return []QueueItem{
		{FilePath: hrPath, Artist: "Time Announcement", Title: fmt.Sprintf("%02d:%02d (Hour)", hr, min), Category: "SayTime"},
		{FilePath: minPath, Artist: "Time Announcement", Title: fmt.Sprintf("%02d:%02d (Min)", hr, min), Category: "SayTime"},
	}, nil
}

func executeEvent(db *sql.DB, engine *PlayerEngine, ev ScheduledEvent) {
	fmt.Printf("[%s] Executing Event: %s (%s)\n", time.Now().Format("15:04:05"), ev.Name, ev.ActionType)

	switch ev.ActionType {
	case "clean_library":
		_ = cleanMissingTracks(db)
		logEventRun(db, ev.Name, "OK", "Cleaned missing tracks from database")

	case "scan_folder":
		// ActionParam can be a plain folder path OR JSON {"directory":"...","category":"...","clean":true}
		var scanCfg ScriptScanAction
		if strings.HasPrefix(strings.TrimSpace(ev.ActionParam), "{") {
			_ = json.Unmarshal([]byte(ev.ActionParam), &scanCfg)
		} else {
			scanCfg.Directory = strings.TrimSpace(ev.ActionParam)
		}
		if scanCfg.Directory != "" {
			if scanCfg.Clean {
				_ = cleanMissingTracks(db)
			}
			_ = scanDirectory(db, scanCfg.Directory, scanCfg.Category, false)
			logEventRun(db, ev.Name, "OK", "Scanned folder: "+scanCfg.Directory)
		}

	case "switch_rotation":
		rotName := strings.TrimSpace(ev.ActionParam)
		if rotName != "" {
			_, _ = db.Exec(`UPDATE rotations SET active = 0`)
			_, _ = db.Exec(`UPDATE rotations SET active = 1 WHERE name = ?`, rotName)
			logEventRun(db, ev.Name, "OK", "Activated rotation: "+rotName)
		}

	case "play_category":
		catName := strings.TrimSpace(ev.ActionParam)
		tracks := resolveEventTracks(db, []QueueItem{{Category: catName}})
		if len(tracks) > 0 {
			engine.InsertTop(tracks)
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Queued %s - %s (%s)", tracks[0].Artist, tracks[0].Title, catName))
		} else {
			logEventRun(db, ev.Name, "ERROR", "No playable track found in category: "+catName)
		}

	case "play_file", "play_audio_solo":
		// ActionParam can be a plain file path OR JSON {"file":"...","mode":"now|next|queue"}
		var opts struct {
			File         string  `json:"file"`
			Path         string  `json:"path"`
			Mode         string  `json:"mode"` // "now" (interrupt), "next" (top of queue), or "queue" (append)
            StartSec     float64 `json:"start_sec"`
            EndSec       float64 `json:"end_sec"`
            Loop         bool    `json:"loop"`
		}
		raw := strings.TrimSpace(ev.ActionParam)
		if strings.HasPrefix(raw, "{") {
			_ = json.Unmarshal([]byte(raw), &opts)
			if opts.File == "" {
				opts.File = opts.Path
			}
		} else {
			opts.File = raw
		}
		if opts.Mode == "" {
			opts.Mode = "next"
		}
		//if err := engine.PlayStandaloneFile(opts.File, opts.Mode); err != nil {
		if err := engine.PlayStandaloneCueFile(opts.File, opts.Mode, opts.StartSec, opts.EndSec, opts.Loop); err != nil {
			logEventRun(db, ev.Name, "ERROR", err.Error())
		} else {
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Playing audio file (%s): %s", opts.Mode, filepath.Base(opts.File)))
		}

	case "play_stream":
		var opts struct {
			URL         string  `json:"url"`
			Title       string  `json:"title"`
			DurationSec float64 `json:"duration_sec"`
			Mode        string  `json:"mode"` // "now" or "next"
		}
		raw := strings.TrimSpace(ev.ActionParam)
		if strings.HasPrefix(raw, "{") {
			_ = json.Unmarshal([]byte(raw), &opts)
		} else {
			opts.URL = raw
		}
		if opts.Title == "" {
			opts.Title = ev.Name
		}
		if opts.Mode == "" {
			opts.Mode = "now"
		}
		if err := engine.PlayStreamURL(opts.URL, opts.Title, opts.DurationSec, opts.Mode); err != nil {
			logEventRun(db, ev.Name, "ERROR", err.Error())
		} else {
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Started stream (%s, %.0fs): %s", opts.Mode, opts.DurationSec, opts.URL))
		}

	case "play_linein":
		var opts struct {
			Device      string  `json:"device"`
			Title       string  `json:"title"`
			DurationSec float64 `json:"duration_sec"`
			Mode        string  `json:"mode"` // "now" or "next"
		}
		raw := strings.TrimSpace(ev.ActionParam)
		if strings.HasPrefix(raw, "{") {
			_ = json.Unmarshal([]byte(raw), &opts)
		} else {
			opts.Device = raw
		}
		if opts.Title == "" {
			opts.Title = ev.Name
		}
		if opts.Mode == "" {
			opts.Mode = "now"
		}
		if err := engine.PlayLineIn(opts.Device, opts.Title, opts.DurationSec, opts.Mode); err != nil {
			logEventRun(db, ev.Name, "ERROR", err.Error())
		} else {
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Opened Line-In (%s, %.0fs): %s", opts.Mode, opts.DurationSec, opts.Device))
		}

	case "multi":
		var steps []struct {
			ActionType  string  `json:"action_type"`
			ActionParam string  `json:"action_param"`
			DelaySec    float64 `json:"delay_sec,omitempty"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(ev.ActionParam)), &steps); err != nil {
			logEventRun(db, ev.Name, "ERROR", "Invalid multi-action JSON: "+err.Error())
			return
		}
		for i, step := range steps {
			if step.ActionType == "" || step.ActionType == "multi" {
				continue
			}
			if step.DelaySec > 0 {
				time.Sleep(time.Duration(step.DelaySec * float64(time.Second)))
			}
			subEv := ScheduledEvent{
				ID:            ev.ID,
				Name:          fmt.Sprintf("%s [Step %d]", ev.Name, i+1),
				ScheduleType:  ev.ScheduleType,
				ScheduleValue: ev.ScheduleValue,
				ActionType:    step.ActionType,
				ActionParam:   step.ActionParam,
				Enabled:       ev.Enabled,
			}
			executeEvent(db, engine, subEv)
		}
		logEventRun(db, ev.Name, "OK", fmt.Sprintf("Completed %d-step sequence", len(steps)))

	case "set_volume":
		vol, err := strconv.Atoi(strings.TrimSpace(ev.ActionParam))
		if err == nil {
			engine.SetVolume(vol)
			cfg := loadConfig("config.json")
			cfg.Volume = engine.GetVolume()
			saveConfig("config.json", cfg)
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Set volume to %d%%", engine.GetVolume()))
		}

	case "set_output_gain":
		gain, err := strconv.ParseFloat(strings.TrimSpace(ev.ActionParam), 64)
		if err == nil {
			applied := applyOutputGainUpdate(gain)
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Set output gain to %.1f dB", applied))
		} else {
			logEventRun(db, ev.Name, "ERROR", "Invalid output gain value: "+ev.ActionParam)
		}

	case "skip_track":
		engine.Skip()
		logEventRun(db, ev.Name, "OK", "Skipped current track")

	case "say_time":
		var opts struct {
			Mode    string `json:"mode"`     // "queue", "pause", "overlay"
			Dir     string `json:"dir"`      // optional folder override
			DuckVol *int   `json:"duck_vol"` // volume % for music during overlay (default 25)
		}
		raw := strings.TrimSpace(ev.ActionParam)
		if strings.HasPrefix(raw, "{") {
			_ = json.Unmarshal([]byte(raw), &opts)
		} else {
			opts.Dir = raw
		}
		if opts.Mode == "" {
			opts.Mode = "queue"
		}
		if opts.Dir == "" {
			opts.Dir = loadConfig("config.json").SayTimeDir
		}
		duckTarget := 25
		if opts.DuckVol != nil && *opts.DuckVol >= 0 {
			duckTarget = *opts.DuckVol
		}

		cfg := loadConfig("config.json")
		state := engine.GetState()

		targetTime := time.Now()
		if opts.Mode == "queue" && state.IsPlaying {
			targetTime = targetTime.Add(time.Duration(state.RemainingSec) * time.Second)
		}

		items, err := buildSayTimeQueue(opts.Dir, targetTime)
		if err != nil {
			logEventRun(db, ev.Name, "ERROR", err.Error())
			return
		}

		switch opts.Mode {
		case "pause":
			wasPlaying := state.IsPlaying && !state.IsPaused
			if wasPlaying {
				engine.Pause()
			}
			engine.PlayClips(items, cfg.AudioDevice, engine.GetMasterVolume())
			if wasPlaying {
				engine.Resume()
			}
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Paused & announced %s", targetTime.Format("15:04")))

        case "overlay":
            if state.IsPlaying && !state.IsPaused && state.ElapsedSec < 5.0 {
                time.Sleep(time.Duration((5.0-state.ElapsedSec)*1000) * time.Millisecond)
                state = engine.GetState()
            }
            masterVol := engine.GetMasterVolume()
            if state.IsPlaying && !state.IsPaused && masterVol > duckTarget {
                engine.SetDuckVolume(duckTarget)
            }
            engine.PlayClips(items, cfg.AudioDevice, masterVol)
            engine.SetDuckVolume(-1)
            logEventRun(db, ev.Name, "OK", fmt.Sprintf("Overlaid %s (ducked to %d%%)", targetTime.Format("15:04"), duckTarget))

		default: // "queue"
			engine.InsertTop(items)
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Queued %s after current track", targetTime.Format("15:04")))
		}

	case "toggle_announcements":
		enabled := strings.EqualFold(strings.TrimSpace(ev.ActionParam), "true")
		ann := loadAnnouncements("announcements.json")
		ann.Enabled = enabled
		saveAnnouncements("announcements.json", ann)
		stateStr := "Disabled"
		if enabled {
			stateStr = "Enabled"
		}
		logEventRun(db, ev.Name, "OK", stateStr+" DJ Voice Announcements")

	case "set_separation":
		var upd ScriptSeparationUpdate
		if err := json.Unmarshal([]byte(strings.TrimSpace(ev.ActionParam)), &upd); err != nil {
			logEventRun(db, ev.Name, "ERROR", "Invalid separation JSON")
			return
		}
		if err := applySeparationUpdate(db, upd); err != nil {
			logEventRun(db, ev.Name, "ERROR", err.Error())
		} else {
			logEventRun(db, ev.Name, "OK", "Updated rotation separation timers")
		}

	case "toggle_event":
		var opts struct {
			EventID   int    `json:"event_id"`
			EventName string `json:"event_name"`
			Enabled   bool   `json:"enabled"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(ev.ActionParam)), &opts); err != nil || (strings.TrimSpace(opts.EventName) == "" && opts.EventID <= 0) {
			logEventRun(db, ev.Name, "ERROR", "Invalid toggle_event parameters")
			return
		}
		var err error
		targetLabel := opts.EventName
		if strings.TrimSpace(opts.EventName) != "" {
			_, err = db.Exec(`UPDATE events SET enabled = ? WHERE LOWER(name) = LOWER(?)`, opts.Enabled, strings.TrimSpace(opts.EventName))
		} else {
			targetLabel = fmt.Sprintf("#%d", opts.EventID)
			_, err = db.Exec(`UPDATE events SET enabled = ? WHERE id = ?`, opts.Enabled, opts.EventID)
		}
		if err != nil {
			logEventRun(db, ev.Name, "ERROR", err.Error())
		} else {
			stateStr := "Disabled"
			if opts.Enabled {
				stateStr = "Enabled"
			}
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("%s event %s", stateStr, targetLabel))
		}

    case "set_silence":
        var upd ScriptSilenceUpdate
        if err := json.Unmarshal([]byte(strings.TrimSpace(ev.ActionParam)), &upd); err != nil {
            logEventRun(db, ev.Name, "ERROR", "Invalid silence JSON")
            return
        }
        applySilenceUpdate(upd)
        logEventRun(db, ev.Name, "OK", "Updated silence trimming settings")

	default: // "script"
		runEventScript(db, engine, ev.Name, ev.ActionParam)
	}
}

func logEventRun(db *sql.DB, eventName, status, details string) {
	_, _ = db.Exec(`INSERT INTO event_logs (event_name, status, details) VALUES (?, ?, ?)`, eventName, status, details)
}

func runEventScript(db *sql.DB, engine *PlayerEngine, eventName, scriptPath string) {
	fmt.Printf("[%s] Triggering Event: %s (%s)\n", time.Now().Format("15:04:05"), eventName, scriptPath)

	// Serialize live NowPlayingState to pass to script's stdin
	stateBytes, _ := json.Marshal(engine.GetState())

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	parts := splitCommandArgs(strings.TrimSpace(scriptPath))
	if len(parts) == 0 {
		return
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" && strings.HasSuffix(strings.ToLower(parts[0]), ".ps1") {
		psArgs := append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File"}, parts...)
		cmd = exec.CommandContext(ctx, "powershell", psArgs...)
	} else {
		cmd = exec.CommandContext(ctx, parts[0], parts[1:]...)
	}

	var stdoutBuf, stderrBuf bytes.Buffer
	cmd.Stdin = bytes.NewReader(stateBytes)
	cmd.Stdout = &stdoutBuf
	cmd.Stderr = &stderrBuf

	err := cmd.Run()
	if err != nil {
		errMsg := strings.TrimSpace(stderrBuf.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(stdoutBuf.String())
		}
		if errMsg == "" {
			errMsg = err.Error()
		}
		logEventRun(db, eventName, "ERROR", errMsg)
		fmt.Printf("Event '%s' script error: %v | output: %s\n", eventName, err, errMsg)
		return
	}

	trimmed := bytes.TrimSpace(stdoutBuf.Bytes())
	if len(trimmed) == 0 {
        logEventRun(db, eventName, "SKIPPED", "Script returned empty output")
		return // Script chose to do nothing (e.g. remaining_sec >= 900)
	}

	var resp ScriptResponse
	if err := json.Unmarshal(trimmed, &resp); err != nil {
        logEventRun(db, eventName, "ERROR", "Invalid JSON: "+err.Error())
		fmt.Printf("Event '%s' invalid JSON output: %v\n", eventName, err)
		return
	}

	if resp.Scan != nil && resp.Scan.Directory != "" {
		fmt.Printf("Event '%s' scanning directory: %s (category: %s)\n", eventName, resp.Scan.Directory, resp.Scan.Category)
		if resp.Scan.Clean {
			_ = cleanMissingTracks(db)
		}
		_ = scanDirectory(db, resp.Scan.Directory, resp.Scan.Category, false)
	}

	// Optional: Switch active rotation if requested by the script
	if resp.SwitchRotation != "" {
		_, _ = db.Exec(`UPDATE rotations SET active = 0`)
		_, _ = db.Exec(`UPDATE rotations SET active = 1 WHERE name = ?`, resp.SwitchRotation)
		fmt.Printf("Event '%s' switched active rotation to: %s\n", eventName, resp.SwitchRotation)
	}

	for _, t := range resp.ToggleEvents {
		if t.ID > 0 {
			_, _ = db.Exec(`UPDATE events SET enabled = ? WHERE id = ?`, t.Enabled, t.ID)
		} else if strings.TrimSpace(t.Name) != "" {
			_, _ = db.Exec(`UPDATE events SET enabled = ? WHERE LOWER(name) = LOWER(?)`, t.Enabled, strings.TrimSpace(t.Name))
		}
	}

	if resp.Announcements != nil {
		ann := loadAnnouncements("announcements.json")
		ann.Enabled = *resp.Announcements
		saveAnnouncements("announcements.json", ann)
	}
	if resp.UpdateSeparation != nil {
		_ = applySeparationUpdate(db, *resp.UpdateSeparation)
	}
    
    if resp.Silence != nil {
        applySilenceUpdate(*resp.Silence)
    }

	if resp.OutputGainDB != nil {
		_ = applyOutputGainUpdate(*resp.OutputGainDB)
	}

    tracks := resolveEventTracks(db, resp.Tracks)
    
	// Modify playback queue
	switch resp.Action {
	case "clear_and_insert":
		engine.ClearQueue()
		engine.InsertTop(tracks)
	case "append":
		engine.AppendQueue(tracks)
	default: // "insert_top"
		engine.InsertTop(tracks)
	}

	if len(tracks) > 0 {
		logEventRun(db, eventName, "OK", fmt.Sprintf("Queued %d tracks (%s)", len(tracks), resp.Action))
		fmt.Printf("Event '%s' queued %d tracks (%s)\n", eventName, len(tracks), resp.Action)
	} else {
		logEventRun(db, eventName, "OK", "Script ran cleanly (0 tracks queued)")
	}
}

func resolveEventTracks(db *sql.DB, items []QueueItem) []QueueItem {
	var resolved []QueueItem

	for _, item := range items {
		// Case 1: Explicit file path already provided
		if item.FilePath != "" {
			if item.Artist == "" {
				item.Artist = "Event"
			}
			if item.Title == "" {
				item.Title = item.FilePath
			}
			resolved = append(resolved, item)
			continue
		}

		// Case 2: Specific track_id requested
		if item.TrackID > 0 {
			err := db.QueryRow(`
				SELECT t.id, t.file_path, t.artist, t.title, c.name
				FROM tracks t JOIN categories c ON t.category_id = c.id
				WHERE t.id = ?
			`, item.TrackID).Scan(&item.TrackID, &item.FilePath, &item.Artist, &item.Title, &item.Category)
			if err == nil {
				resolved = append(resolved, item)
			}
			continue
		}

		// Case 3: Category name requested (e.g. {"category": "Jingle"})
		if item.Category != "" {
			err := db.QueryRow(`
				SELECT t.id, t.file_path, t.artist, t.title, c.name
				FROM tracks t JOIN categories c ON t.category_id = c.id
				WHERE t.enabled = 1 AND LOWER(c.name) = LOWER(?)
				ORDER BY t.last_played ASC NULLS FIRST, RANDOM() LIMIT 1
			`, item.Category).Scan(&item.TrackID, &item.FilePath, &item.Artist, &item.Title, &item.Category)
			if err == nil {
				resolved = append(resolved, item)
			} else {
				fmt.Printf("Event warning: no track found for category '%s'\n", item.Category)
			}
		}
	}
	return resolved
}

func applySeparationUpdate(db *sql.DB, upd ScriptSeparationUpdate) error {
	var rotID int
	if strings.TrimSpace(upd.RotationName) != "" {
		if err := db.QueryRow(`SELECT id FROM rotations WHERE LOWER(name) = LOWER(?)`, strings.TrimSpace(upd.RotationName)).Scan(&rotID); err != nil {
			return fmt.Errorf("rotation '%s' not found", upd.RotationName)
		}
	} else {
		if err := db.QueryRow(`SELECT id FROM rotations WHERE active = 1 LIMIT 1`).Scan(&rotID); err != nil {
			return fmt.Errorf("no active rotation found")
		}
	}

	var catID int
	if strings.TrimSpace(upd.CategoryName) != "" {
		if err := db.QueryRow(`SELECT id FROM categories WHERE LOWER(name) = LOWER(?)`, strings.TrimSpace(upd.CategoryName)).Scan(&catID); err != nil {
			return fmt.Errorf("category '%s' not found", upd.CategoryName)
		}
	}

	var sets []string
	var args []any
	if upd.ArtistRepeatMin != nil {
		sets = append(sets, "artist_repeat_min = ?")
		args = append(args, *upd.ArtistRepeatMin)
	}
	if upd.TitleRepeatMin != nil {
		sets = append(sets, "title_repeat_min = ?")
		args = append(args, *upd.TitleRepeatMin)
	}
	if upd.TrackRepeatMin != nil {
		sets = append(sets, "track_repeat_min = ?")
		args = append(args, *upd.TrackRepeatMin)
	}
	if len(sets) == 0 {
		return nil
	}

	query := fmt.Sprintf("UPDATE rotation_steps SET %s WHERE rotation_id = ?", strings.Join(sets, ", "))
	args = append(args, rotID)
	if catID > 0 {
		query += " AND category_id = ?"
		args = append(args, catID)
	}
	_, err := db.Exec(query, args...)
	return err
}
