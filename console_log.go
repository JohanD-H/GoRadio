package main

import (
	"bufio"
	"io"
	"os"
	"strings"
	"sync"
)

type ConsoleBuffer struct {
	mu    sync.Mutex
	lines []string
	max   int
}

var appConsole = &ConsoleBuffer{max: 500}

func (cb *ConsoleBuffer) AddLine(line string) {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.lines = append(cb.lines, line)
	if len(cb.lines) > cb.max {
		cb.lines = cb.lines[len(cb.lines)-cb.max:]
	}
}

func (cb *ConsoleBuffer) GetLines() []string {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	out := make([]string, len(cb.lines))
	copy(out, cb.lines)
	return out
}

func (cb *ConsoleBuffer) Clear() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.lines = nil
}

func startConsoleCapture() {
	origOut := os.Stdout
	origErr := os.Stderr

	rOut, wOut, err := os.Pipe()
	if err == nil {
		os.Stdout = wOut
		go captureStream(rOut, origOut)
	}

	rErr, wErr, err := os.Pipe()
	if err == nil {
		os.Stderr = wErr
		go captureStream(rErr, origErr)
	}
}

func captureStream(r *os.File, dest io.Writer) {
	tee := io.TeeReader(r, dest)
	scanner := bufio.NewScanner(tee)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 512*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line != "" {
			appConsole.AddLine(line)
		}
	}
}
