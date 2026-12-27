package app

import (
	"image/color"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func sameColor(a, b color.Color) bool {
	ar, ag, ab, aa := a.RGBA()
	br, bg, bb, ba := b.RGBA()
	return ar == br && ag == bg && ab == bb && aa == ba
}

func TestPaletteLightDarkValues(t *testing.T) {
	type slot struct {
		name  string
		dark  string
		light string
		get   func(p palette) color.Color
	}
	slots := []slot{
		{"accent", "#A090FF", "#5B3FE6", func(p palette) color.Color { return p.accent }},
		{"accent2", "#FF7BDD", "#C026A0", func(p palette) color.Color { return p.accent2 }},
		{"accent3", "#4FE8DE", "#0B8F8A", func(p palette) color.Color { return p.accent3 }},
		{"ok", "#5FE391", "#188A4A", func(p palette) color.Color { return p.ok }},
		{"warn", "#FFC06B", "#A86500", func(p palette) color.Color { return p.warn }},
		{"fail", "#FF7A88", "#C42B3E", func(p palette) color.Color { return p.fail }},
		{"text", "#ECEEF8", "#24263A", func(p palette) color.Color { return p.text }},
		{"muted", "#9AA2BC", "#5F6478", func(p palette) color.Color { return p.muted }},
		{"dim", "#5D647C", "#9BA0B4", func(p palette) color.Color { return p.dim }},
		{"cursorBg", "#2E2758", "#E9E3FF", func(p palette) color.Color { return p.cursorBg }},
		{"cursorText", "#F5F1FF", "#1C1434", func(p palette) color.Color { return p.cursorText }},
		{"surface", "#1F1C31", "#EFEDF9", func(p palette) color.Color { return p.surface }},
		{"chipBg", "#2A2545", "#E4DFF7", func(p palette) color.Color { return p.chipBg }},
		{"chipText", "#CFC6F5", "#3F3568", func(p palette) color.Color { return p.chipText }},
		{"keyBg", "#3A3166", "#DCD5F7", func(p palette) color.Color { return p.keyBg }},
		{"keyText", "#EAE4FF", "#3C2F7A", func(p palette) color.Color { return p.keyText }},
	}
	dark := newPalette(true)
	light := newPalette(false)
	if !dark.dark || light.dark {
		t.Fatalf("palette dark flags: dark=%v light=%v", dark.dark, light.dark)
	}
	for _, s := range slots {
		if !sameColor(s.get(dark), lipgloss.Color(s.dark)) {
			t.Errorf("dark %s is not %s", s.name, s.dark)
		}
		if !sameColor(s.get(light), lipgloss.Color(s.light)) {
			t.Errorf("light %s is not %s", s.name, s.light)
		}
		if sameColor(s.get(dark), s.get(light)) {
			t.Errorf("%s is identical in dark and light palettes", s.name)
		}
	}
}

func TestPaletteSourceColors(t *testing.T) {
	p := newPalette(true)
	cases := map[string]color.Color{
		"npm":            p.accent2,
		"winget":         p.accent3,
		"store":          p.accent,
		"windows-update": p.warn,
		"custom":         p.ok,
		"unknown":        p.accent,
	}
	for id, want := range cases {
		if got := p.sourceColor(id); !sameColor(got, want) {
			t.Errorf("sourceColor(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestGradientAndRuleShimmer(t *testing.T) {
	p := newPalette(true)
	first := p.gradient("updater", 0)
	later := p.gradient("updater", 0.25)
	if ansi.Strip(first) != "updater" || ansi.Strip(later) != "updater" {
		t.Fatalf("gradient changed the text: %q / %q", ansi.Strip(first), ansi.Strip(later))
	}
	if !strings.Contains(first, "\x1b[") {
		t.Fatal("gradient did not emit ANSI colour codes")
	}
	if first == later {
		t.Fatal("gradient did not change with the animation phase")
	}

	rule := p.rule(20, 0)
	if ansi.Strip(rule) != strings.Repeat("─", 20) {
		t.Fatalf("rule text = %q", ansi.Strip(rule))
	}
	if ansi.StringWidth(rule) != 20 {
		t.Fatalf("rule width = %d, want 20", ansi.StringWidth(rule))
	}
	if p.rule(20, 0) == p.rule(20, 0.25) {
		t.Fatal("rule did not change with the animation phase")
	}
}

func TestBackgroundColorSwitchesPalette(t *testing.T) {
	m := newSized(t, 110, 34)
	m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#000000")})
	if !m.dark {
		t.Fatal("black background should select the dark palette")
	}
	darkScreen := renderContent(m)
	if !strings.Contains(darkScreen, "\x1b[") {
		t.Fatal("dark palette did not paint ANSI colours")
	}

	m.Update(tea.BackgroundColorMsg{Color: lipgloss.Color("#ffffff")})
	if m.dark {
		t.Fatal("white background should select the light palette")
	}
	lightScreen := renderContent(m)
	if darkScreen == lightScreen {
		t.Fatal("switching the terminal background did not change the rendered colours")
	}
	checkFits(t, lightScreen, 110, 34)
}
