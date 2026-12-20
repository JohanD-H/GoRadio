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

func getAudioInputDevices() ([]string, error) {
	var devices []string

	switch runtime.GOOS {
	case "windows":
		// Query DirectShow audio capture devices directly so names match FFmpeg's `-f dshow -i audio="..."` 100%
		out, _ := exec.Command("ffmpeg", "-hide_banner", "-list_devices", "true", "-f", "dshow", "-i", "dummy").CombinedOutput()
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.Contains(trimmed, "(audio)") {
				// Line looks like: [dshow @ ...] "Microphone (Realtek Audio)" (audio)
				firstQuote := strings.Index(trimmed, `"`)
				lastQuote := strings.LastIndex(trimmed, `"`)
				if firstQuote != -1 && lastQuote > firstQuote {
					name := strings.TrimSpace(trimmed[firstQuote+1 : lastQuote])
					if name != "" {
						devices = append(devices, name)
					}
				}
			}
		}
		if len(devices) == 0 {
			psCmd := `Get-PnpDevice -Class AudioEndpoint -Status OK | Where-Object { $_.InstanceId -like '*{0.0.1.*' } | Select-Object -ExpandProperty FriendlyName`
			if psOut, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", psCmd).Output(); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(string(psOut)), "\n") {
					if name := strings.TrimSpace(line); name != "" {
						devices = append(devices, name)
					}
				}
			}
		}

	case "linux":
		cmd := exec.Command("pactl", "list", "sources")
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("pactl error: %w", err)
		}
		var curName, curDesc string
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "Name:") {
				curName = strings.TrimSpace(strings.TrimPrefix(trimmed, "Name:"))
			} else if strings.HasPrefix(trimmed, "Description:") {
				curDesc = strings.TrimSpace(strings.TrimPrefix(trimmed, "Description:"))
				// Skip ".monitor" loopback sources so only real hardware mics/line-ins appear
				if curName != "" && !strings.HasSuffix(curName, ".monitor") {
					devices = append(devices, curName)
				}
				curName, curDesc = "", ""
				_ = curDesc
			}
		}

	case "darwin":
		// avfoundation lists audio devices after "[AVFoundation indev @ ...] AVFoundation audio devices:"
		out, _ := exec.Command("ffmpeg", "-f", "avfoundation", "-list_devices", "true", "-i", "").CombinedOutput()
		inAudio := false
		for _, line := range strings.Split(string(out), "\n") {
			if strings.Contains(line, "AVFoundation audio devices:") {
				inAudio = true
				continue
			}
			if inAudio && strings.Contains(line, "] [") {
				// Extract "[0] Built-in Microphone" -> "0:Built-in Microphone"
				if idx := strings.Index(line, "] ["); idx != -1 {
					devices = append(devices, strings.TrimSpace(line[idx+2:]))
				}
			}
		}
	}

	return devices, nil
}
