package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os/exec"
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

type ScriptResponse struct {
	Action         string            `json:"action"`
	SwitchRotation string            `json:"switch_rotation"`
	Tracks         []QueueItem       `json:"tracks"`
	Scan           *ScriptScanAction `json:"scan,omitempty"`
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
			FROM events WHERE enabled = 1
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

		for _, ev := range dueEvents {
			go executeEvent(db, engine, ev)
		}
	}
}

func isEventDue(now time.Time, schedType, schedVal string) bool {
	hhmm := now.Format("15:04")
	mm := now.Format("04")

	switch schedType {
	case "interval":
		mins, err := strconv.Atoi(strings.TrimSpace(schedVal))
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
		// Format: "12-25@00:01" (MM-DD@HH:MM)
		parts := strings.Split(schedVal, "@")
		if len(parts) != 2 {
			return false
		}
		return now.Format("01-02") == strings.TrimSpace(parts[0]) && hhmm == strings.TrimSpace(parts[1])
	}
	return false
}

func executeEvent(db *sql.DB, engine *PlayerEngine, ev ScheduledEvent) {
	fmt.Printf("[%s] Executing Event: %s (%s)\n", time.Now().Format("15:04:05"), ev.Name, ev.ActionType)

	switch ev.ActionType {
	case "clean_missing":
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

	case "set_volume":
		vol, err := strconv.Atoi(strings.TrimSpace(ev.ActionParam))
		if err == nil {
			engine.SetVolume(vol)
			cfg := loadConfig("config.json")
			cfg.Volume = engine.GetVolume()
			saveConfig("config.json", cfg)
			logEventRun(db, ev.Name, "OK", fmt.Sprintf("Set volume to %d%%", engine.GetVolume()))
		}

	case "skip_track":
		engine.Skip()
		logEventRun(db, ev.Name, "OK", "Skipped current track")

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

    ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
    defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" && strings.HasSuffix(strings.ToLower(scriptPath), ".ps1") {
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", scriptPath)
	} else {
		cmd = exec.CommandContext(ctx, scriptPath)
	}

	var stderrBuf bytes.Buffer
	cmd.Stdin = bytes.NewReader(stateBytes)
	cmd.Stderr = &stderrBuf

	out, err := cmd.Output()
    logEventRun(db, eventName, "ERROR", strings.TrimSpace(stderrBuf.String()))
	if err != nil {
		fmt.Printf("Event '%s' script error: %v | stderr: %s\n", eventName, err, strings.TrimSpace(stderrBuf.String()))
		return
	}

	trimmed := bytes.TrimSpace(out)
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

	if len(resp.Tracks) > 0 {
        logEventRun(db, eventName, "OK", fmt.Sprintf("Queued %d tracks (%s)", len(tracks), resp.Action))
		fmt.Printf("Event '%s' queued %d tracks (%s)\n", eventName, len(resp.Tracks), resp.Action)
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
