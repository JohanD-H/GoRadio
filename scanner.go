package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

var audioExts = map[string]bool{
	".mp3": true, ".flac": true, ".ogg": true, ".wav": true,
	".m4a": true, ".aac": true, ".wma": true, ".opus": true,
	".aiff": true, ".mp4": true,
}

type ffprobeOutput struct {
	Format struct {
		Duration string            `json:"duration"`
		Tags     map[string]string `json:"tags"`
	} `json:"format"`
}

func cleanMissingTracks(db *sql.DB) error {
	rows, err := db.Query(`SELECT id, file_path FROM tracks`)
	if err != nil {
		return err
	}
	defer rows.Close()

	var missingIDs []int
	for rows.Next() {
		var id int
		var path string
		if err := rows.Scan(&id, &path); err == nil {
			if isStreamURL(path) || isLineInURI(path) {
                continue
            }
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				missingIDs = append(missingIDs, id)
				fmt.Printf("Removing missing file from DB: %s\n", path)
			}
		}
	}

	for _, id := range missingIDs {
		_, _ = db.Exec(`DELETE FROM play_history WHERE track_id = ?`, id)
		_, _ = db.Exec(`DELETE FROM tracks WHERE id = ?`, id)
	}

	fmt.Printf("Cleanup complete. Removed %d missing tracks.\n", len(missingIDs))
	return nil
}

func scanDirectory(db *sql.DB, rootDir string, forcedCategory string, verbose bool) error {
	indexedCount := 0
	skippedCount := 0

	err := filepath.WalkDir(rootDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(path))
		if !audioExts[ext] {
			return nil
		}

		// Skip ffprobe if this exact file path is already indexed
		var exists int
		if err := db.QueryRow(`SELECT 1 FROM tracks WHERE file_path = ?`, path).Scan(&exists); err == nil {
			skippedCount++
			if !verbose {
				fmt.Printf("\rScanning... Indexed: %d | Already in DB: %d", indexedCount, skippedCount)
			}
			return nil
		}

		cmd := exec.Command("ffprobe", "-v", "quiet", "-print_format", "json", "-show_format", path)
		out, err := cmd.Output()

		var duration float64
		artist := "Unknown Artist"
		title := strings.TrimSuffix(d.Name(), ext)
		album := ""
		genre := ""

		if err == nil {
			// Sanitize invalid UTF-8 bytes from legacy ID3 tags so json.Unmarshal never fails
			cleanOut := bytes.ToValidUTF8(out, []byte("?"))

			var data ffprobeOutput
			if jsonErr := json.Unmarshal(cleanOut, &data); jsonErr == nil {
				duration, _ = strconv.ParseFloat(data.Format.Duration, 64)
				artist = getTag(data.Format.Tags, "artist", artist)
				title = getTag(data.Format.Tags, "title", title)
				album = getTag(data.Format.Tags, "album", "")
				genre = getTag(data.Format.Tags, "genre", "")
			} else {
				fmt.Printf("\n[TAG WARNING] %s (using filename fallback): %v\n", path, jsonErr)
			}
		} else {
			fmt.Printf("\n[FFPROBE WARNING] %s (using filename fallback): %v\n", path, err)
		}

		categoryName := forcedCategory
		if categoryName == "" {
			relPath, err := filepath.Rel(rootDir, path)
			categoryName = "Uncategorized"
			if err == nil {
				parts := strings.Split(relPath, string(filepath.Separator))
				if len(parts) > 1 {
					categoryName = parts[0]
				}
			}
		}

		var categoryID int
		_, _ = db.Exec(`INSERT OR IGNORE INTO categories (name) VALUES (?)`, categoryName)
		_ = db.QueryRow(`SELECT id FROM categories WHERE name = ?`, categoryName).Scan(&categoryID)

		_, err = db.Exec(`
			INSERT INTO tracks (file_path, artist, title, album, genre, duration_sec, category_id)
			VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(file_path) DO UPDATE SET
				artist=excluded.artist, title=excluded.title, duration_sec=excluded.duration_sec, category_id=excluded.category_id`,
			path, artist, title, album, genre, duration, categoryID,
		)
		if err == nil {
			indexedCount++
			if verbose {
				fmt.Printf("[%d] Indexed: %s - %s (%.1fs)\n", indexedCount, artist, title, duration)
			} else {
				fmt.Printf("\rScanning... Indexed: %d | Already in DB: %d", indexedCount, skippedCount)
			}
		} else {
			fmt.Printf("\nDB insert error on %s: %v\n", path, err)
		}
		return nil
	})

	// Print a clean newline when the in-place counter finishes
	if !verbose {
		fmt.Println()
	}
	return err
}

// Helper to handle case-insensitive tag keys (e.g. "ARTIST" vs "artist")
func getTag(tags map[string]string, key, fallback string) string {
	for k, v := range tags {
		if strings.EqualFold(k, key) && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return fallback
}
