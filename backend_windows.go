//go:build windows

package main

import (
	"fmt"
	"io"
	"os"
    "os/exec"
	"strings"
    "sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmm                   = syscall.NewLazyDLL("winmm.dll")
	procWaveOutOpen         = winmm.NewProc("waveOutOpen")
	procWaveOutPrepareHdr   = winmm.NewProc("waveOutPrepareHeader")
	procWaveOutWrite        = winmm.NewProc("waveOutWrite")
	procWaveOutUnprepareHdr = winmm.NewProc("waveOutUnprepareHeader")
	procWaveOutReset        = winmm.NewProc("waveOutReset")
	procWaveOutClose        = winmm.NewProc("waveOutClose")
	procWaveOutGetNumDevs   = winmm.NewProc("waveOutGetNumDevs")
	procWaveOutGetDevCapsW  = winmm.NewProc("waveOutGetDevCapsW")

	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetCurrentProc   = kernel32.NewProc("GetCurrentProcess")
    
	procGetPriorityClass = kernel32.NewProc("GetPriorityClass")
	procSetPriorityClass = kernel32.NewProc("SetPriorityClass")
)

const (
	normalPriorityClass      = 0x00000020
	aboveNormalPriorityClass = 0x00008000
	highPriorityClass        = 0x00000080
)

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	Size           uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

type waveOutCapsW struct {
	Mid           uint16
	Pid           uint16
	DriverVersion uint32
	Pname         [32]uint16
	Formats       uint32
	Channels      uint16
	Reserved1     uint16
	Support       uint32
}

const (
	waveMapper   = 0xFFFFFFFF
	whdrDone     = 0x00000001
	whdrPrepared = 0x00000002
)

var mpvPipeSeq atomic.Uint64

func defaultMPVIPCPath() string {
	return fmt.Sprintf(`\\.\pipe\goradio-mpv-%d-%d`, os.Getpid(), mpvPipeSeq.Add(1))
}

func applyProcessPriority(level string) {
	var flag uintptr = normalPriorityClass
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "above_normal", "abovenormal":
		flag = aboveNormalPriorityClass
	case "high":
		flag = highPriorityClass
	}
	hProc, _, _ := procGetCurrentProc.Call()
	_, _, _ = procSetPriorityClass.Call(hProc, flag)
}

