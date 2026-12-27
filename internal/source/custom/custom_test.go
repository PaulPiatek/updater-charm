package custom

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"updater-charm/internal/config"
	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

func makeScript(name, path, cwd string, args []string, interpreter string) config.ResolvedScript {
	target := path
	if interpreter != "" {
		target = interpreter
	}
	return config.ResolvedScript{Name: name, Path: path, Cwd: cwd, Args: args, Interpreter: interpreter, Target: target}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAvailableReflectsScripts(t *testing.T) {
	if ok, _ := New(nil).Available(context.Background()); ok {
		t.Fatal("expected unavailable with no scripts")
	}
	src := New([]config.ResolvedScript{makeScript("x", `C:\nope\x.exe`, `C:\nope`, nil, "")})
	if ok, _ := src.Available(context.Background()); !ok {
		t.Fatal("expected available with scripts")
	}
}

func TestListMarksMissingDisabled(t *testing.T) {
	dir := t.TempDir()
	present := filepath.Join(dir, "present.cmd")
	writeFile(t, present, "@echo off\n")
	missing := filepath.Join(dir, "missing.cmd")
	items, err := New([]config.ResolvedScript{
		makeScript("present", present, dir, nil, ""),
		makeScript("missing", missing, dir, nil, ""),
	}).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].ID != "custom:present" || items[1].ID != "custom:missing" {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Source != "custom" || items[0].Name != "present" || items[0].Current != "script" || items[0].Latest != "run" || items[0].Hint != present {
		t.Fatalf("first item = %+v", items[0])
	}
	if items[0].Disabled || !items[1].Disabled {
		t.Fatalf("disabled flags: %v %v", items[0].Disabled, items[1].Disabled)
	}
}

func TestDisambiguatesDuplicateNames(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a", "update.cmd")
	b := filepath.Join(dir, "b", "update.cmd")
	writeFile(t, a, "@echo off\n")
	writeFile(t, b, "@echo off\n")
	items, _ := New([]config.ResolvedScript{
		makeScript("update", a, dir, nil, ""),
		makeScript("update", b, dir, nil, ""),
	}).List(context.Background())
	if items[0].ID != "custom:update#1" || items[1].ID != "custom:update#2" {
		t.Fatalf("ids = %s,%s", items[0].ID, items[1].ID)
	}
}

func TestDisabledWhenInterpreterMissing(t *testing.T) {
	dir := t.TempDir()
	present := filepath.Join(dir, "present.py")
	writeFile(t, present, "print('hi')\n")
	items, _ := New([]config.ResolvedScript{
		makeScript("present", present, dir, nil, filepath.Join(dir, "no-python.exe")),
	}).List(context.Background())
	if !items[0].Disabled {
		t.Fatal("expected disabled when interpreter is missing")
	}
}

func TestDryRunShowsCommandAndCwd(t *testing.T) {
	dir := t.TempDir()
	present := filepath.Join(dir, "present.cmd")
	writeFile(t, present, "@echo off\n")
	src := New([]config.ResolvedScript{
		makeScript("present", present, dir, []string{"--check", "two words"}, ""),
	})
	items, _ := src.List(context.Background())
	result, err := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{DryRun: true})
	if err != nil || !result.OK {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	for _, want := range []string{present, "--check", "in " + dir} {
		if !strings.Contains(result.Command, want) {
			t.Fatalf("command %q missing %q", result.Command, want)
		}
	}
}

func TestDryRunShowsInterpreter(t *testing.T) {
	dir := t.TempDir()
	py := filepath.Join(dir, "script.py")
	writeFile(t, py, "print('hi')\n")
	src := New([]config.ResolvedScript{
		makeScript("py", py, dir, []string{"--fast"}, "python.exe"),
	})
	items, _ := src.List(context.Background())
	result, _ := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{DryRun: true})
	for _, want := range []string{"python.exe", py, "--fast"} {
		if !strings.Contains(result.Command, want) {
			t.Fatalf("command %q missing %q", result.Command, want)
		}
	}
}

func runner(result proc.Result) Runner {
	return func(context.Context, []string, proc.Options) (proc.Result, error) {
		return result, nil
	}
}

func alwaysExists(string) bool { return true }

func TestUpgradeCapturedMarker(t *testing.T) {
	script := makeScript("present", `C:\tools\present.cmd`, `C:\tools`, nil, "")
	src := NewWithRunner([]config.ResolvedScript{script}, runner(proc.Result{
		Code:   0,
		Stdout: "[updater] updated 1.0 -> 2.0\r\n",
	}), alwaysExists)
	items, _ := src.List(context.Background())
	result, err := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{})
	if err != nil || !result.OK {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if result.Item.Current != "1.0" || result.Item.Latest != "2.0" || result.Item.Hint != "" {
		t.Fatalf("item = %+v", result.Item)
	}
}

func TestNonZeroExitFails(t *testing.T) {
	script := makeScript("present", `C:\tools\present.cmd`, `C:\tools`, nil, "")
	src := NewWithRunner([]config.ResolvedScript{script}, runner(proc.Result{Code: 2}), alwaysExists)
	items, _ := src.List(context.Background())
	result, _ := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{})
	if result.OK || result.Error != "exit code 2" {
		t.Fatalf("result=%+v", result)
	}
}

func TestErrorMarkerFailsEvenOnZeroExit(t *testing.T) {
	script := makeScript("present", `C:\tools\present.cmd`, `C:\tools`, nil, "")
	src := NewWithRunner([]config.ResolvedScript{script}, runner(proc.Result{
		Code:   0,
		Stdout: "[updater] error download failed",
	}), alwaysExists)
	items, _ := src.List(context.Background())
	result, _ := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{})
	if result.OK || result.Error != "download failed" {
		t.Fatalf("result=%+v", result)
	}
}

func TestSuccessMarkerNeverRescuesNonZeroExit(t *testing.T) {
	script := makeScript("present", `C:\tools\present.cmd`, `C:\tools`, nil, "")
	src := NewWithRunner([]config.ResolvedScript{script}, runner(proc.Result{
		Code:   1,
		Stdout: "[updater] updated 1.0 -> 2.0",
	}), alwaysExists)
	items, _ := src.List(context.Background())
	result, _ := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{})
	if result.OK || result.Error != "exit code 1" {
		t.Fatalf("result=%+v", result)
	}
}

func TestInvalidMarkerFallsBackToExitCode(t *testing.T) {
	script := makeScript("present", `C:\tools\present.cmd`, `C:\tools`, nil, "")
	src := NewWithRunner([]config.ResolvedScript{script}, runner(proc.Result{
		Code:   0,
		Stdout: "[updater] nonsense",
	}), alwaysExists)
	items, _ := src.List(context.Background())
	result, _ := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{})
	if !result.OK {
		t.Fatalf("result=%+v", result)
	}
}

func TestVersionlessMarkers(t *testing.T) {
	script := makeScript("present", `C:\tools\present.cmd`, `C:\tools`, nil, "")
	for _, tc := range []struct {
		stdout string
		hint   string
	}{
		{"[updater] updated", "updated"},
		{"[updater] current", "up to date"},
	} {
		src := NewWithRunner([]config.ResolvedScript{script}, runner(proc.Result{Code: 0, Stdout: tc.stdout}), alwaysExists)
		items, _ := src.List(context.Background())
		result, _ := src.Upgrade(context.Background(), items[0], types.UpgradeOptions{})
		if !result.OK || result.Item.Hint != tc.hint {
			t.Fatalf("%q: result=%+v", tc.stdout, result)
		}
	}
}
