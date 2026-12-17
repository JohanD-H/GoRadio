//go:build !windows

package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
    "sync/atomic"
	"time"
)

var mpvSockSeq atomic.Uint64

func defaultMPVIPCPath() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("goradio-mpv-%d-%d.sock", os.Getpid(), mpvSockSeq.Add(1)))
}

func playPCMStream(r io.Reader, deviceName string, getVol func() int, isStopped func() bool) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		// macOS: stream raw PCM via sox/play or afplay fallback
		cmd = exec.Command("play", "-q", "-t", "raw", "-r", "44100", "-e", "signed", "-b", "16", "-c", "2", "-")
	} else {
		// Linux: prefer paplay (PulseAudio/PipeWire), fallback to aplay (ALSA)
		if _, err := exec.LookPath("paplay"); err == nil {
			args := []string{"--raw", "--rate=44100", "--format=s16le", "--channels=2"}
			if deviceName != "" {
				args = append(args, "--device="+deviceName)
			}
			cmd = exec.Command("paplay", args...)
		} else {
			args := []string{"-q", "-t", "raw", "-r", "44100", "-f", "S16_LE", "-c", "2"}
			if deviceName != "" {
				args = append(args, "-D", deviceName)
			}
			cmd = exec.Command("aplay", args...)
		}
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	}()

	buf := make([]byte, 8192)
	for {
		if isStopped() {
			return nil
		}
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			scalePCM16(buf[:n], getVol())
			if _, wErr := stdin.Write(buf[:n]); wErr != nil {
				return wErr
			}
		}
		if err != nil {
			return nil
		}
	}
}

func defaultMPVIPCPath() string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("goradio-mpv-%d.sock", os.Getpid()))
}

func resolveMPVDevice(deviceName string) string {
	if runtime.GOOS == "darwin" {
		return "coreaudio/" + deviceName
	}
	return "pulse/" + deviceName
}

func sendMPVCommand(sockPath, jsonCmd string) error {
	conn, err := net.DialTimeout("unix", sockPath, 100*time.Millisecond)
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = conn.Write([]byte(jsonCmd + "\n"))
	return err
}