func inheritParentPriority(cmd *exec.Cmd) {
	hProc, _, _ := procGetCurrentProc.Call()
	prioClass, _, _ := procGetPriorityClass.Call(hProc)
	if prioClass == 0 {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= uint32(prioClass)
}

func resolveWaveOutDeviceID(deviceName string) uintptr {
	if strings.TrimSpace(deviceName) == "" {
		return waveMapper
	}
	numDevs, _, _ := procWaveOutGetNumDevs.Call()
	target := strings.ToLower(strings.TrimSpace(deviceName))
	for i := uintptr(0); i < numDevs; i++ {
		var caps waveOutCapsW
		ret, _, _ := procWaveOutGetDevCapsW.Call(i, uintptr(unsafe.Pointer(&caps)), unsafe.Sizeof(caps))
		if ret == 0 {
			name := strings.ToLower(syscall.UTF16ToString(caps.Pname[:]))
			if name != "" && (strings.HasPrefix(target, name) || strings.Contains(target, name)) {
				return i
			}
		}
	}
	return waveMapper
}

func playPCMStreamBus(r io.Reader, deviceName string, getVol func() int, isStopped func() bool, bus int) error {
	if strings.EqualFold(deviceName, "none") || strings.EqualFold(deviceName, "null") {
		return playPCMHeadless(r, getVol, isStopped)
	}

	wfx := waveFormatEx{
		FormatTag:      1, // WAVE_FORMAT_PCM
		Channels:       2,
		SamplesPerSec:  44100,
		BitsPerSample:  16,
		BlockAlign:     4,
		AvgBytesPerSec: 44100 * 4,
	}

	var hWaveOut uintptr
	devID := resolveWaveOutDeviceID(deviceName)
	ret, _, _ := procWaveOutOpen.Call(
		uintptr(unsafe.Pointer(&hWaveOut)),
		devID,
		uintptr(unsafe.Pointer(&wfx)),
		0, 0, 0,
	)
	if ret != 0 {
		fmt.Printf("[Audio] waveOutOpen failed (code %d), falling back to headless stream output\n", ret)
		return playPCMHeadless(r, getVol, isStopped)
	}
	defer func() {
		procWaveOutReset.Call(hWaveOut)
		procWaveOutClose.Call(hWaveOut)
	}()

	// Triple-buffered 8KB ring (~46ms per buffer) for click-free streaming and instant live volume
	const numBufs = 3
	const bufSize = 8192
	buffers := make([][]byte, numBufs)
	headers := make([]waveHdr, numBufs)
	for i := 0; i < numBufs; i++ {
		buffers[i] = make([]byte, bufSize)
		headers[i].Data = uintptr(unsafe.Pointer(&buffers[i][0]))
		headers[i].BufferLength = bufSize
		procWaveOutPrepareHdr.Call(hWaveOut, uintptr(unsafe.Pointer(&headers[i])), unsafe.Sizeof(headers[i]))
		headers[i].Flags |= whdrDone
	}
	defer func() {
		procWaveOutReset.Call(hWaveOut)
		for i := 0; i < numBufs; i++ {
			procWaveOutUnprepareHdr.Call(hWaveOut, uintptr(unsafe.Pointer(&headers[i])), unsafe.Sizeof(headers[i]))
		}
		procWaveOutClose.Call(hWaveOut)
	}()

	idx := 0
	for {
		if isStopped() {
			return nil
		}
		hdr := &headers[idx]
		for (hdr.Flags & whdrDone) == 0 {
			if isStopped() {
				return nil
			}
			time.Sleep(5 * time.Millisecond)
		}

		n, err := io.ReadFull(r, buffers[idx])
		if n > 0 {
			scalePCM16(buffers[idx][:n], getVol())
            globalStreamer.FeedBusPCM(bus, buffers[idx][:n])
			hdr.BufferLength = uint32(n)
			hdr.Flags &^= whdrDone
			procWaveOutWrite.Call(hWaveOut, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
			idx = (idx + 1) % numBufs
		}
		if err != nil {
			// Wait up to 500ms for remaining queued buffers (~138ms max) to finish draining
			deadline := time.Now().Add(500 * time.Millisecond)
			for i := 0; i < numBufs; i++ {
				for (headers[i].Flags&whdrDone) == 0 && !isStopped() && time.Now().Before(deadline) {
					time.Sleep(5 * time.Millisecond)
				}
			}
			return nil
		}
	}
}

func playPCMStream(r io.Reader, deviceName string, getVol func() int, isStopped func() bool) error {
	return playPCMStreamBus(r, deviceName, getVol, isStopped, 0)
}

func resolveMPVDevice(deviceName string) string {
	target := strings.ToLower(strings.TrimSpace(deviceName))
	if target == "" {
		return ""
	}
	out, err := exec.Command("mpv", "--audio-device=help").Output()
	if err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			trimmed := strings.TrimSpace(line)
			// Format: 'wasapi/{...}' (Friendly Name)
			if strings.HasPrefix(trimmed, "'wasapi/") && strings.Contains(strings.ToLower(trimmed), target) {
				if endQuote := strings.Index(trimmed[1:], "'"); endQuote > 0 {
					return trimmed[1 : endQuote+1]
				}
			}
		}
	}
	return ""
}

func sendMPVCommand(pipePath, jsonCmd string) error {
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		f, err := os.OpenFile(pipePath, os.O_WRONLY, 0)
		if err == nil {
			_, wErr := f.Write([]byte(jsonCmd + "\n"))
			_ = f.Close()
			return wErr
		}
		lastErr = err
		time.Sleep(15 * time.Millisecond)
	}
	return lastErr
}
