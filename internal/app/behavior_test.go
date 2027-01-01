package app

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"updater-charm/internal/engine"
	"updater-charm/internal/log"
	"updater-charm/internal/state"
	"updater-charm/internal/types"
)

func pressKey(t *testing.T, m *Model, key string) tea.Cmd {
	t.Helper()
	var msg tea.KeyPressMsg
	switch key {
	case "enter":
		msg = tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	case "space":
		msg = tea.KeyPressMsg{Code: tea.KeySpace}
	case "up":
		msg = tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		msg = tea.KeyPressMsg{Code: tea.KeyDown}
	case "tab":
		msg = tea.KeyPressMsg{Code: tea.KeyTab}
	case "ctrl+c":
		msg = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	default:
		runes := []rune(key)
		if len(runes) != 1 {
			t.Fatalf("unsupported test key %q", key)
		}
		msg = tea.KeyPressMsg{Code: runes[0], Text: key}
	}
	_, cmd := m.Update(msg)
	return cmd
}

func lineContaining(screen, needle string) string {
	for _, line := range strings.Split(screen, "\n") {
		if strings.Contains(line, needle) {
			return line
		}
	}
	return ""
}

func TestExitCodeMatrix(t *testing.T) {
	cases := []struct {
		name  string
		setup func(m *Model)
		want  int
	}{
		{
			name: "clean success",
			setup: func(m *Model) {
				m.phase = phaseDone
				m.summary = summaryInfo{upgraded: 3}
			},
			want: 0,
		},
		{
			name: "failed upgrade",
			setup: func(m *Model) {
				m.phase = phaseDone
				m.summary = summaryInfo{upgraded: 2, failed: 1}
			},
			want: 1,
		},
		{
			name: "successful dry run",
			setup: func(m *Model) {
				m.opts.DryRun = true
				m.phase = phaseDone
				m.summary = summaryInfo{upgraded: 3}
			},
			want: 0,
		},
		{
			name: "failed dry run",
			setup: func(m *Model) {
				m.opts.DryRun = true
				m.phase = phaseDone
				m.summary = summaryInfo{upgraded: 2, failed: 1}
			},
			want: 1,
		},
		{
			name: "nothing to do",
			setup: func(m *Model) {
				m.phase = phaseDone
				m.summary = summaryInfo{}
			},
			want: 0,
		},
		{
			name: "cancelled",
			setup: func(m *Model) {
				m.phase = phaseDone
				m.summary = summaryInfo{cancelled: true}
			},
			want: 130,
		},
		{
			name: "failed start",
			setup: func(m *Model) {
				m.fatalErr = "discovery failed"
			},
			want: 1,
		},
		{
			name: "failed scan after a clean upgrade",
			setup: func(m *Model) {
				m.phase = phaseDone
				m.summary = summaryInfo{upgraded: 2}
				m.scanErrors = []string{"npm: boom"}
			},
			want: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := newSized(t, 110, 34)
			tc.setup(m)
			if got := m.ExitCode(); got != tc.want {
				t.Fatalf("ExitCode() = %d, want %d (summary=%+v)", got, tc.want, m.summary)
			}
		})
	}
}

func TestSourceKeybindings(t *testing.T) {
	m := newSized(t, 110, 34)
	if m.flow.Stage != state.StageSources {
		t.Fatalf("stage = %v", m.flow.Stage)
	}
	all := len(m.flow.Sources)
	if got := m.selectedSourceCount(); got != all {
		t.Fatalf("initial selected = %d, want %d", got, all)
	}

	// space toggles the current source.
	pressKey(t, m, "space")
	if m.flow.SelectedSources["npm"] {
		t.Fatal("space should deselect the first source")
	}
	// j/down moves the cursor, space toggles the next source.
	pressKey(t, m, "j")
	if m.flow.SourceCursor != 1 {
		t.Fatalf("cursor = %d", m.flow.SourceCursor)
	}
	pressKey(t, m, "space")
	if m.flow.SelectedSources["winget"] {
		t.Fatal("space should deselect the second source")
	}

	// a selects all available, then clears all.
	pressKey(t, m, "a")
	if got := m.selectedSourceCount(); got != all {
		t.Fatalf("after first a selected = %d, want %d", got, all)
	}
	pressKey(t, m, "a")
	if got := m.selectedSourceCount(); got != 0 {
		t.Fatalf("after second a selected = %d, want 0", got)
	}
}

