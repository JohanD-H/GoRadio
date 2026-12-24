package main

import (
    "bytes"
	"encoding/json"
    "net/http"
    "net/http/httptest"
    "os"
	"testing"
	"time"
)

func TestQueueMoveAndRemove(t *testing.T) {
	eng := &PlayerEngine{volume: 100, duckVol: -1}
	eng.AppendQueue([]QueueItem{
		{Title: "Track 1"},
		{Title: "Track 2"},
		{Title: "Track 3"},
		{Title: "Track 4"},
	})

	// Drag Track 4 (index 3) up to index 1 (delta = -2)
	eng.MoveQueueItem(3, -2)
	q := eng.GetQueue()
	expected := []string{"Track 1", "Track 4", "Track 2", "Track 3"}
	for i, want := range expected {
		if q[i].Title != want {
			t.Fatalf("after move: index %d = %q, want %q", i, q[i].Title, want)
		}
	}

	// Out-of-bounds move should safely do nothing
	eng.MoveQueueItem(0, -5)
	if len(eng.GetQueue()) != 4 {
		t.Fatalf("out-of-bounds move altered queue length")
	}

	// Remove Track 4 (now at index 1)
	eng.RemoveQueueItem(1)
	q = eng.GetQueue()
	if len(q) != 3 || q[1].Title != "Track 2" {
		t.Fatalf("after remove: got %+v", q)
	}
}

func TestIsEventDueSchedules(t *testing.T) {
	// Thursday, Dec 24, 2026 at 14:30 (4th Thursday of December)
	ts := time.Date(2026, time.December, 24, 14, 30, 0, 0, time.Local)

	cases := []struct {
		name      string
		schedType string
		schedVal  string
		want      bool
	}{
		{"Hourly match", "hourly", ":30", true},
		{"Hourly miss", "hourly", ":00", false},
		{"Interval 15m match", "interval", "15", true},
		{"Daily match", "daily", "14:30", true},
		{"Weekly Thu match", "weekly", "Mon,Thu@14:30", true},
		{"Weekly Fri miss", "weekly", "Fri@14:30", false},
		{"Yearly Dec 24 match", "yearly", "12-24@14:30", true},
		{"4th Thu of Dec match", "nth_weekday", "12:4:Thu@14:30", true},
		{"Last Thu of Dec miss (Dec 31 is 5th)", "nth_weekday", "12:last:Thu@14:30", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isEventDue(ts, tc.schedType, tc.schedVal)
			if got != tc.want {
				t.Errorf("isEventDue(%s, %q, %q) = %v, want %v", tc.name, tc.schedType, tc.schedVal, got, tc.want)
			}
		})
	}
}

func TestMultiActionEventExecution(t *testing.T) {
	db, err := initDB(":memory:")
	if err != nil {
		t.Fatalf("initDB failed: %v", err)
	}
	defer db.Close()

	_, _ = db.Exec(`INSERT INTO rotations (id, name, active) VALUES (1, 'Daytime', 1), (2, 'Evening', 0)`)
	_, _ = db.Exec(`INSERT INTO events (id, name, schedule_type, schedule_value, action_type, action_param, enabled) VALUES (99, 'Night News', 'hourly', ':00', 'skip_track', '', 0)`)

	eng := &PlayerEngine{volume: 100, duckVol: -1}

	steps := []map[string]any{
		{"action_type": "switch_rotation", "action_param": "Evening"},
		{"action_type": "toggle_event", "action_param": `{"event_name":"Night News","enabled":true}`},
	}
	rawSteps, _ := json.Marshal(steps)

	ev := ScheduledEvent{
		ID:          1,
		Name:        "Evening Handover",
		ActionType:  "multi",
		ActionParam: string(rawSteps),
		Enabled:     true,
	}

	executeEvent(db, eng, ev)

	// Verify active rotation switched to Evening
	var activeName string
	if err := db.QueryRow(`SELECT name FROM rotations WHERE active = 1`).Scan(&activeName); err != nil || activeName != "Evening" {
		t.Fatalf("expected active rotation 'Evening', got %q (err=%v)", activeName, err)
	}

	// Verify Night News event was enabled
	var enabled int
	if err := db.QueryRow(`SELECT enabled FROM events WHERE id = 99`).Scan(&enabled); err != nil || enabled != 1 {
		t.Fatalf("expected Night News enabled = 1, got %d (err=%v)", enabled, err)
	}
}

