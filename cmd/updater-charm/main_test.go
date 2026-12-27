package main

import (
	"strings"
	"testing"

	"updater-charm/internal/log"
)

func TestParseCLIAllFlags(t *testing.T) {
	parsed, err := parseCLI([]string{
		"-n", "--yes", "--json",
		"--source", "npm", "--source=winget",
		"--log", `C:\temp\updater.log`,
		"--log-level", "DEBUG",
		"--demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.dryRun || !parsed.yes || !parsed.json || !parsed.demo {
		t.Fatalf("booleans = %+v", parsed)
	}
	if strings.Join(parsed.sources, ",") != "npm,winget" {
		t.Fatalf("sources = %v", parsed.sources)
	}
	if parsed.logFile != `C:\temp\updater.log` {
		t.Fatalf("logFile = %q", parsed.logFile)
	}
	if !parsed.hasLogLevel || parsed.logLevel != log.Debug {
		t.Fatalf("logLevel = %v %v", parsed.hasLogLevel, parsed.logLevel)
	}
}

func TestParseCLIShortAndInlineForms(t *testing.T) {
	parsed, err := parseCLI([]string{"-y", "-h", "-v", "--log-level=warn", "--log=inline.log", "--no-log", "--source=store"})
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.yes || !parsed.help || !parsed.version || !parsed.noLog {
		t.Fatalf("booleans = %+v", parsed)
	}
	if parsed.logLevel != log.Warn || parsed.logFile != "inline.log" {
		t.Fatalf("log fields = %+v", parsed)
	}
	if len(parsed.sources) != 1 || parsed.sources[0] != "store" {
		t.Fatalf("sources = %v", parsed.sources)
	}
}

func TestParseCLIErrors(t *testing.T) {
	cases := [][]string{
		{"--nope"},
		{"--source"},
		{"--log"},
		{"--log-level", "loud"},
		{"positional"},
	}
	for _, args := range cases {
		if _, err := parseCLI(args); err == nil {
			t.Errorf("expected an error for %v", args)
		}
	}
}

func TestParseLevel(t *testing.T) {
	for input, want := range map[string]log.Level{
		"off":     log.Off,
		"debug":   log.Debug,
		"info":    log.Info,
		"WARN":    log.Warn,
		" error ": log.Error,
	} {
		got, err := parseLevel(input)
		if err != nil || got != want {
			t.Errorf("parseLevel(%q) = %v, %v", input, got, err)
		}
	}
	if _, err := parseLevel("trace"); err == nil {
		t.Error("expected invalid level error")
	}
}

func TestHelpTextMentionsContractFlags(t *testing.T) {
	for _, needle := range []string{"updater-charm", "--dry-run", "--yes", "--json", "--source", "--log", "--log-level", "--no-log", "--help", "--version", "/ filter packages", "c copies the report"} {
		if !strings.Contains(helpText, needle) {
			t.Errorf("help text missing %s", needle)
		}
	}
}

func TestUseTUIIgnoresYesWhenTTY(t *testing.T) {
	base := cli{}
	if !useTUI(true, true, base) {
		t.Fatal("TTY should use the TUI")
	}
	withYes := cli{yes: true}
	if !useTUI(true, true, withYes) {
		t.Fatal("--yes on a TTY should still use the TUI")
	}
	withJSON := cli{json: true}
	if useTUI(true, true, withJSON) {
		t.Fatal("--json must stay headless")
	}
	if useTUI(false, true, base) || useTUI(true, false, base) {
		t.Fatal("non-TTY must stay headless")
	}
}