func TestPackageKeybindingsAndBack(t *testing.T) {
	m := packagesModel(110, 34)
	current := m.flow.ItemOrder[m.flow.ItemCursor]
	if !m.flow.SelectedItems[current] {
		t.Fatalf("expected %s selected by default", current)
	}
	pressKey(t, m, "space")
	if m.flow.SelectedItems[current] {
		t.Fatalf("space should deselect %s", current)
	}

	// Pinned items are locked and cannot be toggled.
	pinnedIndex := -1
	for i, id := range m.flow.ItemOrder {
		if id == "npm:typescript" {
			pinnedIndex = i
			break
		}
	}
	if pinnedIndex < 0 {
		t.Fatal("demo dataset is missing npm:typescript")
	}
	m.flow.ItemCursor = pinnedIndex
	pressKey(t, m, "space")
	if m.flow.SelectedItems["npm:typescript"] {
		t.Fatal("pinned item was selected")
	}

	// a selects all unlocked items, then clears all of them.
	pressKey(t, m, "a")
	if got, want := len(m.flow.SelectedItems), len(state.DefaultSelection(m.flow.Groups)); got != want {
		t.Fatalf("a selected %d items, want %d", got, want)
	}
	pressKey(t, m, "a")
	if len(m.flow.SelectedItems) != 0 {
		t.Fatalf("a should clear all from the full selection: %v", m.flow.SelectedItems)
	}

	// esc clears a filter first, then goes back to sources.
	m.filter = "7zip"
	m.filterInput.SetValue("7zip")
	m.cursorToVisible()
	pressKey(t, m, "esc")
	if m.phase != phasePackages || m.filter != "" {
		t.Fatalf("first esc: phase=%v filter=%q", m.phase, m.filter)
	}
	pressKey(t, m, "esc")
	if m.phase != phaseSources || m.flow.Stage != state.StageSources {
		t.Fatalf("second esc: phase=%v stage=%v", m.phase, m.flow.Stage)
	}
}

