package headless

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type project struct {
	cwd  string
	name string
}

func tempProject(t *testing.T, scripts ...struct{ Name, Body string }) *project {
	t.Helper()
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	cwd := t.TempDir()
	entries := make([]map[string]any, 0, len(scripts))
	for _, script := range scripts {
		path := filepath.Join(cwd, script.Name+".cmd")
		content := "@echo off\r\n" + script.Body + "\r\nexit /b 0\r\n"
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, map[string]any{"name": script.Name, "path": path})
	}
	config := map[string]any{"ignore": []string{}, "pin": []string{}, "scripts": entries}
	raw, _ := json.Marshal(config)
	if err := os.WriteFile(filepath.Join(cwd, "updater.config.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	name := ""
	if len(scripts) > 0 {
		name = scripts[0].Name
	}
	return &project{cwd: cwd, name: name}
}

type scriptSpec = struct{ Name, Body string }

func capture(t *testing.T, opts Options) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	opts.Out = &stdout
	opts.Err = &stderr
	code := Run(context.Background(), opts)
	return code, stdout.String(), stderr.String()
}

func TestJSONPrintsItemsOnly(t *testing.T) {
	p := tempProject(t, scriptSpec{Name: "fake", Body: "echo hi"})
	code, stdout, _ := capture(t, Options{Cwd: p.cwd, SourceFilter: []string{"custom"}, JSON: true})
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	var parsed []map[string]any
	if err := json.Unmarshal([]byte(stdout), &parsed); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, stdout)
	}
	found := false
	for _, item := range parsed {
		if item["id"] == "custom:fake" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing custom:fake in %v", parsed)
	}
}

func TestDryRunDescribesWithoutRunning(t *testing.T) {
	p := tempProject(t, scriptSpec{Name: "fake", Body: "echo SHOULD-NOT-RUN"})
	code, stdout, _ := capture(t, Options{Cwd: p.cwd, SourceFilter: []string{"custom"}, DryRun: true, Yes: true})
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	if !strings.Contains(stdout, "Would upgrade") {
		t.Fatalf("stdout = %q", stdout)
	}
	if strings.Contains(stdout, "SHOULD-NOT-RUN") {
		t.Fatalf("script output leaked: %q", stdout)
	}
}

func TestYesRunsScript(t *testing.T) {
	p := tempProject(t, scriptSpec{Name: "fake", Body: "echo RAN-OK"})
	code, stdout, _ := capture(t, Options{Cwd: p.cwd, SourceFilter: []string{"custom"}, Yes: true})
	if code != 0 {
		t.Fatalf("code = %d stderr=%q", code, stdout)
	}
	if !strings.Contains(stdout, "Done: 1 upgraded") {
		t.Fatalf("stdout = %q", stdout)
	}
}

func TestRefusesInteractiveWithoutTTY(t *testing.T) {
	p := tempProject(t, scriptSpec{Name: "fake", Body: "echo hi"})
	code, stdout, _ := capture(t, Options{Cwd: p.cwd, SourceFilter: []string{"custom"}})
	if code != 2 || !strings.Contains(stdout, "needs a terminal") {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
}

func TestUnknownSourceFilter(t *testing.T) {
	p := tempProject(t, scriptSpec{Name: "fake", Body: "echo hi"})
	code, _, stderr := capture(t, Options{Cwd: p.cwd, SourceFilter: []string{"no-such-source"}, Yes: true})
	if code != 1 || !strings.Contains(stderr, "Unknown source") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}
