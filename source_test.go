package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestIsStreamURL(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"https://streamguys1.com", true},
		{"  http://somafm.com  ", true},
		{"linein://default", false},
		{"C:\\Music\\song.mp3", false},
		{"/home/dj/promo.wav", false},
		{"", false},
	}

	for _, tc := range tests {
		if got := isStreamURL(tc.input); got != tc.want {
			t.Errorf("isStreamURL(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestIsLineInURIAndParseDevice(t *testing.T) {
	tests := []struct {
		input      string
		wantLineIn bool
		wantDevice string
	}{
		{"linein://default", true, "default"},
		{"  LINEIN://Microphone (Realtek Audio)  ", true, "Microphone (Realtek Audio)"},
		{"linein://", true, "default"},
		{"https://example.com", false, "https://example.com"},
		{"C:\\Audio\\jingle.mp3", false, "C:\\Audio\\jingle.mp3"},
	}

	for _, tc := range tests {
		if got := isLineInURI(tc.input); got != tc.wantLineIn {
			t.Errorf("isLineInURI(%q) = %v, want %v", tc.input, got, tc.wantLineIn)
		}
		if tc.wantLineIn {
			if gotDev := parseLineInDevice(tc.input); gotDev != tc.wantDevice {
				t.Errorf("parseLineInDevice(%q) = %q, want %q", tc.input, gotDev, tc.wantDevice)
			}
		}
	}
}

func TestIsMusicTrackSkipsStreamsAndLineIn(t *testing.T) {
	music := QueueItem{TrackID: 42, FilePath: "C:\\Music\\track.mp3", Category: "Normal"}
	if !isMusicTrack(music, 180) {
		t.Errorf("expected regular music track to return true")
	}

	stream := QueueItem{TrackID: 43, FilePath: "https://somafm.com", Category: "Stream"}
	if isMusicTrack(stream, 3600) {
		t.Errorf("expected stream URL to return false from isMusicTrack")
	}

	lineIn := QueueItem{TrackID: 44, FilePath: "linein://default", Category: "Line-In"}
	if isMusicTrack(lineIn, 300) {
		t.Errorf("expected linein:// URI to return false from isMusicTrack")
	}
}

func TestPlayStandaloneFileValidationAndQueue(t *testing.T) {
	engine := &PlayerEngine{}

	// Missing file should return an error
	if err := engine.PlayStandaloneFile("nonexistent_file_12345.mp3", "next"); err == nil {
		t.Fatalf("expected error for nonexistent file, got nil")
	}

	// Create a temporary dummy audio file
	tmpFile := filepath.Join(t.TempDir(), "station_promo.mp3")
	if err := os.WriteFile(tmpFile, []byte("dummy"), 0644); err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}

	if err := engine.PlayStandaloneFile(tmpFile, "next"); err != nil {
		t.Fatalf("PlayStandaloneFile failed: %v", err)
	}

	if !engine.HasQueuedItems() {
		t.Fatalf("expected HasQueuedItems() to be true after queuing standalone file")
	}

	item, ok := engine.PopNext()
	if !ok {
		t.Fatalf("expected PopNext() to return queued standalone item")
	}
	if item.FilePath != tmpFile || item.Title != "station_promo" || item.TrackID != 0 {
		t.Errorf("unexpected queued item: %+v", item)
	}
}

func TestPlayStreamURLAndLineInQueue(t *testing.T) {
	engine := &PlayerEngine{}

	// Invalid stream URL should fail
	if err := engine.PlayStreamURL("ftp://https://example.com", "Bad", 60, "next"); err == nil {
		t.Fatalf("expected error for non-http(s) stream URL")
	}

	// Valid stream URL with default duration fallback
	if err := engine.PlayStreamURL("https://streamguys1.com", "NPR", 0, "next"); err != nil {
		t.Fatalf("PlayStreamURL failed: %v", err)
	}
	streamItem, ok := engine.PopNext()
	if !ok || streamItem.DurationSec != 3600 || streamItem.Title != "NPR" {
		t.Errorf("unexpected stream queue item: %+v (ok=%v)", streamItem, ok)
	}

	// Valid Line-In input with custom duration
	if err := engine.PlayLineIn("Studio Mic", "Live Mic", 120, "next"); err != nil {
		t.Fatalf("PlayLineIn failed: %v", err)
	}
	micItem, ok := engine.PopNext()
	if !ok || micItem.FilePath != "linein://Studio Mic" || micItem.DurationSec != 120 {
		t.Errorf("unexpected line-in queue item: %+v (ok=%v)", micItem, ok)
	}
}

func TestResolveOrCreateCategoryIDAndCleanMissingTracks(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("failed to open in-memory sqlite: %v", err)
	}
	defer db.Close()

	_, err = db.Exec(`
		CREATE TABLE categories (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE);
		INSERT INTO categories (id, name) VALUES (1, 'Normal');
		CREATE TABLE tracks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			file_path TEXT UNIQUE,
			artist TEXT,
			title TEXT,
			album TEXT,
			genre TEXT,
			duration_sec REAL,
			category_id INTEGER,
			enabled INTEGER DEFAULT 1
		);
		CREATE TABLE play_history (id INTEGER PRIMARY KEY AUTOINCREMENT, track_id INTEGER);
	`)
	if err != nil {
		t.Fatalf("failed to create test schema: %v", err)
	}

	// Creating a new category by name
	newID := resolveOrCreateCategoryID(db, 0, "Syndicated Streams")
	if newID <= 1 {
		t.Fatalf("expected new category ID > 1, got %d", newID)
	}
	// Calling again with different casing should return the exact same ID
	sameID := resolveOrCreateCategoryID(db, 0, "syndicated streams")
	if sameID != newID {
		t.Fatalf("expected existing category ID %d, got %d", newID, sameID)
	}

	// Insert one stream URL, one linein:// URI, and one missing local file
	_, _ = db.Exec(`INSERT INTO tracks (file_path, title, category_id) VALUES (?, ?, ?)`, "https://streamguys1.com", "NPR", newID)
	_, _ = db.Exec(`INSERT INTO tracks (file_path, title, category_id) VALUES (?, ?, ?)`, "linein://default", "Mic", newID)
	_, _ = db.Exec(`INSERT INTO tracks (file_path, title, category_id) VALUES (?, ?, ?)`, "C:\\DoesNotExist\\missing.mp3", "Missing", 1)

	if err := cleanMissingTracks(db); err != nil {
		t.Fatalf("cleanMissingTracks failed: %v", err)
	}

	var count int
	_ = db.QueryRow(`SELECT COUNT(*) FROM tracks`).Scan(&count)
	if count != 2 {
		t.Errorf("expected 2 live tracks to survive cleanMissingTracks, got %d", count)
	}
}

