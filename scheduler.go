package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
    "context"
)

type ScriptScanAction struct {
	Directory string `json:"directory"`
	Category  string `json:"category"`
	Clean     bool   `json:"clean"`
}

type ScriptResponse struct {
	Action         string            `json:"action"`          // "insert_top", "append", "clear_and_insert"
	SwitchRotation string            `json:"switch_rotation"` // Optional: name of rotation to activate
	Tracks         []QueueItem       `json:"tracks"`
	Scan           *ScriptScanAction `json:"scan,omitempty"` // Optional: trigger folder scan
}

func startEventScheduler(db *sql.DB, engine *PlayerEngine) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	lastTriggeredMinute := ""

	for now := range ticker.C {
		// Only evaluate once per minute (at second 00)
		minuteKey := now.Format("2006-01-02 15:04")
		if now.Second() != 0 || minuteKey == lastTriggeredMinute {
			continue
		}
		lastTriggeredMinute = minuteKey

		currentHHMM := now.Format("15:04")
		wildcardMM := "*:" + now.Format("04") // Matches "*:00" at the top of every hour
		dayStr := strconv.Itoa(int(now.Weekday()))

		rows, err := db.Query(`
			SELECT name, script_path, days_of_week FROM events
			WHERE enabled = 1 AND (trigger_time = ? OR trigger_time = ?)
		`, currentHHMM, wildcardMM)
		if err != nil {
			continue
		}

		for rows.Next() {
			var name, scriptPath, days string
			if err := rows.Scan(&name, &scriptPath, &days); err == nil {
				if strings.Contains(days, dayStr) {
					go runEventScript(db, engine, name, scriptPath)
				}
			}
		}
		rows.Close()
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
