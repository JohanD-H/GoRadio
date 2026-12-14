package main

import (
	"encoding/json"
	"os"
)

type AppConfig struct {
	DBPath            string `json:"db_path"`
	AudioDevice       string `json:"audio_device"`
	WebPort           int    `json:"web_port"`
	AutoPlay          bool   `json:"auto_play"`
	SplitMultiArtists bool   `json:"split_multi_artists"`
	Volume            int    `json:"volume"`
	SayTimeDir        string `json:"say_time_dir"`
	TTSVoice          string `json:"tts_voice"`
	TTSBin            string `json:"tts_bin"`
	TTSArgs           string `json:"tts_args"`
	TTSCommand        string `json:"tts_command,omitempty"`
}

func loadConfig(path string) AppConfig {
	cfg := AppConfig{
		DBPath:            "radio.db",
		AudioDevice:       "",
		WebPort:           8080,
		AutoPlay:          true,
		SplitMultiArtists: true,
		Volume:            100,
		SayTimeDir:        "./SayTime",
	}

	data, err := os.ReadFile(path)
	if err != nil {
		saveConfig(path, cfg)
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	return cfg
}

func saveConfig(path string, cfg AppConfig) {
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(path, data, 0644)
	}
}
