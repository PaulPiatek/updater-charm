package app

import (
	"testing"
)

func TestHarmonicaProgressSpring(t *testing.T) {
	m := snapshotModel(110, 34)
	m.progressShown = 0
	m.progressVel = 0
	m.progressTarget = 1
	m.animate()
	if m.progressShown <= 0 || m.progressShown >= 1 {
		t.Fatalf("first spring step = %v, want between 0 and 1", m.progressShown)
	}
	first := m.progressShown
	for i := 0; i < 120; i++ {
		m.animate()
	}
	if m.progressShown < first || m.progressShown != 1 || m.progressVel != 0 {
		t.Fatalf("spring did not settle: pos=%v vel=%v", m.progressShown, m.progressVel)
	}
}

func TestHarmonicaCursorGlowDecays(t *testing.T) {
	m := snapshotModel(110, 34)
	p := newPalette(true)
	rest := m.cursorBackground(p)
	m.pulseCursor()
	if m.cursorGlow != 1 {
		t.Fatalf("pulse = %v", m.cursorGlow)
	}
	if lit := m.cursorBackground(p); lit == rest {
		t.Fatal("glow should change the cursor background")
	}
	m.animate()
	if m.cursorGlow <= 0 || m.cursorGlow >= 1 {
		t.Fatalf("first glow step = %v", m.cursorGlow)
	}
	for i := 0; i < 120; i++ {
		m.animate()
	}
	if m.cursorGlow != 0 || m.cursorBackground(p) != rest {
		t.Fatalf("glow did not settle: %v", m.cursorGlow)
	}
}