func TestCopyAndExitKeysOnSummary(t *testing.T) {
	m := summaryModel(110, 34)
	cmd := pressKey(t, m, "c")
	if cmd == nil {
		t.Fatal("c should return a clipboard command")
	}
	if m.toastText != "copied" || m.toastFrames != toastFrameCount {
		t.Fatalf("toast = %q frames=%d", m.toastText, m.toastFrames)
	}

	for i := 0; i < toastFrameCount; i++ {
		m.Update(tickMsg{})
	}
	if m.toastText != "" || m.toastFrames != 0 {
		t.Fatalf("toast did not expire: %q frames=%d", m.toastText, m.toastFrames)
	}

	cmd = pressKey(t, m, "enter")
	if cmd == nil {
		t.Fatal("enter on summary should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("enter returned %T, want tea.QuitMsg", cmd())
	}
	if m.ExitCode() != 1 || m.exitCode != 1 {
		t.Fatalf("summary exit code = %d / %d", m.ExitCode(), m.exitCode)
	}

	// q in the sources stage cancels with 130.
	m2 := newSized(t, 110, 34)
	cmd = pressKey(t, m2, "q")
	if cmd == nil {
		t.Fatal("q should quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("q returned %T, want tea.QuitMsg", cmd())
	}
	if m2.ExitCode() != 130 {
		t.Fatalf("q exit code = %d", m2.ExitCode())
	}
}

func TestSummaryTogglesOutput(t *testing.T) {
	m := summaryModel(110, 34)
	if m.phase != phaseDone {
		t.Fatalf("phase = %v, want done", m.phase)
	}
	summary := ansi.Strip(renderContent(m))
	if !strings.Contains(summary, "Finished with issues") {
		t.Fatalf("summary missing headline:\n%s", summary)
	}
	if !strings.Contains(summary, "o  output") {
		t.Fatalf("summary footer missing output hint:\n%s", summary)
	}

	pressKey(t, m, "o")
	if !m.doneOutput {
		t.Fatal("o should show the output view")
	}
	output := ansi.Strip(renderContent(m))
	if !strings.Contains(output, "Upgrade output") {
		t.Fatalf("output view missing heading:\n%s", output)
	}
	if !strings.Contains(output, "$ ") || !strings.Contains(output, "successfully installed") {
		t.Fatalf("output view missing captured command:\n%s", output)
	}
	if strings.Contains(output, "Finished with issues") {
		t.Fatalf("output view still shows summary:\n%s", output)
	}

	pressKey(t, m, "tab")
	if m.doneOutput {
		t.Fatal("tab should toggle back to the summary")
	}
	if got := ansi.Strip(renderContent(m)); !strings.Contains(got, "Finished with issues") {
		t.Fatalf("summary did not return after toggle:\n%s", got)
	}

	pressKey(t, m, "tab")
	pressKey(t, m, "esc")
	if m.doneOutput || m.phase != phaseDone {
		t.Fatalf("esc should return from output to summary: output=%v phase=%v", m.doneOutput, m.phase)
	}
}

func TestSpinnerKeepsTickingWhileDialogOpen(t *testing.T) {
	m := packagesModel(110, 34)
	if cmd := m.openConfirm(); cmd == nil {
		t.Fatal("expected confirm init cmd")
	}
	if m.form == nil {
		t.Fatal("confirm dialog should be open")
	}
	before := m.spinner.View()
	_, cmd := m.Update(m.spinner.Tick())
	if m.spinner.View() == before {
		t.Fatalf("spinner did not advance while the dialog was open (%q)", before)
	}
	if cmd == nil {
		t.Fatal("spinner tick must reschedule while the dialog is open")
	}
}

func TestFinishStatesAndAnimationSmoke(t *testing.T) {
	// Failed demo run: static failure summary with exit code 1.
	failed := summaryModel(110, 34)
	screen := ansi.Strip(renderContent(failed))
	for _, want := range []string{"Finished with issues", "NEEDS ATTENTION", "10 upgraded · 1 failed", "7-Zip"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("failed summary missing %q:\n%s", want, screen)
		}
	}
	if text, code := failed.summaryText(); text != "Done: 10 upgraded, 1 failed." || code != 1 {
		t.Fatalf("summaryText = %q, %d", text, code)
	}
	if failed.ExitCode() != 1 {
		t.Fatalf("failed summary exit = %d", failed.ExitCode())
	}

	// Clean finish.
	clean := newSized(t, 110, 34)
	clean.phase = phaseDone
	clean.summary = summaryInfo{upgraded: 2}
	clean.layout()
	if screen := ansi.Strip(renderContent(clean)); !strings.Contains(screen, "All set") {
		t.Fatalf("clean summary missing headline:\n%s", screen)
	}
	if clean.ExitCode() != 0 {
		t.Fatalf("clean summary exit = %d", clean.ExitCode())
	}

	// Cancelled from the running stage (demo mode never spawns anything).
	cancelled := packagesModel(110, 34)
	cancelled.startRun()
	pressKey(t, cancelled, "esc")
	if cancelled.phase != phaseDone {
		t.Fatalf("esc did not finish the demo run: phase=%v", cancelled.phase)
	}
	if screen := ansi.Strip(renderContent(cancelled)); !strings.Contains(screen, "Run cancelled") {
		t.Fatalf("cancelled summary missing headline:\n%s", screen)
	}
	if cancelled.ExitCode() != 130 {
		t.Fatalf("cancelled exit = %d", cancelled.ExitCode())
	}

	// Nothing to do.
	noWork := newSized(t, 110, 34)
	noWork.finishWithNoWork()
	if screen := ansi.Strip(renderContent(noWork)); !strings.Contains(screen, "Nothing to do") {
		t.Fatalf("no-work summary missing headline:\n%s", screen)
	}
	if noWork.ExitCode() != 0 {
		t.Fatalf("no-work exit = %d", noWork.ExitCode())
	}

	// Progress eases toward its target, then snaps; tick advances the frame.
	anim := newSized(t, 110, 34)
	anim.progressShown = 0
	anim.progressTarget = 1
	anim.animate()
	if anim.progressShown <= 0 || anim.progressShown >= 1 {
		t.Fatalf("progress should ease, got %v", anim.progressShown)
	}
	for i := 0; i < 60; i++ {
		anim.animate()
	}
	if anim.progressShown != 1 {
		t.Fatalf("progress did not reach target: %v", anim.progressShown)
	}
	frameBefore := anim.frame
	anim.Update(tickMsg{})
	if anim.frame != frameBefore+1 {
		t.Fatalf("tick did not advance frame: %d -> %d", frameBefore, anim.frame)
	}
}

func TestSummaryShowsVersionTransitions(t *testing.T) {
	m := summaryModel(110, 34)
	screen := ansi.Strip(renderContent(m))
	for _, want := range []string{"UPGRADED", "NEEDS ATTENTION", "0.4.12 → 0.5.0", "24.08 → 24.09", "exit code 1"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("summary missing %q:\n%s", want, screen)
		}
	}

	// On a short pane the tiles collapse to a strip so versions still fit.
	narrow := ansi.Strip(renderContent(summaryModel(80, 24)))
	for _, want := range []string{"✔ 10 upgraded", "0.4.12 → 0.5.0", "NEEDS ATTENTION"} {
		if !strings.Contains(narrow, want) {
			t.Fatalf("80x24 summary missing %q:\n%s", want, narrow)
		}
	}
}

