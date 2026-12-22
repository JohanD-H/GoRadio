package main

import (
    "bytes"
    "context"
	"database/sql"
    "encoding/binary"
    "net/http"
    "net/http/httptest"
	"os"
	"path/filepath"
    "strings"
	"testing"
    "time"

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

func TestBuildICYMetadataFrame(t *testing.T) {
	frame := buildICYMetadataFrame("Spyro Gyra - Christmas Time Is Here")
	if len(frame) < 17 {
		t.Fatalf("expected frame length >= 17, got %d", len(frame))
	}
	blocks := int(frame[0])
	if len(frame) != 1+blocks*16 {
		t.Errorf("frame length %d is not 1 + 16*blocks (%d)", len(frame), 1+blocks*16)
	}
	payload := string(bytes.TrimRight(frame[1:], "\x00"))
	want := "StreamTitle='Spyro Gyra - Christmas Time Is Here';"
	if payload != want {
		t.Errorf("ICY payload = %q, want %q", payload, want)
	}

	// Single quotes inside song titles should be sanitized so ICY parsers don't truncate early
	qFrame := buildICYMetadataFrame("Don't Stop Believin'")
	qPayload := string(bytes.TrimRight(qFrame[1:], "\x00"))
	if strings.Contains(qPayload[len("StreamTitle='"):len(qPayload)-2], "'") {
		t.Errorf("expected inner single quotes to be stripped, got %q", qPayload)
	}
}

func TestStreamBroadcasterDualBusMixingAndClipping(t *testing.T) {
	sb := &StreamBroadcaster{
		listeners: make(map[chan []byte]struct{}),
		running:   true,
	}

	// Helper to encode two 16-bit samples into 4 bytes
	pack := func(a, b int16) []byte {
		out := make([]byte, 4)
		binary.LittleEndian.PutUint16(out[0:2], uint16(a))
		binary.LittleEndian.PutUint16(out[2:4], uint16(b))
		return out
	}

	// Feed +25000 on Bus 0 (music) and +15000 on Bus 1 (voice) -> should clamp to +32767
	// Feed -25000 on Bus 0 and -15000 on Bus 1 -> should clamp to -32768
	sb.FeedBusPCM(0, pack(25000, -25000))
	sb.FeedBusPCM(1, pack(15000, -15000))

	mixed := sb.drainAvailable(4, 0)
	if len(mixed) != 4 {
		t.Fatalf("expected 4 drained bytes, got %d", len(mixed))
	}
	s0 := int16(binary.LittleEndian.Uint16(mixed[0:2]))
	s1 := int16(binary.LittleEndian.Uint16(mixed[2:4]))
	if s0 != 32767 || s1 != -32768 {
		t.Errorf("clamped samples = (%d, %d), want (32767, -32768)", s0, s1)
	}

	// Buffer should now be empty; draining with padSilenceBytes=8 should return 8 zero bytes
	sil := sb.drainAvailable(4, 8)
	if len(sil) != 8 {
		t.Fatalf("expected 8 silence bytes, got %d", len(sil))
	}
	for i, b := range sil {
		if b != 0 {
			t.Fatalf("expected silence byte 0 at index %d, got %d", i, b)
		}
	}
}

func TestStreamBroadcasterSubscribeAndStats(t *testing.T) {
	sb := &StreamBroadcaster{
		listeners: make(map[chan []byte]struct{}),
		running:   true,
	}

	ch1, _ := sb.subscribe()
	ch2, _ := sb.subscribe()
	st := sb.Stats("localhost:8080")
	if st.ListenerCount != 2 {
		t.Errorf("ListenerCount = %d, want 2", st.ListenerCount)
	}

	sb.unsubscribe(ch1)
	sb.unsubscribe(ch2)
	stAfter := sb.Stats("localhost:8080")
	if stAfter.ListenerCount != 0 {
		t.Errorf("ListenerCount after unsubscribe = %d, want 0", stAfter.ListenerCount)
	}
}

func TestServeHTTPICYHeadersAndMetadataInjection(t *testing.T) {
	// Temporarily point working dir to a temp folder with StreamEnabled: true
	origDir, _ := os.Getwd()
	tmpDir := t.TempDir()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origDir) }()

	saveConfig("config.json", AppConfig{
		StreamEnabled: true,
		StreamBitrate: 128,
		StreamName:    "GoRadio Test",
		StreamGenre:   "Eclectic",
	})

	sb := &StreamBroadcaster{
		listeners:   make(map[chan []byte]struct{}),
		running:     true,
		currentSong: "Spyro Gyra - Christmas Time Is Here",
	}

	// Pre-populate burst buffer with 16,005 bytes so the 16,000-byte icy-metaint boundary triggers immediately
	sb.broadcast(bytes.Repeat([]byte{0xAA}, 16005))

	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/stream.mp3", nil).WithContext(ctx)
	req.Header.Set("Icy-MetaData", "1")
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		sb.ServeHTTP(rec, req)
		close(done)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()
	<-done

	// Verify exact lowercase "icy-metaint" map key (bypassing Go's CanonicalMIMEHeaderKey)
	vals, ok := rec.Header()["icy-metaint"]
	if !ok || len(vals) == 0 || vals[0] != "16000" {
		t.Fatalf("expected exact lowercase icy-metaint=16000 header, got map=%v", rec.Header())
	}

	body := rec.Body.Bytes()
	if len(body) <= 16005 {
		t.Fatalf("expected injected ICY metadata block after 16000 audio bytes, got total len=%d", len(body))
	}
	if !bytes.Contains(body[16000:], []byte("StreamTitle='Spyro Gyra - Christmas Time Is Here';")) {
		t.Errorf("expected StreamTitle metadata block at byte 16000 boundary")
	}
}