func TestPlayStandaloneCueFileValidationAndQueue(t *testing.T) {
	engine := &PlayerEngine{}

	tmpFile := filepath.Join(t.TempDir(), "pump_up_hook.mp3")
	if err := os.WriteFile(tmpFile, []byte("dummy"), 0644); err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}

	// End cue <= Start cue should fail when endSec > 0
	if err := engine.PlayStandaloneCueFile(tmpFile, "next", 12.5, 10.0, false); err == nil {
		t.Fatalf("expected error when endSec <= startSec, got nil")
	}
	if err := engine.PlayStandaloneCueFile(tmpFile, "next", 5.0, 5.0, true); err == nil {
		t.Fatalf("expected error when endSec == startSec, got nil")
	}

	// Valid cue slice with loop enabled (negative startSec should clamp to 0)
	if err := engine.PlayStandaloneCueFile(tmpFile, "next", -2.0, 4.75, true); err != nil {
		t.Fatalf("PlayStandaloneCueFile failed: %v", err)
	}

	item, ok := engine.PopNext()
	if !ok {
		t.Fatalf("expected PopNext() to return queued cue item")
	}
	if item.StartSec != 0 || item.EndSec != 4.75 || !item.Loop {
		t.Errorf("unexpected cue fields: StartSec=%.2f, EndSec=%.2f, Loop=%v", item.StartSec, item.EndSec, item.Loop)
	}
}

func TestGetStateCueSliceElapsedAndRemaining(t *testing.T) {
	engine := &PlayerEngine{
		volume: 80,
		paused: true,
		current: NowPlayingState{
			IsPlaying:   true,
			DurationSec: 5.0,  // slice length (15.0s - 10.0s)
			StartSec:    10.0, // cue-in point
			SeekOffset:  12.0, // 2.0s into the cue slice
		},
	}

	st := engine.GetState()
	if st.ElapsedSec != 2.0 || st.RemainingSec != 3.0 {
		t.Errorf("paused cue state = (elapsed=%.2f, rem=%.2f), want (2.00, 3.00)", st.ElapsedSec, st.RemainingSec)
	}
}
