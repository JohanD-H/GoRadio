package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

func getAudioDevices() []string {
	var devices []string

	if runtime.GOOS == "windows" {
		psCmd := `Get-PnpDevice -Class AudioEndpoint -Status OK | Select-Object -ExpandProperty FriendlyName`
		out, err := exec.Command("powershell", "-NoProfile", "-Command", psCmd).Output()
		if err != nil {
			return devices
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			name := strings.TrimSpace(line)
			if name == "" || strings.HasPrefix(name, "Microphone") || strings.HasPrefix(name, "Stereo Mix") || strings.HasPrefix(name, "Virtual Microphone") {
				continue
			}
			devices = append(devices, name)
		}
		return devices
	}

	if runtime.GOOS == "linux" {
		out, err := exec.Command("pactl", "list", "sinks").Output()
		if err != nil {
			return devices
		}
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "Description:") {
				devices = append(devices, strings.TrimSpace(strings.TrimPrefix(trimmed, "Description:")))
			}
		}
	}
	return devices
}

func listAudioDevices() {
	fmt.Println("Available Audio Playback Devices:")
	devs := getAudioDevices()
	if len(devs) == 0 {
		fmt.Println("  (Using OS default output)")
		return
	}
	for i, d := range devs {
		fmt.Printf("  [%d] %s\n", i+1, d)
	}
}
