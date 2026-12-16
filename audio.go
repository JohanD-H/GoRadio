package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func getAudioDevices() ([]string, error) {
	var devices []string

	switch runtime.GOOS {
	case "windows":
		// {0.0.0.*} filters strictly for Playback (Render) endpoints, ignoring all capture devices
		psCmd := `Get-PnpDevice -Class AudioEndpoint -Status OK | Where-Object { $_.InstanceId -like '*{0.0.0.*' } | Select-Object -ExpandProperty FriendlyName`
		out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", psCmd).Output()
		if err != nil {
			return nil, fmt.Errorf("powershell error: %w", err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if name := strings.TrimSpace(line); name != "" {
				devices = append(devices, name)
			}
		}

	case "linux":
		cmd := exec.Command("pactl", "list", "sinks")
		// Force English output regardless of user system language
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("pactl error: %w", err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "Description:") {
				devices = append(devices, strings.TrimSpace(strings.TrimPrefix(trimmed, "Description:")))
			}
		}
	}

	return devices, nil
}

func listAudioDevices() {
	fmt.Println("Available Audio Playback Devices:")
	devs, err := getAudioDevices()
	if err != nil {
		fmt.Printf("  (Could not query devices: %v - using OS default output)\n", err)
		return
	}
	if len(devs) == 0 {
		fmt.Println("  (Using OS default output)")
		return
	}
	for i, d := range devs {
		fmt.Printf("  [%d] %s\n", i+1, d)
	}
}