func TestBackupExportImportRoundTrip(t *testing.T) {
	// Run inside an isolated temporary directory so real config/announcements/cartwall files are untouched
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("Chdir failed: %v", err)
	}
	defer func() { _ = os.Chdir(origDir) }()

	// 1. Create source DB and seed categories, rotations, steps, and a multi-action event
	srcDB, err := initDB(":memory:")
	if err != nil {
		t.Fatalf("initDB(src) failed: %v", err)
	}
	defer srcDB.Close()

	_, _ = srcDB.Exec(`INSERT INTO categories (id, name) VALUES (2, 'Jingles'), (3, 'Top Hits')`)
	_, _ = srcDB.Exec(`INSERT INTO rotations (id, name, active) VALUES (1, 'Morning Show', 1)`)
	_, _ = srcDB.Exec(`
		INSERT INTO rotation_steps (rotation_id, step_order, category_id, selection_mode, artist_repeat_min, title_repeat_min, track_repeat_min)
		VALUES (1, 1, 2, 'random', 15, 30, 60),
		       (1, 2, 3, 'least_recently_played', 90, 120, 240)
	`)

	multiSteps := `[{"action_type":"switch_rotation","action_param":"Morning Show"},{"action_type":"skip_track","action_param":""}]`
	_, _ = srcDB.Exec(`
		INSERT INTO events (name, schedule_type, schedule_value, action_type, action_param, enabled)
		VALUES ('Morning Handover', 'daily', '06:00', 'multi', ?, 1)
	`, multiSteps)

	// Register routes on a test mux for source DB and call GET /api/backup/export
	srcMux := http.NewServeMux()
	srcEngine := &PlayerEngine{volume: 85, duckVol: -1}
	srcShut := make(chan struct{})
	registerAdminRoutes(srcMux, srcDB, srcEngine, srcShut)

	expReq := httptest.NewRequest(http.MethodGet, "/api/backup/export", nil)
	expRec := httptest.NewRecorder()
	srcMux.ServeHTTP(expRec, expReq)

	if expRec.Code != http.StatusOK {
		t.Fatalf("export status = %d, want 200", expRec.Code)
	}
	exportedJSON := expRec.Body.Bytes()

	// 2. Import the exported JSON into a brand-new destination DB
	dstDB, err := initDB(":memory:")
	if err != nil {
		t.Fatalf("initDB(dst) failed: %v", err)
	}
	defer dstDB.Close()

	dstMux := http.NewServeMux()
	dstEngine := &PlayerEngine{volume: 100, duckVol: -1}
	dstShut := make(chan struct{})
	registerAdminRoutes(dstMux, dstDB, dstEngine, dstShut)

	impReq := httptest.NewRequest(http.MethodPost, "/api/backup/import", bytes.NewReader(exportedJSON))
	impReq.Header.Set("Content-Type", "application/json")
	impRec := httptest.NewRecorder()
	dstMux.ServeHTTP(impRec, impReq)

	if impRec.Code != http.StatusOK {
		t.Fatalf("import status = %d, want 200 (body: %s)", impRec.Code, impRec.Body.String())
	}

	// 3. Verify categories, rotations, steps, and multi-action event survived intact
	var catCount int
	_ = dstDB.QueryRow(`SELECT COUNT(*) FROM categories`).Scan(&catCount)
	if catCount != 3 {
		t.Errorf("imported category count = %d, want 3", catCount)
	}

	steps, err := getActiveRotationSteps(dstDB)
	if err != nil || len(steps) != 2 {
		t.Fatalf("imported active rotation steps = %d (err=%v), want 2", len(steps), err)
	}
	if steps[0].CategoryName != "Jingles" || steps[1].CategoryName != "Top Hits" {
		t.Errorf("imported step order = [%s, %s], want [Jingles, Top Hits]", steps[0].CategoryName, steps[1].CategoryName)
	}

	var evName, evType, evParam string
	err = dstDB.QueryRow(`SELECT name, action_type, action_param FROM events LIMIT 1`).Scan(&evName, &evType, &evParam)
	if err != nil {
		t.Fatalf("imported event query failed: %v", err)
	}
	if evName != "Morning Handover" || evType != "multi" || evParam != multiSteps {
		t.Errorf("imported event mismatch: got (%q, %q, %q)", evName, evType, evParam)
	}
}

func TestRotationStepReordering(t *testing.T) {
	db, err := initDB(":memory:")
	if err != nil {
		t.Fatalf("initDB failed: %v", err)
	}
	defer db.Close()

	// Seed categories, a rotation, and 3 steps
	_, _ = db.Exec(`INSERT INTO categories (id, name) VALUES (2, 'Jingles'), (3, 'Hits')`)
	_, _ = db.Exec(`INSERT INTO rotations (id, name, active) VALUES (1, 'Main Mix', 1)`)
	_, _ = db.Exec(`
		INSERT INTO rotation_steps (id, rotation_id, step_order, category_id, selection_mode)
		VALUES
			(10, 1, 1, 1, 'least_recently_played'),
			(20, 1, 2, 2, 'random'),
			(30, 1, 3, 3, 'least_played')
	`)

	// Simulate dragging Step 30 (Hits) to the top: new ID order [30, 10, 20]
	newOrderIDs := []int{30, 10, 20}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("db.Begin failed: %v", err)
	}
	stmt, _ := tx.Prepare(`UPDATE rotation_steps SET step_order = ? WHERE id = ?`)
	for i, id := range newOrderIDs {
		if _, err := stmt.Exec(i+1, id); err != nil {
			t.Fatalf("stmt.Exec failed: %v", err)
		}
	}
	stmt.Close()
	if err := tx.Commit(); err != nil {
		t.Fatalf("tx.Commit failed: %v", err)
	}

	// Verify getActiveRotationSteps returns them in the new order: Hits -> Normal -> Jingles
	steps, err := getActiveRotationSteps(db)
	if err != nil {
		t.Fatalf("getActiveRotationSteps failed: %v", err)
	}
	wantCats := []string{"Hits", "Normal", "Jingles"}
	if len(steps) != len(wantCats) {
		t.Fatalf("got %d steps, want %d", len(steps), len(wantCats))
	}
	for i, want := range wantCats {
		if steps[i].CategoryName != want {
			t.Errorf("step %d category = %q, want %q", i+1, steps[i].CategoryName, want)
		}
	}
}
