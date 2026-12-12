package main

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

func listAudioDevices() {
	fmt.Println("Available Audio Playback Devices:")

	if runtime.GOOS == "windows" {
		// Query Windows Audio Endpoints directly (built-in PowerShell, zero dependencies)
		psCmd := `Get-PnpDevice -Class AudioEndpoint -Status OK | Select-Object -ExpandProperty FriendlyName`
		cmd := exec.Command("powershell", "-NoProfile", "-Command", psCmd)
		out, err := cmd.Output()
		if err != nil {
			fmt.Printf("  Error listing devices: %v\n", err)
			return
		}

		lines := strings.Split(strings.TrimSpace(string(out)), "\n")
		count := 0
		for _, line := range lines {
			name := strings.TrimSpace(line)
			// Filter out microphones/line-ins so only playback devices show
			if name == "" || strings.HasPrefix(name, "Microphone") || strings.HasPrefix(name, "Stereo Mix") || strings.HasPrefix(name, "Virtual Microphone") {
				continue
			}
			count++
			fmt.Printf("  [%d] %s\n", count, name)
		}
		return
	}

	if runtime.GOOS == "linux" {
		// Works on both PulseAudio and PipeWire systems
		cmd := exec.Command("pactl", "list", "sinks")
		out, err := cmd.Output()
		if err != nil {
			fmt.Println("  Could not query PulseAudio/PipeWire sinks (is pactl installed?)")
			return
		}

		count := 0
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "Description:") {
				desc := strings.TrimSpace(strings.TrimPrefix(trimmed, "Description:"))
				count++
				fmt.Printf("  [%d] %s\n", count, desc)
			}
		}
		return
	}

	fmt.Println("  Use your OS sound settings name with -device \"Device Name\"")
}
