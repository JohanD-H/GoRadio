/*

    How You Can Use This:

    - Wipe and re-scan in one command: go run . --delete -scan "D:\Path\To\Your\Music"
    - Wipe, re-scan, and start playing immediately: go run . --delete -scan "D:\Path\To\Your\Music" -play
    - Normal scan (keeps play counts and history): go run . -scan "D:\Path\To\Your\Music"
    - All: go run . --delete -scan "C:/Music/Normal" -category "Normal" -play
    - Verbose (go run . -v -scan "C:/Music/Normal" -category "Normal")
    - Find the sound device name: go run . -devices
    - Play throught specific sound card: o run . -play -device "CABLE Input (VB-Audio Virtual Cable)"

    To compile:

    # Windows 64-bit
    $env:GOOS="windows"; $env:GOARCH="amd64"; $env:CGO_ENABLED="1"; go build -o goradio-windows.exe

    # Linux 64-bit
    $env:GOOS="linux"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o goradio-linux

    # macOS (Apple Silicon)
    & { $env:GOOS="darwin"; $env:GOARCH="arm64"; $env:CGO_ENABLED="0"; go build -o goradio-macos-arm64 }
    # macOS (Intel)
    & { $env:GOOS="darwin"; $env:GOARCH="amd64"; $env:CGO_ENABLED="0"; go build -o goradio-macos-amd64 }
    
    // @{ silence = @{ trim_start = $true; trim_end = $true; threshold_db = -48 } } | ConvertTo-Json -Compress)

    In case of a crash, and before restarting GoRadio, try: http://localhost:8080/debug/goroutine?debug=2
    See what is reported: GoRadio will print the exact file name and line number where it is stuck.
*/

package main

import (
	"flag"
	"fmt"
	"log"
	"os"
    "os/exec"
    "os/signal"
    "sync/atomic"
    "syscall"
)

var version = "dev"
var restartRequested atomic.Bool

func main() {
	cfgFile := flag.String("config", "config.json", "Path to configuration file")
	scanPath := flag.String("scan", "", "Directory path to scan for audio files")
	category := flag.String("category", "", "Optional category name to assign to all scanned files")
	verbose := flag.Bool("v", false, "Print every track individually during scanning")
	play := flag.Bool("play", false, "Start the auto-DJ playback loop")
	dbPath := flag.String("db", "", "Path to SQLite database file (overrides config.json)")
	deleteDB := flag.Bool("delete", false, "Delete the existing database file before running")
	clean := flag.Bool("clean", false, "Remove tracks from database whose files no longer exist on disk")
	listDevs := flag.Bool("devices", false, "List available audio playback devices and exit")
	deviceName := flag.String("device", "", "Audio output device name (overrides config.json)")
	port := flag.Int("port", 0, "Port for the Web UI (overrides config.json)")
	showVersion := flag.Bool("version", false, "Print GoRadio version and exit")

	flag.Parse()

    startConsoleCapture()
    
	if *showVersion {
		fmt.Println("GoRadio", version)
		os.Exit(0)
	}

	if *listDevs {
		listAudioDevices()
		return
	}

	cfg := loadConfig(*cfgFile)
	if *dbPath != "" {
		cfg.DBPath = *dbPath
	}
	if *deviceName != "" {
		cfg.AudioDevice = *deviceName
	}
	if *port > 0 {
		cfg.WebPort = *port
	}
    applyProcessPriority(cfg.ProcessPriority)

	if *deleteDB {
		if err := os.Remove(cfg.DBPath); err != nil && !os.IsNotExist(err) {
			log.Fatalf("Failed to delete database %s: %v", cfg.DBPath, err)
		}
		fmt.Println("Deleted existing database:", cfg.DBPath)
	}

	db, err := initDB(cfg.DBPath)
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

    globalStreamer.StartOrReload(cfg)
    defer globalStreamer.Stop()

	// Start server & playback engine unless running a one-off CLI scan/clean without -play
	shouldRunServer := *play || (*scanPath == "" && !*clean)
	if shouldRunServer {
		engine := &PlayerEngine{volume: cfg.Volume, duckVol: -1}
		shutdownCh := make(chan struct{})

		go startEventScheduler(db, engine)
		go startWebServer(db, engine, cfg.WebPort, shutdownCh)
		go startPlaybackLoop(db, engine, cfg.AudioDevice)

		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

		select {
		case sig := <-sigCh:
			fmt.Printf("\nReceived signal (%v), shutting down GoRadio...\n", sig)
		case <-shutdownCh:
			fmt.Println("\nShutdown requested from Web UI, shutting down GoRadio...")
		}
        
		cartwall.StopAll()
		engine.Stop()
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE);`)
		_ = db.Close()
		fmt.Println("GoRadio stopped cleanly.")

		if restartRequested.Load() {
			// Under Linux systemd (INVOCATION_ID is set), exiting cleanly lets systemd Restart=always relaunch it
			if os.Getenv("INVOCATION_ID") == "" {
				if exe, err := os.Executable(); err == nil {
					cmd := exec.Command(exe, os.Args[1:]...)
					cmd.Stdout = os.Stdout
					cmd.Stderr = os.Stderr
					cmd.Stdin = os.Stdin
					_ = cmd.Start()
				}
			}
		}
	}
}