func TestRunningListShowsVersions(t *testing.T) {
	m := runningModel(110, 34)
	list := ansi.Strip(strings.Join(m.runListLines(newPalette(true), 52, 20), "\n"))
	for _, want := range []string{"0.4.12 → 0.5.0", "9.12.0 → 9.15.1"} {
		if !strings.Contains(list, want) {
			t.Fatalf("running list missing %q:\n%s", want, list)
		}
	}
}

func TestResultOutputLineIncludesVersion(t *testing.T) {
	m := packagesModel(110, 34)
	m.startRun()
	item := m.runRows[0].item
	m.handleEvent(resultMsg{result: types.UpgradeResult{Item: item, OK: true}})
	want := "✓ " + item.Name + "  0.4.12 → 0.5.0"
	for _, line := range m.output {
		if line.kind == logOK && line.text == want {
			return
		}
	}
	t.Fatalf("output missing %q: %+v", want, m.output)
}

func TestSummaryUsesRefinedResultVersion(t *testing.T) {
	m := packagesModel(110, 34)
	m.startRun()
	refined := m.runRows[0].item
	refined.Current = "1.24.11321.0"
	refined.Latest = "1.25.2733.0"
	refined.Hint = ""
	m.handleEvent(resultMsg{result: types.UpgradeResult{Item: refined, OK: true}})
	if m.runRows[0].item.Latest != "1.25.2733.0" {
		t.Fatalf("run row not refined: %+v", m.runRows[0].item)
	}
	for _, row := range m.runRows[1:] {
		m.handleEvent(resultMsg{result: types.UpgradeResult{Item: row.item, OK: true}})
	}
	m.finishRun(false)
	screen := ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "1.24.11321.0 → 1.25.2733.0") {
		t.Fatalf("summary missing refined version:\n%s", screen)
	}
}

func TestCancelledSummaryListsNotRun(t *testing.T) {
	m := packagesModel(110, 34)
	m.startRun()
	m.handleEvent(resultMsg{result: types.UpgradeResult{Item: m.runRows[0].item, OK: true}})
	m.cancelRun()
	screen := ansi.Strip(renderContent(m))
	for _, want := range []string{"Run cancelled", "NOT RUN", "9.12.0 → 9.15.1"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("cancelled summary missing %q:\n%s", want, screen)
		}
	}
}