func TestPlayVoiceStreamLockstepMix(t *testing.T) {
	sb := &StreamBroadcaster{
		listeners: make(map[chan []byte]struct{}),
		running:   true,
	}

	// 4 bytes of music (+1000, +1000) and 4 bytes of voice (+500, +500)
	musicPCM := []byte{0xe8, 0x03, 0xe8, 0x03}
	voicePCM := []byte{0xf4, 0x01, 0xf4, 0x01}
	sb.FeedBusPCM(0, musicPCM)

	done := make(chan struct{})
	go func() {
		sb.PlayVoiceStream(bytes.NewReader(voicePCM), func() int { return 100 })
		close(done)
	}()

	time.Sleep(20 * time.Millisecond)
	mixed := sb.drainAvailable(4, 0)
	if len(mixed) != 4 {
		t.Fatalf("expected 4 mixed bytes, got %d", len(mixed))
	}
	s0 := int16(binary.LittleEndian.Uint16(mixed[0:2]))
	if s0 != 1500 {
		t.Errorf("mixed sample = %d, want 1500 (1000 music + 500 voice)", s0)
	}

	// Trigger EOF read on next drain so PlayVoiceStream unblocks cleanly
	_ = sb.drainAvailable(4, 0)
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("PlayVoiceStream did not return after voice reader reached EOF")
	}
}

func TestBuildEQFilterAndClamping(t *testing.T) {
	// Disabled EQ should return empty filter even with non-zero bands
	disabledCfg := AppConfig{
		EQEnabled: false,
		EQBands:   []float64{6.0, 0, -3.0},
	}
	if af, boost := buildEQFilter(disabledCfg); af != "" || boost {
		t.Fatalf("expected empty filter when EQEnabled=false, got af=%q boost=%v", af, boost)
	}

	// All-zero (flat) bands should return empty filter and hasBoost=false
	flatCfg := AppConfig{
		EQEnabled: true,
		EQBands:   []float64{0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	}
	if af, boost := buildEQFilter(flatCfg); af != "" || boost {
		t.Fatalf("expected empty filter for flat EQ, got af=%q boost=%v", af, boost)
	}

	// Out-of-range gains should clamp to [-12.0, +12.0] and skip 0 dB bands
	activeCfg := AppConfig{
		EQEnabled: true,
		EQBands:   []float64{20.0, 0, -18.5}, // 31Hz -> +12.0, 62Hz -> skipped, 125Hz -> -12.0
	}
	af, boost := buildEQFilter(activeCfg)
	if !boost {
		t.Errorf("expected hasBoost=true when a band > 0 dB")
	}
	want := "equalizer=f=31:t=q:w=1.41:g=12.0,equalizer=f=125:t=q:w=1.41:g=-12.0"
	if af != want {
		t.Errorf("buildEQFilter() = %q, want %q", af, want)
	}
}

func TestAppendOutputGainWithEQAndLimiter(t *testing.T) {
	origDir, _ := os.Getwd()
	tmpDir := t.TempDir()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origDir) }()

	// 1. EQ boost > 0 dB with OutputGainDB = 0 should still attach alimiter to prevent clipping
	saveConfig("config.json", AppConfig{
		EQEnabled: true,
		EQBands:   []float64{4.5, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	})
	gotBoostOnly := appendOutputGain("silenceremove=start_periods=1", 0)
	wantBoostOnly := "silenceremove=start_periods=1,equalizer=f=31:t=q:w=1.41:g=4.5,alimiter=limit=0.98:attack=2:release=40"
	if gotBoostOnly != wantBoostOnly {
		t.Errorf("appendOutputGain (EQ boost, 0dB gain) = %q, want %q", gotBoostOnly, wantBoostOnly)
	}

	// 2. EQ cut-only (< 0 dB) with OutputGainDB = 0 should NOT attach unnecessary alimiter
	saveConfig("config.json", AppConfig{
		EQEnabled: true,
		EQBands:   []float64{-3.0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	})
	gotCutOnly := appendOutputGain("", 0)
	wantCutOnly := "equalizer=f=31:t=q:w=1.41:g=-3.0"
	if gotCutOnly != wantCutOnly {
		t.Errorf("appendOutputGain (EQ cut, 0dB gain) = %q, want %q", gotCutOnly, wantCutOnly)
	}

	// 3. EQ + OutputGainDB > 0 should chain EQ -> volume -> single alimiter
	gotCombined := appendOutputGain("", 6.0)
	wantCombined := "equalizer=f=31:t=q:w=1.41:g=-3.0,volume=6.0dB,alimiter=limit=0.98:attack=2:release=40"
	if gotCombined != wantCombined {
		t.Errorf("appendOutputGain (EQ + 6dB gain) = %q, want %q", gotCombined, wantCombined)
	}
}
