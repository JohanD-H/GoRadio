package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os/exec"
	"path/filepath"
    "runtime"
	"strings"
	"sync"
	"time"
)

type AudioBackend interface {
	// Play blocks until playback finishes or Stop() is called.
	// getVol is polled continuously so volume sliders and TTS ducking apply live without restarting!
	Play(filePath string, offsetSec float64, endSec float64, silenceAF string, outputGainDB float64, overlayWav string, wavDur float64, duckTarget int, deviceName string, getVol func() int) error
	Stop()
}

func newAudioBackend(backendName string) AudioBackend {
	if strings.EqualFold(strings.TrimSpace(backendName), "mpv") {
		return &MPVBackend{}
	}
	return &FFmpegPCMBackend{}
}

// ============================================================================
// 1. FFmpeg Native PCM Backend (Zero external player, instant live Go gain)
// ============================================================================

type FFmpegPCMBackend struct {
	mu        sync.Mutex
	activeCmd *exec.Cmd
	stopped   bool
}

func (b *FFmpegPCMBackend) Stop() {
	b.mu.Lock()
	b.stopped = true
	cmd := b.activeCmd
	b.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (b *FFmpegPCMBackend) Play(filePath string, offsetSec float64, endSec float64, silenceAF string, outputGainDB float64, overlayWav string, wavDur float64, duckTarget int, deviceName string, getVol func() int) error {
	b.mu.Lock()
	b.stopped = false
	b.mu.Unlock()

	args := []string{"-v", "quiet"}
	if isLineInURI(filePath) {
		dev := parseLineInDevice(filePath)
		args = append(args, "-fflags", "nobuffer", "-flags", "low_delay")
		switch runtime.GOOS {
		case "windows":
			if strings.EqualFold(dev, "default") {
				if devs, err := getAudioInputDevices(); err == nil && len(devs) > 0 {
					dev = devs[0]
				}
			}
			args = append(args, "-f", "dshow", "-i", "audio="+dev)
		case "darwin":
			// Accepts "[0] Built-in Microphone" or "0" -> ":0"
			idx := "0"
			if strings.HasPrefix(dev, "[") {
				if end := strings.Index(dev, "]"); end > 1 {
					idx = dev[1:end]
				}
			} else if !strings.EqualFold(dev, "default") {
				idx = dev
			}
			args = append(args, "-f", "avfoundation", "-i", ":"+idx)
		default: // linux (PulseAudio / PipeWire)
			args = append(args, "-f", "pulse", "-i", dev)
		}
	} else if isStreamURL(filePath) {
		args = append(args,
			"-reconnect", "1",
			"-reconnect_streamed", "1",
			"-reconnect_delay_max", "5",
			"-i", filePath,
		)
	} else {
		if offsetSec > 0.01 && overlayWav == "" {
			args = append(args, "-ss", fmt.Sprintf("%.3f", offsetSec))
		}
		args = append(args, "-i", filePath)
		if endSec > offsetSec && overlayWav == "" {
			args = append(args, "-t", fmt.Sprintf("%.3f", endSec-offsetSec))
		}
	}

	if overlayWav != "" {
		if wavDur <= 0 {
			wavDur = 4.0
		}
		escapedWav := strings.ReplaceAll(filepath.ToSlash(overlayWav), ":", `\:`)
		escapedWav = strings.ReplaceAll(escapedWav, "'", `\'`)

		masterNow := getVol()
		duckRatio := 1.0
		if masterNow > 0 && duckTarget < masterNow {
			duckRatio = float64(duckTarget) / float64(masterNow)
		} else if masterNow == 0 {
			duckRatio = 0.0
		}

		songChain := "aresample=44100,aformat=channel_layouts=stereo"
		if silenceAF != "" {
			songChain = silenceAF + "," + songChain
		}
		songChain = appendOutputGain(songChain, outputGainDB)

		voChain := appendOutputGain("aresample=44100,aformat=channel_layouts=stereo", outputGainDB)

		af := fmt.Sprintf(
			"%s,volume=enable='lt(t,%.2f)':volume=%.2f:eval=frame[bg];amovie='%s',%s[vo];[bg][vo]amix=inputs=2:duration=first:dropout_transition=0:normalize=0",
			songChain, wavDur+0.25, duckRatio, escapedWav, voChain,
		)
		args = append(args, "-af", af)
	} else {
		af := appendOutputGain(silenceAF, outputGainDB)
		if af != "" {
			args = append(args, "-af", af)
		}
	}

	// Output raw 16-bit little-endian stereo PCM at 44.1kHz to stdout
	args = append(args, "-f", "s16le", "-acodec", "pcm_s16le", "-ar", "44100", "-ac", "2", "pipe:1")

	cmd := exec.Command("ffmpeg", args...)
    inheritParentPriority(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	b.mu.Lock()
	b.activeCmd = cmd
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		b.activeCmd = nil
		b.mu.Unlock()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	// Stream PCM through OS audio device with live in-memory volume scaling
	return playPCMStream(stdout, deviceName, getVol, func() bool {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.stopped
	})
}

// scalePCM16 applies live volume gain (0..100) to 16-bit signed little-endian PCM samples in-place.
func scalePCM16(buf []byte, vol int) {
	if vol >= 100 {
		return
	}
	if vol <= 0 {
		for i := range buf {
			buf[i] = 0
		}
		return
	}
	// Smooth perceptual-friendly scaling while keeping 100% exact at 100
	gain := float64(vol) / 100.0
	for i := 0; i+1 < len(buf); i += 2 {
		sample := int16(binary.LittleEndian.Uint16(buf[i : i+2]))
		scaled := int32(math.Round(float64(sample) * gain))
		if scaled > 32767 {
			scaled = 32767
		} else if scaled < -32768 {
			scaled = -32768
		}
		binary.LittleEndian.PutUint16(buf[i:i+2], uint16(int16(scaled)))
	}
}

// ============================================================================
// 2. MPV Backend (Live JSON IPC volume control, zero restarts)
// ============================================================================

type MPVBackend struct {
	mu        sync.Mutex
	activeCmd *exec.Cmd
	ipcPath   string
	stopped   bool
}

func (m *MPVBackend) Stop() {
	m.mu.Lock()
	m.stopped = true
	cmd := m.activeCmd
	ipc := m.ipcPath
	m.mu.Unlock()

	if ipc != "" {
		_ = sendMPVCommand(ipc, `{"command":["quit"]}`)
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (m *MPVBackend) UpdateEQ(silenceAF string, outputGainDB float64) {
	m.mu.Lock()
	ipc := m.ipcPath
	m.mu.Unlock()
	if ipc == "" {
		return
	}
	af := appendOutputGain(silenceAF, outputGainDB)
	if af == "" {
		_ = sendMPVCommand(ipc, `{"command":["set_property","af",""]}`)
	} else {
		_ = sendMPVCommand(ipc, fmt.Sprintf(`{"command":["set_property","af","lavfi=[%s]"]}`, af))
	}
}

func (m *MPVBackend) Play(filePath string, offsetSec float64, endSec float64, silenceAF string, outputGainDB float64, overlayWav string, wavDur float64, duckTarget int, deviceName string, getVol func() int) error {
	ipcPath := defaultMPVIPCPath()

	m.mu.Lock()
	m.stopped = false
	m.ipcPath = ipcPath
	m.mu.Unlock()

	initVol := getVol()
	args := []string{
		"--no-video",
		"--no-terminal",
		fmt.Sprintf("--volume=%d", initVol),
		"--input-ipc-server=" + ipcPath,
	}

	if deviceName != "" {
		if dev := resolveMPVDevice(deviceName); dev != "" {
			args = append(args, "--audio-device="+dev)
		}
	}

	if !isStreamURL(filePath) && !isLineInURI(filePath) && overlayWav == "" {
		if offsetSec > 0.01 {
			args = append(args, fmt.Sprintf("--start=%.3f", offsetSec))
		}
		if endSec > offsetSec {
			args = append(args, fmt.Sprintf("--end=%.3f", endSec))
		}
	}

	if overlayWav != "" {
		if wavDur <= 0 {
			wavDur = 4.0
		}
		escapedWav := strings.ReplaceAll(filepath.ToSlash(overlayWav), ":", `\:`)
		escapedWav = strings.ReplaceAll(escapedWav, "'", `\'`)

		duckRatio := 1.0
		if initVol > 0 && duckTarget < initVol {
			duckRatio = float64(duckTarget) / float64(initVol)
		} else if initVol == 0 {
			duckRatio = 0.0
		}

		songChain := "aresample=44100,aformat=channel_layouts=stereo"
		if silenceAF != "" {
			songChain = silenceAF + "," + songChain
		}
		songChain = appendOutputGain(songChain, outputGainDB)

		voChain := appendOutputGain("aresample=44100,aformat=channel_layouts=stereo", outputGainDB)

		af := fmt.Sprintf(
			"%s,volume=enable='lt(t,%.2f)':volume=%.2f:eval=frame[bg];amovie='%s',%s[vo];[bg][vo]amix=inputs=2:duration=first:dropout_transition=0:normalize=0",
			songChain, wavDur+0.25, duckRatio, escapedWav, voChain,
		)
		args = append(args, "--af=lavfi=["+af+"]")
	} else {
		af := appendOutputGain(silenceAF, outputGainDB)
		if af != "" {
			args = append(args, "--af=lavfi=["+af+"]")
		}
	}

	targetInput := filePath
	if isLineInURI(filePath) {
		dev := parseLineInDevice(filePath)
		args = append(args, "--profile=low-latency", "--untimed", "--cache=no")
		switch runtime.GOOS {
		case "windows":
			if strings.EqualFold(dev, "default") {
				if devs, err := getAudioInputDevices(); err == nil && len(devs) > 0 {
					dev = devs[0]
				}
			}
			targetInput = "avdevice://dshow:audio=" + dev
		case "darwin":
			idx := "0"
			if strings.HasPrefix(dev, "[") {
				if end := strings.Index(dev, "]"); end > 1 {
					idx = dev[1:end]
				}
			} else if !strings.EqualFold(dev, "default") {
				idx = dev
			}
			targetInput = "avdevice://avfoundation::" + idx
		default: // linux
			targetInput = "avdevice://pulse:" + dev
		}
	}
	args = append(args, targetInput)

	cmd := exec.Command("mpv", args...)
    inheritParentPriority(cmd)
	var stderrBuf strings.Builder
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		return err
	}

	m.mu.Lock()
	m.activeCmd = cmd
	m.mu.Unlock()

	// Background poller pushes live volume updates over IPC whenever volume or ducking changes
	doneCh := make(chan struct{})
	go func() {
		lastVol := -1 // force initial sync once IPC pipe is ready
		ticker := time.NewTicker(40 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-doneCh:
				return
			case <-ticker.C:
				curVol := getVol()
				if curVol != lastVol {
					if sendMPVCommand(ipcPath, fmt.Sprintf(`{"command":["set_property","volume",%d]}`, curVol)) == nil {
						lastVol = curVol
					}
				}
			}
		}
	}()

	err := cmd.Wait()
	close(doneCh)

	m.mu.Lock()
	m.activeCmd = nil
	m.ipcPath = ""
	m.mu.Unlock()

	if err != nil {
		if msg := strings.TrimSpace(stderrBuf.String()); msg != "" {
			return fmt.Errorf("%v: %s", err, msg)
		}
	}
	return err
}

// Helper to drain reader completely
func readFullChunk(r io.Reader, buf []byte) (int, error) {
	return io.ReadFull(r, buf)
}
