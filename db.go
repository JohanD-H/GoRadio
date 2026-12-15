package main

import (
	"database/sql"
	_ "modernc.org/sqlite"
)

func initDB(dbPath string) (*sql.DB, error) {
	// Add busy_timeout (5000ms) and foreign_keys directly to the modernc SQLite DSN
	dsn := dbPath + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	// Single open connection serializes writes cleanly across scanner, player, scheduler, and Web UI
	db.SetMaxOpenConns(1)

	schema := `
	CREATE TABLE IF NOT EXISTS categories (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		track_type TEXT DEFAULT 'music' -- e.g., 'music', 'jingle', 'sweeper'
	);

	CREATE TABLE IF NOT EXISTS tracks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		file_path TEXT UNIQUE NOT NULL,
		artist TEXT DEFAULT 'Unknown Artist',
		title TEXT DEFAULT 'Unknown Title',
		album TEXT DEFAULT '',
		genre TEXT DEFAULT '',
		duration_sec REAL DEFAULT 0,
		play_count INTEGER DEFAULT 0,
		last_played DATETIME,
		enabled BOOLEAN DEFAULT 1,
		category_id INTEGER DEFAULT 1 REFERENCES categories(id)
	);

	CREATE TABLE IF NOT EXISTS play_history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		track_id INTEGER NOT NULL,
		played_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY(track_id) REFERENCES tracks(id)
	);

	CREATE TABLE IF NOT EXISTS events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		schedule_type TEXT DEFAULT 'daily', -- 'interval', 'hourly', 'daily', 'weekly', 'monthly_first', 'monthly_last', 'yearly'
		schedule_value TEXT DEFAULT '',     -- e.g. '15', ':00', '14:30', 'Sun@08:00', '08:00', '12-25@00:01'
		action_type TEXT DEFAULT 'script',  -- 'script', 'clean_missing', 'scan_folder', 'switch_rotation', 'play_category', 'set_volume', 'skip_track'
		action_param TEXT DEFAULT '',       -- script path, category name, rotation name, volume %, or JSON {"dir":"...","cat":"..."}
		trigger_time TEXT DEFAULT '',       -- kept for backwards compatibility
		days_of_week TEXT DEFAULT '0,1,2,3,4,5,6',
		script_path TEXT DEFAULT '',
		enabled BOOLEAN DEFAULT 1
	);

	CREATE INDEX IF NOT EXISTS idx_artist ON tracks(artist);
	CREATE INDEX IF NOT EXISTS idx_last_played ON tracks(last_played);

	CREATE TABLE IF NOT EXISTS rotations (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		active BOOLEAN DEFAULT 0
	);

    CREATE TABLE IF NOT EXISTS rotation_steps (
	   id INTEGER PRIMARY KEY AUTOINCREMENT,
	   rotation_id INTEGER NOT NULL,
	   step_order INTEGER NOT NULL,
	   category_id INTEGER NOT NULL,
	   selection_mode TEXT DEFAULT 'least_recently_played',
	   artist_repeat_min INTEGER DEFAULT 60,
	   track_repeat_min INTEGER DEFAULT 240,
       title_repeat_min INTEGER DEFAULT 120,
       custom_sql TEXT DEFAULT '',
	   FOREIGN KEY(rotation_id) REFERENCES rotations(id) ON DELETE CASCADE,
	   FOREIGN KEY(category_id) REFERENCES categories(id) ON DELETE CASCADE
    );

	INSERT OR IGNORE INTO categories (id, name) VALUES (1, 'Normal');

	CREATE TABLE IF NOT EXISTS event_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		event_name TEXT NOT NULL,
		status TEXT NOT NULL,
		details TEXT DEFAULT '',
		ran_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	`
    _, err = db.Exec(schema)
	// Safe migration for existing radio.db files (ignores error if column already exists)
	_, _ = db.Exec(`ALTER TABLE rotation_steps ADD COLUMN title_repeat_min INTEGER DEFAULT 120`)
    	_, _ = db.Exec(`ALTER TABLE events ADD COLUMN schedule_type TEXT DEFAULT 'daily'`)
	_, _ = db.Exec(`ALTER TABLE events ADD COLUMN schedule_value TEXT DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE events ADD COLUMN action_type TEXT DEFAULT 'script'`)
	_, _ = db.Exec(`ALTER TABLE events ADD COLUMN action_param TEXT DEFAULT ''`)
	_, _ = db.Exec(`UPDATE events SET schedule_type = 'hourly', schedule_value = SUBSTR(trigger_time, 2) WHERE schedule_value = '' AND trigger_time LIKE '*:%'`)
	_, _ = db.Exec(`UPDATE events SET schedule_type = 'daily', schedule_value = trigger_time WHERE schedule_value = '' AND trigger_time != ''`)
	_, _ = db.Exec(`UPDATE events SET action_param = script_path WHERE action_param = '' AND script_path != ''`)

	_, _ = db.Exec(`ALTER TABLE rotation_steps ADD COLUMN custom_sql TEXT DEFAULT ''`)

	return db, err
}
