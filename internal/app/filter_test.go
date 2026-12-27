package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestPackagesFilterNarrowsAndKeepsCursorVisible(t *testing.T) {
	m := packagesModel(110, 34)
	if m.flow.ItemCursor == 0 {
		t.Fatal("expected non-zero starting cursor")
	}
	m.openFilter()
	m.filterInput.SetValue("7zip")
	m.filter = m.filterInput.Value()
	m.cursorToVisible()

	visible := m.visibleItemIndexes()
	if len(visible) != 1 {
		t.Fatalf("visible = %v", visible)
	}
	if got := m.flow.ItemOrder[m.flow.ItemCursor]; got != "winget:7zip.7zip" {
		t.Fatalf("cursor id = %q", got)
	}
	screen := ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "7-Zip") || strings.Contains(screen, "opencode-ai") {
		t.Fatalf("filtered screen wrong:\n%s", screen)
	}

	// Moving in a one-item filtered list stays put.
	m.moveItemCursor(1)
	if got := m.flow.ItemOrder[m.flow.ItemCursor]; got != "winget:7zip.7zip" {
		t.Fatalf("cursor moved to %q", got)
	}

	// A filter with no matches shows the empty state and does not panic.
	m.filter = "definitely-not-a-package"
	m.filterInput.SetValue(m.filter)
	m.cursorToVisible()
	screen = ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "No packages match") {
		t.Fatalf("missing empty state:\n%s", screen)
	}

	// Clearing restores full navigation.
	m.clearFilter()
	if len(m.visibleItemIndexes()) != len(m.flow.ItemOrder) {
		t.Fatal("clearing the filter did not restore all items")
	}
	m.moveItemCursor(1)
	if m.flow.ItemCursor == 0 {
		t.Fatal("cursor did not move after clearing the filter")
	}
}

func TestFilterMatchesNameIDAndSource(t *testing.T) {
	m := packagesModel(110, 34)
	for needle, wantID := range map[string]string{
		"opencode":       "npm:opencode-ai",
		"winget:git.git": "winget:Git.Git",
		"kb5041580":      "windows-update:KB5041580",
	} {
		m.filter = needle
		ids := m.visibleItemIndexes()
		if len(ids) == 0 {
			t.Fatalf("filter %q matched nothing", needle)
		}
		found := false
		for _, index := range ids {
			if m.flow.ItemOrder[index] == wantID {
				found = true
			}
		}
		if !found {
			t.Fatalf("filter %q did not include %s (got %d matches)", needle, wantID, len(ids))
		}
	}
}

func TestCopyReportIncludesResultsAndFailure(t *testing.T) {
	m := summaryModel(110, 34)
	report := m.copyReport()
	for _, want := range []string{"updater-charm 0.4.0-dev", "Done: 10 upgraded, 1 failed.", "✔ opencode-ai", "✖ 7-Zip: exit code 1", "restart"} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %q:\n%s", want, report)
		}
	}
	cmd := m.copyOutput()
	if cmd == nil || m.toastText != "copied" || m.toastFrames == 0 {
		t.Fatalf("copyOutput state: cmd=%v toast=%q frames=%d", cmd, m.toastText, m.toastFrames)
	}
	if screen := ansi.Strip(renderContent(m)); !strings.Contains(screen, "copied") {
		t.Fatalf("toast not rendered:\n%s", screen)
	}
}

func TestDryRunWording(t *testing.T) {
	m := summaryModel(110, 34)
	m.opts.DryRun = true
	text, code := m.summaryText()
	if text != "Done: 10 would upgrade, 1 failed." || code != 1 {
		t.Fatalf("summaryText = %q, %d", text, code)
	}
	screen := ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "Dry run complete") || !strings.Contains(screen, "WOULD UPGRADE") {
		t.Fatalf("dry-run summary missing wording:\n%s", screen)
	}
}

func TestFooterBadgeReflectsMode(t *testing.T) {
	screen := func(m *Model) string { return ansi.Strip(renderContent(m)) }
	m := packagesModel(110, 34)
	if !strings.Contains(screen(m), "DEMO DATA") {
		t.Fatal("demo mode should show DEMO DATA")
	}

	m.opts.Demo = false
	if out := screen(m); !strings.Contains(out, "LIVE") || strings.Contains(out, "DEMO DATA") {
		t.Fatalf("real mode badge wrong:\n%s", out)
	}

	m.opts.DryRun = true
	if out := screen(m); !strings.Contains(out, "DRY RUN") || strings.Contains(out, "LIVE") {
		t.Fatalf("dry-run badge wrong:\n%s", out)
	}
}

func TestAutoYesSkipsPickers(t *testing.T) {
	m := New(Options{Version: "0.4.0-dev", Demo: true, AutoYes: true})
	m.width, m.height = 110, 34
	m.layout()
	_ = m.Init()
	if m.phase != phaseScanning {
		t.Fatalf("expected auto scan, phase=%v", m.phase)
	}
	for m.phase == phaseScanning {
		m.advanceScan()
	}
	if m.phase != phaseRunning {
		t.Fatalf("expected auto apply after scan, phase=%v", m.phase)
	}
	for i := 0; i < 200 && m.phase == phaseRunning; i++ {
		m.frame++
		m.advanceRun()
		m.animate()
	}
	if m.phase != phaseDone || m.summary.upgraded == 0 {
		t.Fatalf("phase=%v summary=%+v", m.phase, m.summary)
	}
	screen := ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "SUMMARY") || !strings.Contains(screen, "UPGRADED") {
		t.Fatalf("summary screen missing:\n%s", screen)
	}
}
