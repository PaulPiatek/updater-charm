package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
)

func snapshotModel(width, height int) *Model {
	m := New(Options{Version: "0.4.0-dev", Demo: true})
	m.width, m.height = width, height
	m.layout()
	m.applyPalette()
	m.layout()
	m.frame = 12
	return m
}

func packagesModel(width, height int) *Model {
	m := snapshotModel(width, height)
	m.startScan()
	for m.phase == phaseScanning {
		m.advanceScan()
	}
	m.flow.ItemCursor = 2
	return m
}

func runningModel(width, height int) *Model {
	m := packagesModel(width, height)
	m.startRun()
	for i := 0; i < 4; i++ {
		m.frame++
		m.advanceRun()
		m.animate()
	}
	m.progressShown = m.progressTarget
	return m
}

func summaryModel(width, height int) *Model {
	m := packagesModel(width, height)
	m.startRun()
	for i := 0; i < 200 && m.phase == phaseRunning; i++ {
		m.frame++
		m.advanceRun()
		m.animate()
	}
	m.progressShown = m.progressTarget
	return m
}

func scanModel(width, height int) *Model {
	m := snapshotModel(width, height)
	m.startScan()
	m.scanDone[0] = true
	m.scanIndex = 1
	m.scanDone[1] = true
	m.scanFailed[1] = true
	m.scanIndex = 2
	return m
}

func TestScreensGolden(t *testing.T) {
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
	sizes := [][2]int{{80, 24}, {160, 50}}
	for _, screen := range screens {
		for _, size := range sizes {
			name := fmt.Sprintf("%s_%dx%d", screen.name, size[0], size[1])
			t.Run(name, func(t *testing.T) {
				m := screen.make(size[0], size[1])
				content := ansi.Strip(renderContent(m))
				if strings.Contains(content, "\x1b") {
					t.Fatal("escape sequences leaked into stripped snapshot")
				}
				golden.RequireEqual(t, content)
			})
		}
	}
}
