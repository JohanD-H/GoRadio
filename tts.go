package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
    "regexp"
	"runtime"
	"strings"
	"sync"
    "time"
)

type AnnouncementConfig struct {
	Enabled       bool     `json:"enabled"`
	SelectionMode string   `json:"selection_mode"` // "random" or "sequential"
	PlaybackMode  string   `json:"playback_mode"`  // "overlay" or "separate"
	DuckVolume    int      `json:"duck_volume"`    // e.g. 25
	Categories    []string `json:"categories"`     // e.g. ["Normal", "Christmas"] (empty = all)
	PreEveryN     int      `json:"pre_every_n"`    // 0 = off, 1 = every song, 3 = every 3rd
	PostEveryN    int      `json:"post_every_n"`   // 0 = off, 5 = every 5th
	PostListAll   bool     `json:"post_list_all"`  // true = list all N tracks via %recent_tracks%
	Pre           []string `json:"pre"`
	Post          []string `json:"post"`
}

type Announcer struct {
	mu           sync.Mutex
	preCounter   int
	postCounter  int
	preSeqIdx    int
	postSeqIdx   int
	recentTracks []QueueItem
}

var ttsMu sync.Mutex

func cleanupOldTTSFiles() {
	pattern := filepath.Join(os.TempDir(), "goradio_tts_*.wav")
	matches, _ := filepath.Glob(pattern)
	cutoff := time.Now().Add(-2 * time.Minute)
	for _, f := range matches {
		if info, err := os.Stat(f); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(f)
		}
	}
}

func loadAnnouncements(path string) AnnouncementConfig {
	cfg := AnnouncementConfig{
		Enabled:       false,
		SelectionMode: "random",
		PlaybackMode:  "overlay",
		DuckVolume:    25,
		Categories:    []string{"Normal", "Christmas"},
		PreEveryN:     3,
		PostEveryN:    5,
		PostListAll:   true,
		Pre: []string{
			"Now playing: %artist%, %title%.",
			"Up next: %title%, by %artist%.",
		},
		Post: []string{
			"That was %recent_tracks%.",
		},
	}

	data, err := os.ReadFile(path)
	if err != nil {
		saveAnnouncements(path, cfg)
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.DuckVolume <= 0 {
		cfg.DuckVolume = 25
	}
	return cfg
}

func saveAnnouncements(path string, cfg AnnouncementConfig) {
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0644)
	}
}

func (a *Announcer) isCategoryAllowed(cat string, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, c := range allowed {
		if strings.EqualFold(strings.TrimSpace(c), strings.TrimSpace(cat)) {
			return true
		}
	}
	return false
}

func (a *Announcer) pickTemplate(list []string, mode string, seqIdx *int) string {
	if len(list) == 0 {
		return ""
	}
	if mode == "sequential" {
		idx := *seqIdx % len(list)
		*seqIdx = (*seqIdx + 1) % len(list)
		return list[idx]
	}
	return list[rand.Intn(len(list))]
}

