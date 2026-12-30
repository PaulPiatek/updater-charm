package app

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func newSized(t *testing.T, width, height int) *Model {
	t.Helper()
	m := New(Options{Version: "0.1.0-dev", Demo: true})
	m.width, m.height = width, height
	m.layout()
	m.applyPalette()
	m.layout()
	return m
}

func renderContent(m *Model) string {
	v := m.View()
	return v.Content
}

func checkFits(t *testing.T, content string, width, height int) {
	t.Helper()
	lines := strings.Split(ansi.Strip(content), "\n")
	if len(lines) != height {
		t.Fatalf("%dx%d: got %d lines, want %d", width, height, len(lines), height)
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w != width {
			t.Fatalf("%dx%d: line %d width %d, want %d (%q)", width, height, i, w, width, line)
		}
	}
}

func TestViewFitsTerminal(t *testing.T) {
	sizes := [][2]int{{40, 18}, {48, 22}, {80, 24}, {110, 34}, {160, 50}}
	for _, size := range sizes {
		m := newSized(t, size[0], size[1])
		checkFits(t, renderContent(m), size[0], size[1])
	}
}

func TestScreensFitNarrowPane(t *testing.T) {
	screens := []struct {
		name string
		make func(width, height int) *Model
	}{
		{"sources", func(w, h int) *Model { return snapshotModel(w, h) }},
		{"scanning", scanModel},
		{"packages", packagesModel},
		{"running", runningModel},
		{"summary", summaryModel},
		{"help", func(w, h int) *Model {
			m := snapshotModel(w, h)
			m.openHelp()
			return m
		}},
		{"confirm", func(w, h int) *Model {
			m := packagesModel(w, h)
			_ = m.openConfirm()
			return m
		}},
	}
	sizes := [][2]int{{40, 18}, {48, 22}}
	for _, size := range sizes {
		for _, screen := range screens {
			t.Run(fmt.Sprintf("%s_%dx%d", screen.name, size[0], size[1]), func(t *testing.T) {
				m := screen.make(size[0], size[1])
				content := renderContent(m)
				checkFits(t, content, size[0], size[1])
				if strings.Contains(ansi.Strip(content), "resize to at least") {
					t.Fatalf("%dx%d: rendered the too-small notice", size[0], size[1])
				}
			})
		}
	}
}

func TestNarrowEmptyState(t *testing.T) {
	for _, width := range []int{40, 48} {
		m := snapshotModel(width, 22)
		m.items = nil
		m.startScan()
		for m.phase == phaseScanning {
			m.advanceScan()
		}
		content := renderContent(m)
		checkFits(t, content, width, 22)
		screen := ansi.Strip(content)
		if !strings.Contains(screen, "Everything is up to date") {
			t.Fatalf("%d: empty state missing headline:\n%s", width, screen)
		}
	}
}

func TestDryRunKpiLabelsFitNarrowPane(t *testing.T) {
	m := summaryModel(48, 22)
	m.opts.DryRun = true
	content := renderContent(m)
	checkFits(t, content, 48, 22)
}

func TestOverlaysFit(t *testing.T) {
	m := newSized(t, 110, 34)

	m.openHelp()
	help := renderContent(m)
	checkFits(t, help, 110, 34)
	if !strings.Contains(ansi.Strip(help), "Keys & flow") {
		t.Fatal("help markdown was not rendered")
	}

	m.showHelp = false
	cmd := m.openConfirm()
	if cmd == nil {
		t.Fatal("expected confirm init cmd")
	}
	confirm := renderContent(m)
	checkFits(t, confirm, 110, 34)
	if !strings.Contains(ansi.Strip(confirm), "Start the upgrade?") {
		t.Fatal("confirm dialog was not rendered")
	}
}

func TestDumpPreview(t *testing.T) {
	if os.Getenv("PREVIEW") == "" {
		t.Skip("set PREVIEW=1 to dump stripped views")
	}
	m := newSized(t, 110, 34)
	fmt.Println("=== SOURCES ===")
	fmt.Println(ansi.Strip(renderContent(m)))

	m.openHelp()
	fmt.Println("=== HELP ===")
	fmt.Println(ansi.Strip(renderContent(m)))
	m.showHelp = false

	m.openConfirm()
	fmt.Println("=== CONFIRM ===")
	fmt.Println(ansi.Strip(renderContent(m)))
	m.form = nil

	m.flow.SourceCursor = 1
	m.startScan()
	for i := 0; i < 100 && m.phase == phaseScanning; i++ {
		m.frame++
		m.advanceScan()
	}
	fmt.Println("=== PACKAGES ===")
	fmt.Println(ansi.Strip(renderContent(m)))

	m.flow.ItemCursor = 0
	m.startRun()
	for i := 0; i < 9; i++ {
		m.frame++
		m.advanceRun()
		m.animate()
	}
	fmt.Println("=== RUNNING ===")
	fmt.Println(ansi.Strip(renderContent(m)))

	for i := 0; i < 100 && m.phase == phaseRunning; i++ {
		m.frame++
		m.advanceRun()
		m.animate()
	}
	fmt.Println("=== SUMMARY ===")
	fmt.Println(ansi.Strip(renderContent(m)))
}
