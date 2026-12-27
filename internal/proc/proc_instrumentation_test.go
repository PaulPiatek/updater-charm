package proc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"updater-charm/internal/log"
)

func setupProcLog(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("UPDATER_LOG_DIR", dir)
	t.Setenv("UPDATER_LOG_LEVEL", "info")
	t.Setenv("UPDATER_LOG_HEARTBEAT_MS", "")
	t.Setenv("UPDATER_LOG_STALL_MS", "")
	log.Reset()
	log.SetMode(log.ModeHeadless)
	log.SetLevel(log.Info)
	log.Start(log.Fields{"version": "test"})
	t.Cleanup(log.Reset)
	return dir
}

func readLogEntries(t *testing.T, path string) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	out := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line is not JSON: %v\n%s", err, line)
		}
		out = append(out, entry)
	}
	return out
}

func logEvents(entries []map[string]any) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry["event"].(string))
	}
	return out
}

func TestProcLogHangChild(t *testing.T) {
	if os.Getenv("UPDATER_PROC_CHILD") != "hang" {
		return
	}
	fmt.Print("Installing: 95%")
	time.Sleep(500 * time.Millisecond)
}

func TestProcLogFailChild(t *testing.T) {
	if os.Getenv("UPDATER_PROC_CHILD") != "fail" {
		return
	}
	fmt.Print("Downloading: 5%\r\nInstalling: 95%\r\n")
	os.Exit(1)
}

func childEnv(kind string) []string {
	return []string{
		"UPDATER_PROC_CHILD=" + kind,
		"UPDATER_LOG_LEVEL=off",
	}
}

