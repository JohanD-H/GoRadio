package main

import (
	"database/sql"
	_ "modernc.org/sqlite"
)

func initDB(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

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
	   trigger_time TEXT NOT NULL, -- e.g. "*:00" (every hour at :00) or "14:30" (daily at 2:30 PM)
	   days_of_week TEXT DEFAULT '0,1,2,3,4,5,6', -- 0=Sun .. 6=Sat
	   script_path TEXT NOT NULL,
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
		selection_mode TEXT DEFAULT 'least_recently_played', -- 'random', 'least_recently_played', 'least_played'
		artist_repeat_min INTEGER DEFAULT 60,
		track_repeat_min INTEGER DEFAULT 240,
		FOREIGN KEY(rotation_id) REFERENCES rotations(id),
		FOREIGN KEY(category_id) REFERENCES categories(id)
	);

	INSERT OR IGNORE INTO categories (id, name) VALUES (1, 'Normal');
	`
	_, err = db.Exec(schema)
	return db, err
}