func TestFinalResultHoldsRunningViewAtFullProgress(t *testing.T) {
	m := packagesModel(110, 34)
	m.startRun()
	for _, row := range m.runRows {
		m.handleEvent(resultMsg{result: types.UpgradeResult{Item: row.item, OK: true, Command: "cmd"}})
	}
	m.handleEvent(applyFinishedMsg{})
	if m.phase != phaseRunning || !m.finishPending || m.progressTarget != 1 {
		t.Fatalf("after applyFinished: phase=%v pending=%v target=%v", m.phase, m.finishPending, m.progressTarget)
	}
	sawFull := false
	for i := 0; i < 300 && m.phase == phaseRunning; i++ {
		m.Update(tickMsg{})
		if m.phase == phaseRunning && m.progressShown == 1 {
			screen := ansi.Strip(renderContent(m))
			if strings.Contains(screen, "100%") {
				sawFull = true
			}
		}
	}
	if !sawFull {
		t.Fatal("running view never rendered at 100%")
	}
	if m.phase != phaseDone || m.summary.upgraded != len(m.runRows) {
		t.Fatalf("phase=%v summary=%+v", m.phase, m.summary)
	}
}

func TestCancelledApplyFinishesImmediately(t *testing.T) {
	m := packagesModel(110, 34)
	m.startRun()
	m.handleEvent(resultMsg{result: types.UpgradeResult{Item: m.runRows[0].item, OK: true}})
	m.handleEvent(applyFinishedMsg{cancelled: true})
	if m.phase != phaseDone || !m.summary.cancelled {
		t.Fatalf("phase=%v summary=%+v", m.phase, m.summary)
	}
	if _, code := m.summaryText(); code != 130 {
		t.Fatalf("cancelled exit code = %d", code)
	}
}

func TestEscapeSkipsFinishHold(t *testing.T) {
	m := packagesModel(110, 34)
	m.startRun()
	m.beginFinish(false)
	pressKey(t, m, "esc")
	if m.phase != phaseDone || m.finishPending {
		t.Fatalf("esc should reveal summary immediately: phase=%v pending=%v", m.phase, m.finishPending)
	}
}

func withAppLog(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("UPDATER_LOG_DIR", dir)
	t.Setenv("UPDATER_LOG_LEVEL", "info")
	log.Reset()
	log.SetMode(log.ModeTUI)
	log.SetLevel(log.Info)
	log.Start(log.Fields{"version": "test"})
	t.Cleanup(log.Reset)
}

func readAppLog(t *testing.T) []map[string]any {
	t.Helper()
	raw, err := os.ReadFile(log.Path())
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	entries := make([]map[string]any, 0)
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line == "" {
			continue
		}
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line is not JSON: %v\n%s", err, line)
		}
		entries = append(entries, entry)
	}
	return entries
}

func findLogEntry(entries []map[string]any, event string) map[string]any {
	for _, entry := range entries {
		if entry["event"] == event {
			return entry
		}
	}
	return nil
}

func TestLogsUpgradeRunAndQuitEvents(t *testing.T) {
	withAppLog(t)
	m := summaryModel(110, 34)
	pressKey(t, m, "enter")

	entries := readAppLog(t)
	stage := findLogEntry(entries, "ui.stage")
	if stage == nil || stage["stage"] != "sources" {
		t.Fatalf("missing initial ui.stage sources entry: %v", entries)
	}

	upgrade := findLogEntry(entries, "ui.upgrade")
	if upgrade == nil {
		t.Fatal("missing ui.upgrade")
	}
	if upgrade["items"] != float64(11) || upgrade["groups"] != float64(5) || upgrade["dryRun"] != false {
		t.Fatalf("ui.upgrade = %v", upgrade)
	}

	end := findLogEntry(entries, "ui.upgrade.end")
	if end == nil {
		t.Fatal("missing ui.upgrade.end")
	}
	if end["ok"] != float64(10) || end["failed"] != float64(1) || end["skipped"] != float64(2) {
		t.Fatalf("ui.upgrade.end counts = %v", end)
	}
	if end["reboot"] != true || end["dryRun"] != false || end["cancelled"] != false || end["level"] != "warn" {
		t.Fatalf("ui.upgrade.end flags = %v", end)
	}

	quit := findLogEntry(entries, "ui.quit")
	if quit == nil || quit["code"] != float64(1) || quit["reason"] != "summary-key" {
		t.Fatalf("ui.quit = %v", quit)
	}
	if m.ExitCode() != 1 || m.QuitReason() != "summary-key" {
		t.Fatalf("model exit=%d reason=%q", m.ExitCode(), m.QuitReason())
	}
}

