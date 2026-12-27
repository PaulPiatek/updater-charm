package log

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupLog(t *testing.T, level string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("UPDATER_LOG_DIR", dir)
	t.Setenv("UPDATER_LOG_LEVEL", level)
	t.Setenv("UPDATER_LOG_HEARTBEAT_MS", "")
	t.Setenv("UPDATER_LOG_STALL_MS", "")
	Reset()
	t.Cleanup(Reset)
	return dir
}

func entriesOf(t *testing.T, path string) []map[string]any {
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

func eventsOf(entries []map[string]any) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry["event"].(string))
	}
	return out
}

func TestEnvelopeAndJSONL(t *testing.T) {
	dir := setupLog(t, "info")
	SetLevel(Info)
	SetMode(ModeHeadless)
	file := Start(Fields{"version": "1.2.3"})
	if file == "" {
		t.Fatal("expected a log file")
	}
	if !strings.HasPrefix(file, dir) {
		t.Fatalf("log file %q not in %q", file, dir)
	}
	Log("test.event", Fields{"text": "a\r\nb\nc", "src": "store", "item": "store:x"}, Info)

	entries := entriesOf(t, Path())
	if len(entries) != 2 {
		t.Fatalf("got %d entries", len(entries))
	}
	first := entries[0]
	if first["event"] != "session.start" || first["level"] != "info" {
		t.Fatalf("bad first entry: %v", first)
	}
	if first["mode"] != "headless" || first["version"] != "1.2.3" {
		t.Fatalf("bad envelope fields: %v", first)
	}
	ts, _ := first["ts"].(string)
	if len(ts) != len("2006-01-02T15:04:05.000Z") || !strings.HasSuffix(ts, "Z") {
		t.Fatalf("bad ts: %q", ts)
	}
	if _, ok := first["mono"].(float64); !ok {
		t.Fatalf("mono missing: %v", first["mono"])
	}
	if first["pid"].(float64) != float64(os.Getpid()) {
		t.Fatalf("pid mismatch: %v", first["pid"])
	}
	if first["session"].(string) == "" {
		t.Fatal("session missing")
	}

	second := entries[1]
	if second["text"] != "a\r\nb\nc" || second["src"] != "store" || second["item"] != "store:x" {
		t.Fatalf("bad second entry: %v", second)
	}
	if second["seq"].(float64) != first["seq"].(float64)+1 {
		t.Fatalf("seq not increasing: %v -> %v", first["seq"], second["seq"])
	}
}

func TestClipsFieldsAndCapsLines(t *testing.T) {
	setupLog(t, "info")
	Log("test.long", Fields{"big": strings.Repeat("x", MaxFieldChars*2)}, Info)
	entries := entriesOf(t, Path())
	big := entries[0]["big"].(string)
	if len(big) >= MaxFieldChars+100 {
		t.Fatalf("big was not clipped: %d", len(big))
	}
	if !strings.Contains(big, "more chars") {
		t.Fatalf("missing clip marker: %q", big[len(big)-40:])
	}

	fields := make([]string, 20)
	for i := range fields {
		fields[i] = strings.Repeat("y", MaxFieldChars)
	}
	Log("test.huge", Fields{"fields": fields}, Info)
	entries = entriesOf(t, Path())
	huge := entries[len(entries)-1]
	if huge["event"] != "test.huge" {
		t.Fatalf("event lost: %v", huge)
	}
	data, ok := huge["data"].(map[string]any)
	if !ok || data["dropped"] != "event too large" {
		t.Fatalf("expected dropped marker: %v", huge)
	}
	info, err := os.Stat(Path())
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 64*1024 {
		t.Fatalf("log too large: %d", info.Size())
	}
}

func TestOddValuesNeverThrow(t *testing.T) {
	setupLog(t, "info")
	circular := map[string]any{"name": "loop"}
	circular["self"] = circular
	Log("test.odd", Fields{
		"error":    errors.New("boom"),
		"circular": circular,
		"missing":  nil,
		"nan":      math.NaN(),
	}, Info)
	entries := entriesOf(t, Path())
	entry := entries[0]
	errField, ok := entry["error"].(map[string]any)
	if !ok || errField["message"] != "boom" {
		t.Fatalf("error was not serialised: %v", entry["error"])
	}
	if entry["nan"] != "NaN" {
		t.Fatalf("NaN should be a string: %v", entry["nan"])
	}
	if entry["missing"] != nil {
		t.Fatalf("expected null missing: %v", entry["missing"])
	}
	if _, ok := entry["circular"].(map[string]any); !ok {
		t.Fatalf("circular value missing: %v", entry["circular"])
	}
}

