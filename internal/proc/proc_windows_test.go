//go:build windows

package proc

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aymanbagabas/go-pty"
	"github.com/charmbracelet/x/ansi"
)

func TestProcConsoleLeakChild(t *testing.T) {
	if os.Getenv("UPDATER_PROC_CONSOLE_CHILD") != "1" {
		return
	}
	file, err := os.OpenFile("CON", os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("open CON: %v", err)
	}
	_, _ = file.WriteString("CONSOLE-LEAK-MARKER\r\n")
	_ = file.Close()
}

func TestProcConsoleIsolationProbe(t *testing.T) {
	if os.Getenv("UPDATER_PROC_CONSOLE_PROBE") != "1" {
		return
	}
	result, err := Run(context.Background(), []string{os.Args[0], "-test.run=^TestProcConsoleLeakChild$"}, Options{
		Env: []string{
			"UPDATER_PROC_CONSOLE_CHILD=1",
			"UPDATER_LOG_LEVEL=off",
		},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Code != 0 {
		t.Fatalf("child code = %d, stderr = %q", result.Code, result.Stderr)
	}
	fmt.Println("after-run")
}

func TestCapturedChildrenCannotWriteToConsole(t *testing.T) {
	term, err := pty.New()
	if err != nil {
		t.Skipf("cannot open ConPTY: %v", err)
	}
	defer term.Close()
	if err := term.Resize(100, 30); err != nil {
		t.Fatalf("resize: %v", err)
	}

	command := term.Command(os.Args[0], "-test.run=^TestProcConsoleIsolationProbe$")
	command.Env = append(os.Environ(),
		"UPDATER_PROC_CONSOLE_PROBE=1",
		"UPDATER_LOG_LEVEL=off",
	)
	if err := command.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		if command.Process != nil {
			_ = command.Process.Kill()
		}
	})

	var (
		mu  sync.Mutex
		buf strings.Builder
	)
	go func() {
		chunk := make([]byte, 4096)
		for {
			n, readErr := term.Read(chunk)
			if n > 0 {
				mu.Lock()
				buf.Write(chunk[:n])
				mu.Unlock()
			}
			if readErr != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	deadline := time.Now().Add(20 * time.Second)
	var waitErr error
	waited := false
	for time.Now().Before(deadline) {
		mu.Lock()
		seen := strings.Contains(buf.String(), "after-run")
		mu.Unlock()
		if seen && waited {
			break
		}
		select {
		case waitErr = <-done:
			waited = true
		case <-time.After(25 * time.Millisecond):
		}
		if waited && waitErr != nil {
			break
		}
	}
	mu.Lock()
	screen := ansi.Strip(buf.String())
	mu.Unlock()
	if waitErr != nil {
		t.Fatalf("probe failed: %v\nscreen:\n%s", waitErr, screen)
	}
	if !strings.Contains(screen, "after-run") {
		t.Fatalf("probe did not finish; screen:\n%s", screen)
	}
	if strings.Contains(screen, "CONSOLE-LEAK-MARKER") {
		t.Fatalf("captured child wrote to our console; screen:\n%s", screen)
	}
}
