package proc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcHelper(t *testing.T) {
	if os.Getenv("PROC_HELPER") != "1" {
		return
	}
	fmt.Println("out-line")
	fmt.Println("second-line")
	fmt.Fprintln(os.Stderr, "err-line")
	os.Exit(3)
}

func TestReturnsOutputAndExitCode(t *testing.T) {
	var lines []string
	result, err := Run(context.Background(), []string{os.Args[0], "-test.run=TestProcHelper"}, Options{
		Env: []string{"PROC_HELPER=1"},
		OnLine: func(stream, line string) {
			lines = append(lines, stream+":"+line)
		},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Code != 3 {
		t.Fatalf("code = %d, want 3", result.Code)
	}
	if strings.TrimSpace(result.Stdout) != "out-line\nsecond-line" {
		t.Fatalf("stdout = %q", result.Stdout)
	}
	if strings.TrimSpace(result.Stderr) != "err-line" {
		t.Fatalf("stderr = %q", result.Stderr)
	}
	joined := strings.Join(lines, "|")
	for _, want := range []string{"out:out-line", "out:second-line", "err:err-line"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing line %q in %q", want, joined)
		}
	}
}

func TestCmdShimRunsWithSpacesAndAmpersand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with space & amp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "shim & test.cmd")
	content := "@echo off\r\necho shim-ok\r\nexit /b 0\r\n"
	if err := os.WriteFile(shim, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	result, err := Run(context.Background(), []string{shim}, Options{Cwd: dir})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Code != 0 || strings.TrimSpace(result.Stdout) != "shim-ok" {
		t.Fatalf("code=%d stdout=%q stderr=%q", result.Code, result.Stdout, result.Stderr)
	}
}

func TestAbortKillsChild(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := Run(ctx, []string{os.Args[0], "-test.run=TestProcSleepHelper"}, Options{
		Env: []string{"PROC_SLEEP_HELPER=1"},
	})
	if err != nil {
		t.Fatalf("expected exit result, got error: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 4*time.Second {
		t.Fatalf("child was not killed promptly: %v", elapsed)
	}
}

func TestProcSleepHelper(t *testing.T) {
	if os.Getenv("PROC_SLEEP_HELPER") != "1" {
		return
	}
	time.Sleep(10 * time.Second)
	os.Exit(0)
}

func TestWhichFallsBack(t *testing.T) {
	if got := Which("definitely-not-a-real-command-xyz", "fallback"); got != "fallback" {
		t.Fatalf("got %q", got)
	}
	if got := Which("cmd.exe", "fallback"); strings.EqualFold(got, "fallback") {
		t.Fatalf("expected cmd.exe to resolve, got %q", got)
	}
}
