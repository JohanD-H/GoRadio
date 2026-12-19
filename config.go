package main

import (
	"encoding/json"
	"os"
)

type AppConfig struct {
	DBPath             string  `json:"db_path"`
	AudioDevice        string  `json:"audio_device"`
	WebPort            int     `json:"web_port"`
	AutoPlay           bool    `json:"auto_play"`
	SplitMultiArtists  bool    `json:"split_multi_artists"`
	Volume             int     `json:"volume"`
	SayTimeDir         string  `json:"say_time_dir"`
	TTSVoice           string  `json:"tts_voice"`
	TTSBin             string  `json:"tts_bin"`
	TTSArgs            string  `json:"tts_args"`
	TTSCommand         string  `json:"tts_command,omitempty"`
	TrimStartSilence   bool    `json:"trim_start_silence"`
	TrimEndSilence     bool    `json:"trim_end_silence"`
	SilenceThresholdDB int     `json:"silence_threshold_db"`
	PlayerBackend      string  `json:"player_backend"` // "ffmpeg" or "mpv"
	CrossfadeSec       float64 `json:"crossfade_sec"`  // 0 = off, default 4.0
    OutputGainDB       float64 `json:"output_gain_db"`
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