func TestLogsQuitReasonsForKeys(t *testing.T) {
	withAppLog(t)
	m1 := newSized(t, 110, 34)
	pressKey(t, m1, "q")
	m2 := newSized(t, 110, 34)
	pressKey(t, m2, "esc")
	m3 := newSized(t, 110, 34)
	pressKey(t, m3, "ctrl+c")

	entries := readAppLog(t)
	wanted := []string{"q", "escape", "ctrl+c"}
	got := make([]string, 0, len(wanted))
	for _, entry := range entries {
		if entry["event"] != "ui.quit" {
			continue
		}
		if entry["code"] != float64(130) {
			t.Fatalf("ui.quit code = %v", entry["code"])
		}
		got = append(got, entry["reason"].(string))
	}
	if strings.Join(got, ",") != strings.Join(wanted, ",") {
		t.Fatalf("quit reasons = %v, want %v", got, wanted)
	}
}

func TestPackageListTruncatesLongLabelsOnResize(t *testing.T) {
	longName := "VeryLong" + strings.Repeat("PackageName", 18)
	build := func(width, height int) string {
		m := snapshotModel(width, height)
		m.items[0].Name = longName
		m.startScan()
		for m.phase == phaseScanning {
			m.advanceScan()
		}
		m.flow.ItemCursor = 0
		m.layout()
		content := renderContent(m)
		checkFits(t, content, width, height)
		screen := ansi.Strip(content)
		if strings.Contains(screen, longName) {
			t.Fatalf("%dx%d: long label was not truncated:\n%s", width, height, screen)
		}
		line := lineContaining(screen, "VeryLong")
		if line == "" || !strings.Contains(line, "…") {
			t.Fatalf("%dx%d: expected an ellipsised row, got %q", width, height, line)
		}
		return line
	}

	narrow := build(90, 24)
	wide := build(160, 50)
	if !strings.Contains(narrow, longName[:30]) || strings.Contains(narrow, longName[:70]) {
		t.Fatalf("narrow row did not re-truncate: %q", narrow)
	}
	if !strings.Contains(wide, longName[:70]) || strings.Contains(wide, longName[:150]) {
		t.Fatalf("wide row did not re-truncate: %q", wide)
	}
}