func TestLevelFiltering(t *testing.T) {
	setupLog(t, "warn")
	Log("test.debug", nil, Debug)
	Log("test.info", nil, Info)
	Log("test.warn", nil, Warn)
	Log("test.error", nil, Error)
	got := eventsOf(entriesOf(t, Path()))
	want := []string{"test.warn", "test.error"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestEnvLevelOff(t *testing.T) {
	dir := setupLog(t, "off")
	if Enabled() {
		t.Fatal("expected log to be off")
	}
	if Path() != "" {
		t.Fatal("expected no path")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("wrote %d files while off", len(entries))
	}
}

func TestPrunesOldLogs(t *testing.T) {
	dir := setupLog(t, "info")
	for i := 0; i < 12; i++ {
		name := filepath.Join(dir, "updater-20250101-0000"+string(rune('0'+i%10))+"-"+string(rune('a'+i))+".log")
		if err := os.WriteFile(name, []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(name, when, when); err != nil {
			t.Fatal(err)
		}
	}
	Log("test.prune", nil, Info)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	logs := 0
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".log") {
			logs++
		}
	}
	if logs != keepFiles {
		t.Fatalf("expected %d log files, got %d", keepFiles, logs)
	}
}

func TestSetFileSkipsPrune(t *testing.T) {
	dir := setupLog(t, "info")
	for i := 0; i < 12; i++ {
		name := filepath.Join(dir, "updater-old-"+string(rune('a'+i))+".log")
		if err := os.WriteFile(name, []byte("old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	custom := filepath.Join(dir, "custom.log")
	SetFile(custom)
	Log("test.custom", nil, Info)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 13 {
		t.Fatalf("SetFile should not prune: got %d files", len(entries))
	}
}

func TestProcLogEvents(t *testing.T) {
	setupLog(t, "info")
	t.Setenv("UPDATER_LOG_HEARTBEAT_MS", "30")
	t.Setenv("UPDATER_LOG_STALL_MS", "90")
	proc := BeginProcLog([]string{"tool", "arg"}, StyleCapture, ProcLogOptions{Cwd: `C:\work`, Src: "npm", Item: "npm:foo"})
	if proc == nil {
		t.Fatal("expected a proc log")
	}
	proc.Spawned(4242)
	proc.Push("out", []byte("hello world\n"))
	time.Sleep(160 * time.Millisecond)
	proc.Exited(1, "", "", "boom\n")
	time.Sleep(20 * time.Millisecond)

	entries := entriesOf(t, Path())
	seen := map[string]int{}
	for _, entry := range entries {
		event := entry["event"].(string)
		seen[event]++
		if event == "proc.spawn" {
			if entry["childPid"].(float64) != 4242 || entry["src"] != "npm" || entry["item"] != "npm:foo" {
				t.Fatalf("bad spawn fields: %v", entry)
			}
			if entry["cwd"] != `C:\work` || entry["style"] != "capture" {
				t.Fatalf("bad spawn options: %v", entry)
			}
		}
		if event == "proc.exit" {
			if entry["code"].(float64) != 1 || entry["level"] != "warn" {
				t.Fatalf("bad exit: %v", entry)
			}
		}
		if event == "proc.tail" {
			if !strings.Contains(entry["stderrTail"].(string), "boom") {
				t.Fatalf("bad stderr tail: %v", entry)
			}
			if entry["stdoutChars"].(float64) != 0 {
				t.Fatalf("expected stdoutChars 0 with explicit stderr: %v", entry)
			}
		}
	}
	if seen["proc.spawn"] != 1 || seen["proc.exit"] != 1 || seen["proc.tail"] != 1 {
		t.Fatalf("missing lifecycle events: %v", seen)
	}
	if seen["proc.heartbeat"] == 0 {
		t.Fatalf("expected heartbeats: %v", seen)
	}
	if seen["proc.stall"] == 0 {
		t.Fatalf("expected stall warning: %v", seen)
	}
	count := len(entries)
	time.Sleep(120 * time.Millisecond)
	if len(entriesOf(t, Path())) != count {
		t.Fatal("timers kept firing after exit")
	}
}

func TestNestedArraysStayReadable(t *testing.T) {
	setupLog(t, "info")
	Log("config.load", Fields{
		"scripts": []any{
			map[string]any{
				"name":        "a",
				"path":        "a.ps1",
				"interpreter": nil,
				"args":        []string{"--flag", "value"},
			},
		},
		"ids": []string{"1", "2"},
	}, Info)

	entries := entriesOf(t, Path())
	scripts, ok := entries[0]["scripts"].([]any)
	if !ok || len(scripts) != 1 {
		t.Fatalf("scripts not readable: %v", entries[0]["scripts"])
	}
	first, ok := scripts[0].(map[string]any)
	if !ok {
		t.Fatalf("script entry not readable: %v", scripts[0])
	}
	args, ok := first["args"].([]any)
	if !ok || len(args) != 2 || args[0] != "--flag" || args[1] != "value" {
		t.Fatalf("args not readable: %v", first["args"])
	}
	ids, ok := entries[0]["ids"].([]any)
	if !ok || len(ids) != 2 || ids[0] != "1" || ids[1] != "2" {
		t.Fatalf("ids not readable: %v", entries[0]["ids"])
	}
}

func TestSessionEndRecordsExitCodeAndLevel(t *testing.T) {
	setupLog(t, "info")
	Start(Fields{"version": "1.2.3"})
	End(1, Fields{"interactive": false})

	entries := entriesOf(t, Path())
	last := entries[len(entries)-1]
	if last["event"] != "session.end" {
		t.Fatalf("event = %v", last["event"])
	}
	if last["exitCode"] != float64(1) {
		t.Fatalf("exitCode = %v", last["exitCode"])
	}
	if last["level"] != "warn" {
		t.Fatalf("level = %v", last["level"])
	}
	if last["interactive"] != false {
		t.Fatalf("interactive = %v", last["interactive"])
	}
}

func TestSetFileCreatesDirectoryAndWins(t *testing.T) {
	dir := setupLog(t, "info")
	custom := filepath.Join(dir, "nested", "deep", "custom.log")
	SetFile(custom)
	Log("test.custom", Fields{"x": 1}, Info)

	if Path() != custom {
		t.Fatalf("path = %q, want %q", Path(), custom)
	}
	entries := entriesOf(t, custom)
	if len(entries) != 1 || entries[0]["event"] != "test.custom" {
		t.Fatalf("entries = %v", entries)
	}
	files, err := os.ReadDir(filepath.Dir(custom))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name() != "custom.log" {
		t.Fatalf("unexpected files next to custom log: %v", files)
	}
}
