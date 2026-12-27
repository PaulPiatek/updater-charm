//go:build windows

package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aymanbagabas/go-pty"
	"github.com/charmbracelet/x/ansi"
)

type screen struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (s *screen) add(chunk string) {
	s.mu.Lock()
	s.buf.WriteString(chunk)
	s.mu.Unlock()
}

func (s *screen) text() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func waitFor(t *testing.T, s *screen, needle string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if strings.Contains(ansi.Strip(s.text()), needle) {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %q; screen:\n%s", needle, ansi.Strip(s.text()))
}

func TestTUIEndToEndWithCustomScript(t *testing.T) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	root := filepath.Dir(filepath.Dir(sourceFile))
	exe := filepath.Join(root, "dist", "updater-charm.exe")
	if _, err := os.Stat(exe); err != nil {
		t.Skip("dist/updater-charm.exe not built; run `go run ./scripts/build` first")
	}

	cwd := t.TempDir()
	home := t.TempDir()
	logs := t.TempDir()

	scriptPath := filepath.Join(cwd, "fake.cmd")
	script := "@echo off\r\necho FAKE-OUTPUT\r\necho [updater] updated 1.0 -> 2.0\r\nexit /b 0\r\n"
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	config := `{"ignore":[],"pin":[],"scripts":[{"name":"fake","path":"` + strings.ReplaceAll(scriptPath, `\`, `\\`) + `"}]}`
	if err := os.WriteFile(filepath.Join(cwd, "updater.config.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}

	term, err := pty.New()
	if err != nil {
		t.Skipf("cannot open ConPTY: %v", err)
	}
	if err := term.Resize(120, 40); err != nil {
		t.Fatalf("resize: %v", err)
	}

	command := term.Command(exe, "--source", "custom")
	command.Dir = cwd
	command.Env = append(os.Environ(),
		"UPDATER_LOG_DIR="+logs,
		"USERPROFILE="+home,
		"HOME="+home,
		"APPDATA="+home,
	)
	if err := command.Start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		if command.Process != nil {
			_ = command.Process.Kill()
		}
		_ = term.Close()
	})
	var out screen
	go func() {
		buffer := make([]byte, 4096)
		for {
			n, readErr := term.Read(buffer)
			if n > 0 {
				out.add(string(buffer[:n]))
			}
			if readErr != nil {
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	waitFor(t, &out, "Choose your sources", 15*time.Second)
	sourcesScreen := ansi.Strip(out.text())
	if !strings.Contains(sourcesScreen, "Custom scripts") {
		t.Fatalf("custom source missing; screen:\n%s", sourcesScreen)
	}
	if strings.Contains(sourcesScreen, "Global npm packages") || strings.Contains(sourcesScreen, "Windows Package Manager") || strings.Contains(sourcesScreen, "Microsoft Store apps") || strings.Contains(sourcesScreen, "Windows Update") {
		t.Fatalf("--source custom leaked real sources; refusing to continue; screen:\n%s", sourcesScreen)
	}

	if _, err := term.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, &out, "Choose upgrades", 15*time.Second)
	waitFor(t, &out, "fake", time.Second)

	if _, err := term.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, &out, "Start the upgrade?", 5*time.Second)

	if _, err := term.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, &out, "All set", 15*time.Second)

	if _, err := term.Write([]byte("\r")); err != nil {
		t.Fatal(err)
	}
	select {
	case waitErr := <-done:
		if waitErr != nil {
			t.Fatalf("app exited with error: %v\nscreen:\n%s", waitErr, ansi.Strip(out.text()))
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("app did not exit after summary; screen:\n%s", ansi.Strip(out.text()))
	}

	entries, err := os.ReadDir(logs)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected a log file in %s (err=%v)", logs, err)
	}
	logText, err := os.ReadFile(filepath.Join(logs, entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{`"event":"session.start"`, `"event":"custom.result"`, `"event":"session.end"`} {
		if !strings.Contains(string(logText), needle) {
			t.Fatalf("log missing %s:\n%s", needle, logText)
		}
	}
}