func TestPackageListEmptyAndShrink(t *testing.T) {
	// Empty list shows the friendly empty state.
	empty := snapshotModel(110, 34)
	empty.items = nil
	empty.startScan()
	for empty.phase == phaseScanning {
		empty.advanceScan()
	}
	content := renderContent(empty)
	checkFits(t, content, 110, 34)
	screen := ansi.Strip(content)
	for _, want := range []string{"Everything is up to date", "No upgrades available in the selected sources."} {
		if !strings.Contains(screen, want) {
			t.Fatalf("empty state missing %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "opencode-ai") {
		t.Fatalf("empty state kept an old item:\n%s", screen)
	}

	// Shrinking the dataset removes stale rows and keeps the cursor valid.
	m := packagesModel(110, 34)
	m.items = m.items[:2]
	m.startScan()
	for m.phase == phaseScanning {
		m.advanceScan()
	}
	if len(m.flow.ItemOrder) != 2 {
		t.Fatalf("item order = %v", m.flow.ItemOrder)
	}
	if m.flow.ItemCursor < 0 || m.flow.ItemCursor >= len(m.flow.ItemOrder) {
		t.Fatalf("cursor out of range: %d of %d", m.flow.ItemCursor, len(m.flow.ItemOrder))
	}
	content = renderContent(m)
	checkFits(t, content, 110, 34)
	screen = ansi.Strip(content)
	if strings.Contains(screen, "7-Zip") {
		t.Fatalf("stale row survived the shrink:\n%s", screen)
	}
	if !strings.Contains(screen, "opencode-ai") {
		t.Fatalf("kept row missing:\n%s", screen)
	}
}

func TestScanStatusRowsUpdateInPlaceAndClear(t *testing.T) {
	m := newSized(t, 110, 34)
	if screen := ansi.Strip(renderContent(m)); strings.Contains(screen, "Scanning sources") || strings.Contains(screen, "scanning…") {
		t.Fatalf("status rows visible before the scan:\n%s", screen)
	}

	m.startScan()
	screen := ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "Scanning sources") || !strings.Contains(screen, "0 / 5") {
		t.Fatalf("scanning header missing:\n%s", screen)
	}
	if got := strings.Count(screen, "Global npm packages"); got != 1 {
		t.Fatalf("expected one npm row, got %d:\n%s", got, screen)
	}
	if !strings.Contains(screen, "scanning…") {
		t.Fatalf("scanning status missing:\n%s", screen)
	}

	indexBefore := m.scanIndex
	m.handleEvent(scanDoneMsg{sourceID: "npm", items: []types.UpgradeItem{{}, {}, {}}})
	if m.scanIndex != indexBefore+1 {
		t.Fatalf("scanIndex = %d, want %d", m.scanIndex, indexBefore+1)
	}
	screen = ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "3 upgrades found") {
		t.Fatalf("settled row did not update in place:\n%s", screen)
	}
	if got := strings.Count(screen, "Global npm packages"); got != 1 {
		t.Fatalf("settled row was appended instead of updated (count=%d):\n%s", got, screen)
	}

	indexBefore = m.scanIndex
	m.handleEvent(scanDoneMsg{sourceID: "no-such-source", items: []types.UpgradeItem{{}}})
	if m.scanIndex != indexBefore {
		t.Fatalf("unknown source changed scanIndex: %d -> %d", indexBefore, m.scanIndex)
	}
	m.handleEvent(scanErrorMsg{sourceID: "winget", message: "boom"})
	if m.scanIndex != indexBefore+1 {
		t.Fatalf("scan error did not settle its row: %d -> %d", indexBefore, m.scanIndex)
	}
	screen = ansi.Strip(renderContent(m))
	if !strings.Contains(screen, "failed") {
		t.Fatalf("error status missing:\n%s", screen)
	}
	if got := strings.Count(screen, "Windows Package Manager"); got != 1 {
		t.Fatalf("failed row duplicated (count=%d):\n%s", got, screen)
	}

	m.handleEvent(scanFinishedMsg{result: engine.ScanResult{}})
	if m.phase != phasePackages {
		t.Fatalf("phase = %v, want packages", m.phase)
	}
	screen = ansi.Strip(renderContent(m))
	for _, gone := range []string{"Scanning sources", "scanning…", "failed"} {
		if strings.Contains(screen, gone) {
			t.Fatalf("status rows were not cleared (%q present):\n%s", gone, screen)
		}
	}
}

func TestScanRowsTruncateLongTitlesKeepingStatus(t *testing.T) {
	m := snapshotModel(64, 20)
	m.sources[0].Title = "Global npm packages " + strings.Repeat("with a very long descriptive title ", 4)
	m.startScan()
	m.handleEvent(scanDoneMsg{sourceID: "npm", items: []types.UpgradeItem{{}, {}, {}}})

	content := renderContent(m)
	checkFits(t, content, 64, 20)
	screen := ansi.Strip(content)
	line := lineContaining(screen, "Global npm packages")
	if line == "" {
		t.Fatalf("source row missing:\n%s", screen)
	}
	if !strings.Contains(line, "…") {
		t.Fatalf("long title was not truncated: %q", line)
	}
	if !strings.Contains(line, "3 upgrades found") {
		t.Fatalf("status was pushed off the row: %q", line)
	}
}