func formatRecentTracks(items []QueueItem) string {
	if len(items) == 0 {
		return ""
	}
	var parts []string
	for _, it := range items {
		parts = append(parts, fmt.Sprintf("%s with %s", it.Artist, it.Title))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	if len(parts) == 2 {
		return parts[0] + ", and " + parts[1]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + ", and " + parts[len(parts)-1]
}

var unknownTokenRe = regexp.MustCompile(`%[a-zA-Z0-9_]+%`)

func expandTokens(tpl string, current QueueItem, recent []QueueItem) (string, error) {
	recentStr := formatRecentTracks(recent)
	if recentStr == "" {
		recentStr = fmt.Sprintf("%s with %s", current.Artist, current.Title)
	}
	r := strings.NewReplacer(
		"%artist%", current.Artist,
		"%Artist%", current.Artist,
		"%ARTIST%", current.Artist,
		"%title%", current.Title,
		"%Title%", current.Title,
		"%TITLE%", current.Title,
		"%track%", current.Title,
		"%Track%", current.Title,
		"%category%", current.Category,
		"%Category%", current.Category,
		"%recent_tracks%", recentStr,
		"%Recent_Tracks%", recentStr,
	)
	out := r.Replace(tpl)

	if bad := unknownTokenRe.FindString(out); bad != "" {
		return "", fmt.Errorf("unknown token %q in template %q", bad, tpl)
	}
	return out, nil
}

// BuildPreAnnouncement returns synthesized WAV path + playback mode if due, or "" if not due
func (a *Announcer) BuildPreAnnouncement(track QueueItem, appCfg AppConfig) (wavPath string, playbackMode string, duckVol int) {
	cfg := loadAnnouncements("announcements.json")
	if !cfg.Enabled || cfg.PreEveryN <= 0 || len(cfg.Pre) == 0 {
		return "", "", 0
	}
	if !a.isCategoryAllowed(track.Category, cfg.Categories) {
		return "", "", 0
	}

	a.mu.Lock()
	a.preCounter++
	due := (a.preCounter % cfg.PreEveryN) == 0
	var tpl string
	if due {
		tpl = a.pickTemplate(cfg.Pre, cfg.SelectionMode, &a.preSeqIdx)
	}
	a.mu.Unlock()

	if !due || tpl == "" {
		return "", "", 0
	}

	text, err := expandTokens(tpl, track, nil)
	if err != nil {
		fmt.Printf("[TTS Skipped] %v\n", err)
		return "", "", 0
	}
	outWav := filepath.Join(os.TempDir(), fmt.Sprintf("goradio_tts_pre_%d.wav", time.Now().UnixNano()))
	if err := synthesizeSpeech(text, outWav, appCfg); err != nil {
		fmt.Printf("[TTS Pre Error] %v\n", err)
		return "", "", 0
	}
	return outWav, cfg.PlaybackMode, cfg.DuckVolume
}

// BuildPostAnnouncement tracks played songs and returns synthesized WAV path when due
func (a *Announcer) BuildPostAnnouncement(track QueueItem, appCfg AppConfig) string {
	cfg := loadAnnouncements("announcements.json")
	if !cfg.Enabled || cfg.PostEveryN <= 0 || len(cfg.Post) == 0 {
		return ""
	}
	if !a.isCategoryAllowed(track.Category, cfg.Categories) {
		return ""
	}

	a.mu.Lock()
	a.postCounter++
	a.recentTracks = append(a.recentTracks, track)
	if len(a.recentTracks) > cfg.PostEveryN {
		a.recentTracks = a.recentTracks[len(a.recentTracks)-cfg.PostEveryN:]
	}

	due := (a.postCounter % cfg.PostEveryN) == 0
	var tpl string
	var snapshot []QueueItem
	if due {
		tpl = a.pickTemplate(cfg.Post, cfg.SelectionMode, &a.postSeqIdx)
		if cfg.PostListAll {
			snapshot = append(snapshot, a.recentTracks...)
		} else {
			snapshot = []QueueItem{track}
		}
		a.recentTracks = nil
	}
	a.mu.Unlock()

	if !due || tpl == "" {
		return ""
	}

	text, err := expandTokens(tpl, track, snapshot)
	if err != nil {
		fmt.Printf("[TTS Skipped] %v\n", err)
		return ""
	}
	outWav := filepath.Join(os.TempDir(), fmt.Sprintf("goradio_tts_post_%d.wav", time.Now().UnixNano()))
	if err := synthesizeSpeech(text, outWav, appCfg); err != nil {
		fmt.Printf("[TTS Post Error] %v\n", err)
		return ""
	}
	return outWav
}

func synthesizeSpeech(text, outWav string, cfg AppConfig) error {
	ttsMu.Lock()
	defer ttsMu.Unlock()
	cleanupOldTTSFiles()

	_ = os.Remove(outWav)

	var cmd *exec.Cmd    
	// 1. Custom CLI executable + arguments (e.g. bin\balcon.exe + -n "%voice%" -t "%text%" -w "%out%")
	if strings.TrimSpace(cfg.TTSBin) != "" {
		rawArgs := cfg.TTSArgs
		if strings.TrimSpace(rawArgs) == "" {
			rawArgs = `-n "%voice%" -t "%text%" -w "%out%"`
		}
		args := splitCommandArgs(rawArgs)
		replacer := strings.NewReplacer(
			"%text%", text,
			"%out%", outWav,
			"%voice%", cfg.TTSVoice,
		)
		for i := range args {
			args[i] = replacer.Replace(args[i])
		}
        
        cleanBin := filepath.FromSlash(strings.TrimSpace(cfg.TTSBin))
		cmd = exec.Command(cleanBin, args...)
		return runAndCapture(cmd)
	}

	// 2. Built-in Windows System.Speech (supports 64-bit SAPI5 + RHVoice voices)
	if runtime.GOOS == "windows" {
		safeText := strings.ReplaceAll(text, `'`, `''`)
		voiceLine := ""
		if strings.TrimSpace(cfg.TTSVoice) != "" {
			safeVoice := strings.ReplaceAll(cfg.TTSVoice, `'`, `''`)
			voiceLine = fmt.Sprintf(`$s.SelectVoice('%s');`, safeVoice)
		}
		ps := fmt.Sprintf(
			`Add-Type -AssemblyName System.Speech; $s = New-Object System.Speech.Synthesis.SpeechSynthesizer; %s $s.SetOutputToWaveFile('%s'); $s.Speak('%s'); $s.Dispose()`,
			voiceLine, outWav, safeText,
		)
		cmd = exec.Command("powershell", "-NoProfile", "-Command", ps)
		return runAndCapture(cmd)
	}

	// 3. Linux: prefer RHVoice-test if installed, fallback to espeak-ng
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("RHVoice-test"); err == nil {
			args := []string{"-o", outWav}
			if cfg.TTSVoice != "" {
				args = append(args, "-p", cfg.TTSVoice)
			}
			cmd = exec.Command("RHVoice-test", args...)
			cmd.Stdin = bytes.NewBufferString(text)
			return runAndCapture(cmd)
		}
		args := []string{"-w", outWav}
		if cfg.TTSVoice != "" {
			args = append(args, "-v", cfg.TTSVoice)
		}
		args = append(args, text)
		cmd = exec.Command("espeak-ng", args...)
		return runAndCapture(cmd)
	}

	// 4. macOS built-in say
	args := []string{"-o", outWav, "--data-format=LEI16@22050"}
	if cfg.TTSVoice != "" {
		args = append(args, "-v", cfg.TTSVoice)
	}
	args = append(args, text)
	cmd = exec.Command("say", args...)
	return runAndCapture(cmd)
}

func runAndCapture(cmd *exec.Cmd) error {
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("%v: %s", err, msg)
		}
		return err
	}
	return nil
}