func TestRunLogsProcLifecycleEvents(t *testing.T) {
	setupProcLog(t)
	t.Setenv("UPDATER_LOG_HEARTBEAT_MS", "30")
	t.Setenv("UPDATER_LOG_STALL_MS", "90")

	result, err := Run(context.Background(), []string{os.Args[0], "-test.run=^TestProcLogHangChild$"}, Options{
		Env: childEnv("hang"),
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Code != 0 {
		t.Fatalf("code = %d", result.Code)
	}

	entries := readLogEntries(t, log.Path())
	names := logEvents(entries)
	spawn := indexOf(names, "proc.spawn")
	firstBeat := indexOf(names, "proc.heartbeat")
	stall := indexOf(names, "proc.stall")
	exit := indexOf(names, "proc.exit")
	if spawn < 0 {
		t.Fatalf("missing proc.spawn: %v", names)
	}
	if firstBeat <= spawn {
		t.Fatalf("heartbeat did not follow spawn: %v", names)
	}
	if stall <= spawn {
		t.Fatalf("stall did not follow spawn: %v", names)
	}
	if exit <= stall {
		t.Fatalf("exit did not follow stall: %v", names)
	}

	watched := make([]string, 0)
	for _, entry := range entries {
		event := entry["event"].(string)
		if event == "proc.spawn" {
			childPid, ok := entry["childPid"].(float64)
			if !ok || childPid <= 0 || childPid == float64(os.Getpid()) {
				t.Fatalf("bad childPid: %v", entry["childPid"])
			}
			if entry["style"] != "capture" {
				t.Fatalf("style = %v", entry["style"])
			}
			argv, _ := entry["argv"].([]any)
			joined := make([]string, len(argv))
			for i, arg := range argv {
				joined[i] = fmt.Sprint(arg)
			}
			if !strings.Contains(strings.Join(joined, " "), "TestProcLogHangChild") {
				t.Fatalf("argv = %v", joined)
			}
		}
		if event == "proc.stall" {
			if entry["level"] != "warn" {
				t.Fatalf("stall level = %v", entry["level"])
			}
			elapsed, ok := entry["elapsedMs"].(float64)
			if !ok || elapsed <= 0 {
				t.Fatalf("stall elapsedMs = %v", entry["elapsedMs"])
			}
		}
		if event == "proc.heartbeat" || event == "proc.stall" {
			watched = append(watched, fmt.Sprint(entry["tail"]))
		}
	}
	foundTail := false
	for _, tail := range watched {
		if strings.Contains(tail, "Installing: 95%") {
			foundTail = true
			break
		}
	}
	if !foundTail {
		t.Fatalf("heartbeat/stall tails missing child output: %v", watched)
	}

	count := len(entries)
	time.Sleep(120 * time.Millisecond)
	if got := len(readLogEntries(t, log.Path())); got != count {
		t.Fatalf("timers kept firing after exit: %d -> %d", count, got)
	}
}

func TestRunLogsFailingChildTailAndSessionEnd(t *testing.T) {
	setupProcLog(t)

	result, err := Run(context.Background(), []string{os.Args[0], "-test.run=^TestProcLogFailChild$"}, Options{
		Env: childEnv("fail"),
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if result.Code != 1 {
		t.Fatalf("code = %d", result.Code)
	}
	log.End(result.Code, log.Fields{"interactive": false})

	entries := readLogEntries(t, log.Path())
	names := logEvents(entries)
	if indexOf(names, "proc.spawn") < 0 || indexOf(names, "proc.tail") < 0 {
		t.Fatalf("missing lifecycle events: %v", names)
	}

	var spawn, exit, tail map[string]any
	for _, entry := range entries {
		switch entry["event"] {
		case "proc.spawn":
			spawn = entry
		case "proc.exit":
			exit = entry
		case "proc.tail":
			tail = entry
		}
	}
	if spawn == nil || exit == nil || tail == nil {
		t.Fatalf("missing entries: %v", names)
	}
	childPid, ok := spawn["childPid"].(float64)
	if !ok || childPid <= 0 || childPid == float64(os.Getpid()) {
		t.Fatalf("bad childPid: %v", spawn["childPid"])
	}
	if spawn["style"] != "capture" {
		t.Fatalf("style = %v", spawn["style"])
	}
	if exit["code"] != float64(1) || exit["level"] != "warn" {
		t.Fatalf("bad exit: %v", exit)
	}
	if tail["level"] != "warn" {
		t.Fatalf("tail level = %v", tail["level"])
	}
	if !strings.Contains(fmt.Sprint(tail["stdoutTail"]), "Installing: 95%") {
		t.Fatalf("stdoutTail = %v", tail["stdoutTail"])
	}
	if !strings.Contains(fmt.Sprint(tail["stdoutTail"]), "\r") {
		// CRLF from the child must survive inside the JSON string.
		t.Fatalf("stdoutTail lost CRLF: %q", tail["stdoutTail"])
	}

	last := entries[len(entries)-1]
	if last["event"] != "session.end" || last["exitCode"] != float64(1) || last["level"] != "warn" {
		t.Fatalf("bad session.end: %v", last)
	}
}

func TestRunLogsSpawnFailure(t *testing.T) {
	setupProcLog(t)

	if _, err := Run(context.Background(), []string{"definitely-not-a-real-program-xyz"}, Options{}); err == nil {
		t.Fatal("expected spawn error")
	}

	entries := readLogEntries(t, log.Path())
	names := logEvents(entries)
	if indexOf(names, "proc.spawn.error") < 0 {
		t.Fatalf("missing proc.spawn.error: %v", names)
	}
	if indexOf(names, "proc.exit") >= 0 {
		t.Fatalf("spawn failure must not log proc.exit: %v", names)
	}
	for _, entry := range entries {
		if entry["event"] != "proc.spawn.error" {
			continue
		}
		if entry["level"] != "error" {
			t.Fatalf("spawn error level = %v", entry["level"])
		}
		errField, ok := entry["error"].(map[string]any)
		if !ok || errField["message"] == "" {
			t.Fatalf("spawn error missing error message: %v", entry["error"])
		}
	}
}

func indexOf(values []string, needle string) int {
	for i, value := range values {
		if value == needle {
			return i
		}
	}
	return -1
}
