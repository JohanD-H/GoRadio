/*

    How You Can Use This:

    - Wipe and re-scan in one command: go run . --delete -scan "D:\Path\To\Your\Music"
    - Wipe, re-scan, and start playing immediately: go run . --delete -scan "D:\Path\To\Your\Music" -play
    - Normal scan (keeps play counts and history): go run . -scan "D:\Path\To\Your\Music"
    - All: go run . --delete -scan "C:/Music/Normal" -category "Normal" -play
    - Verbose (go run . -v -scan "C:/Music/Normal" -category "Normal")
    - Find the sound device name: go run . -devices
    - Play throught specific sound card: o run . -play -device "CABLE Input (VB-Audio Virtual Cable)"

*/

package main

import (
	"flag"
	"fmt"
	"log"
	"os"
)

func main() {
	scanPath := flag.String("scan", "", "Directory path to scan for audio files")
	category := flag.String("category", "", "Optional category name to assign to all scanned files")
	play := flag.Bool("play", false, "Start the auto-DJ playback loop")
	dbPath := flag.String("db", "radio.db", "Path to SQLite database file")
	deleteDB := flag.Bool("delete", false, "Delete the existing database file before running")
    clean := flag.Bool("clean", false, "Remove tracks from database whose files no longer exist on disk")
	verbose := flag.Bool("v", false, "Print every track individually during scanning")
	listDevs := flag.Bool("devices", false, "List available audio playback devices and exit")
	deviceName := flag.String("device", "", "Audio output device name (e.g., \"CABLE Input (VB-Audio Virtual Cable)\")")
	port := flag.Int("port", 8080, "Port for the Web UI")
    
	flag.Parse()

	if *listDevs {
		listAudioDevices()
		return
	}

	if *deleteDB {
		if err := os.Remove(*dbPath); err != nil && !os.IsNotExist(err) {
			log.Fatalf("Failed to delete database %s: %v", *dbPath, err)
		}
		fmt.Println("Deleted existing database:", *dbPath)
	}

	db, err := initDB(*dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if *clean {
		fmt.Println("Checking database for missing files...")
		if err := cleanMissingTracks(db); err != nil {
			log.Fatal(err)
		}
	}

	if *scanPath != "" {
		fmt.Println("Scanning directory:", *scanPath)
		if err := scanDirectory(db, *scanPath, *category, *verbose); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Scan complete.")
	}

	if *play {
		engine := &PlayerEngine{}
		go startEventScheduler(db, engine)
		go startWebServer(db, engine, *port)
		startPlaybackLoop(db, engine, *deviceName)
	}
}
