package main

import (
	"encoding/json"
	"os"
)

type AppConfig struct {
	DBPath             string    `json:"db_path"`
	AudioDevice        string    `json:"audio_device"`
	WebPort            int       `json:"web_port"`
	AutoPlay           bool      `json:"auto_play"`
	SplitMultiArtists  bool      `json:"split_multi_artists"`
	Volume             int       `json:"volume"`
	SayTimeDir         string    `json:"say_time_dir"`
	TTSVoice           string    `json:"tts_voice"`
	TTSBin             string    `json:"tts_bin"`
	TTSArgs            string    `json:"tts_args"`
	TTSCommand         string    `json:"tts_command,omitempty"`
	TrimStartSilence   bool      `json:"trim_start_silence"`
	TrimEndSilence     bool      `json:"trim_end_silence"`
	SilenceThresholdDB int       `json:"silence_threshold_db"`
	PlayerBackend      string    `json:"player_backend"` // "ffmpeg" or "mpv"
	CrossfadeSec       float64   `json:"crossfade_sec"`  // 0 = off, default 4.0
    OutputGainDB       float64   `json:"output_gain_db"`
	// Built-in HTTP stream (/stream.mp3) & External Icecast/Shoutcast Source
	StreamEnabled      bool      `json:"stream_enabled"`
	StreamBitrate      int       `json:"stream_bitrate"`      // e.g. 128, 192, 320 kbps
	StreamName         string    `json:"stream_name"`         // Station name shown in players
	StreamGenre        string    `json:"stream_genre"`        // e.g. "Hits", "Rock"
	IcecastEnabled     bool      `json:"icecast_enabled"`
	IcecastHost        string    `json:"icecast_host"`        // e.g. "127.0.0.1" or "https://example.com"
	IcecastPort        int       `json:"icecast_port"`        // e.g. 8000
	IcecastMount       string    `json:"icecast_mount"`       // e.g. "/stream.mp3" (or "/" for Shoutcast)
	IcecastUser        string    `json:"icecast_user"`        // default "source"
	IcecastPassword    string    `json:"icecast_password"`
	EQEnabled          bool      `json:"eq_enabled"`
	EQBands            []float64 `json:"eq_bands"` // 10 ISO bands: 31, 62, 125, 250, 500, 1k, 2k, 4k, 8k, 16k Hz (-12 to +12 dB)
    ProcessPriority    string    `json:"process_priority"` // "normal" (default), "above_normal", or "high"
}

func loadConfig(path string) AppConfig {
	cfg := AppConfig{
		DBPath:             "radio.db",
		AudioDevice:        "",
		WebPort:            8080,
		AutoPlay:           true,
		SplitMultiArtists:  true,
		Volume:             100,
		SayTimeDir:         "./SayTime",
		TrimStartSilence:   false,
		TrimEndSilence:     false,
		SilenceThresholdDB: -70,
        CrossfadeSec:       4,
        StreamBitrate:      128,
        IcecastPort:        8000, 
        IcecastMount:       "/stream.mp3",
        IcecastUser:        "source",
	}

	data, err := os.ReadFile(path)
	if err != nil {
		saveConfig(path, cfg)
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
    if cfg.SilenceThresholdDB >= 0 { cfg.SilenceThresholdDB = -50 }
    
    if cfg.PlayerBackend == "" {
	   cfg.PlayerBackend = "ffmpeg"
    }

	return cfg
}

func saveConfig(path string, cfg AppConfig) {
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0644)
	}
}