// Splits a command string into executable + arguments while preserving quoted strings
func splitCommandArgs(cmdLine string) []string {
	var args []string
	var cur strings.Builder
	inQuotes := false

	for i := 0; i < len(cmdLine); i++ {
		c := cmdLine[i]
		if c == '"' {
			inQuotes = !inQuotes
			continue
		}
		if c == ' ' && !inQuotes {
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func getAvailableVoices(ttsBin string) []string {
	var voices []string

	// 1. If Balabolka CLI (balcon) is configured, query its exact SAPI4/SAPI5 voice list
	cleanBin := filepath.FromSlash(strings.TrimSpace(ttsBin))
	if strings.Contains(strings.ToLower(cleanBin), "balcon") {
		if out, err := exec.Command(cleanBin, "-l").Output(); err == nil {
			for _, line := range strings.Split(string(out), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasSuffix(trimmed, ":") {
					continue
				}
				voices = append(voices, trimmed)
			}
			if len(voices) > 0 {
				return voices
			}
		}
	}

	// 2. Windows built-in SAPI5 voices
	if runtime.GOOS == "windows" {
		ps := `Add-Type -AssemblyName System.Speech; (New-Object System.Speech.Synthesis.SpeechSynthesizer).GetInstalledVoices() | ForEach-Object { $_.VoiceInfo.Name }`
		if out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).Output(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				if v := strings.TrimSpace(line); v != "" {
					voices = append(voices, v)
				}
			}
		}
		return voices
	}

	// 3. Linux RHVoice-test or espeak-ng
	if runtime.GOOS == "linux" {
		if out, err := exec.Command("espeak-ng", "--voices").Output(); err == nil {
			for i, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				fields := strings.Fields(line)
				if i > 0 && len(fields) >= 4 {
					voices = append(voices, fields[3])
				}
			}
		}
		return voices
	}

	// 4. macOS say -v ?
	if out, err := exec.Command("say", "-v", "?").Output(); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if idx := strings.Index(line, "  "); idx > 0 {
				voices = append(voices, strings.TrimSpace(line[:idx]))
			}
		}
	}
	return voices
}
