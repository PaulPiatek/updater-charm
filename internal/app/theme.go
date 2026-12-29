package app

import (
	"image/color"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type palette struct {
	dark bool

	accent  color.Color
	accent2 color.Color
	accent3 color.Color
	ok      color.Color
	warn    color.Color
	fail    color.Color

	text  color.Color
	muted color.Color
	dim   color.Color

	cursorBg   color.Color
	cursorText color.Color
	surface    color.Color
	chipBg     color.Color
	chipText   color.Color
	keyBg      color.Color
	keyText    color.Color
}

func newPalette(dark bool) palette {
	ld := lipgloss.LightDark(dark)
	return palette{
		dark:    dark,
		accent:  ld(lipgloss.Color("#007C8A"), lipgloss.Color("#00F5FF")),
		accent2: ld(lipgloss.Color("#C0186F"), lipgloss.Color("#FF2A9D")),
		accent3: ld(lipgloss.Color("#7A6B00"), lipgloss.Color("#FCEE0A")),
		ok:      ld(lipgloss.Color("#0A7F5B"), lipgloss.Color("#53FFC0")),
		warn:    ld(lipgloss.Color("#7A6B00"), lipgloss.Color("#FCEE0A")),
		fail:    ld(lipgloss.Color("#C42646"), lipgloss.Color("#FF4F6D")),

		text:  ld(lipgloss.Color("#101827"), lipgloss.Color("#E8F7FF")),
		muted: ld(lipgloss.Color("#4E6478"), lipgloss.Color("#9BB8CC")),
		dim:   ld(lipgloss.Color("#8C9DAC"), lipgloss.Color("#66849A")),

		cursorBg:   ld(lipgloss.Color("#D8F3FA"), lipgloss.Color("#35305C")),
		cursorText: ld(lipgloss.Color("#061018"), lipgloss.Color("#E8F7FF")),
		surface:    ld(lipgloss.Color("#EAF4F9"), lipgloss.Color("#111225")),
		chipBg:     ld(lipgloss.Color("#E0F1F8"), lipgloss.Color("#211C3D")),
		chipText:   ld(lipgloss.Color("#14384A"), lipgloss.Color("#E8F7FF")),
		keyBg:      ld(lipgloss.Color("#D6E8F2"), lipgloss.Color("#3A2D66")),
		keyText:    ld(lipgloss.Color("#0E2A3A"), lipgloss.Color("#E8F7FF")),
	}
}

func (p palette) stops() []color.Color {
	return []color.Color{p.accent, p.accent2, p.accent3}
}

func (p palette) sourceColor(id string) color.Color {
	switch id {
	case "npm":
		return p.accent2
	case "winget":
		return p.accent3
	case "store":
		return p.accent
	case "windows-update":
		return p.warn
	case "custom":
		return p.ok
	default:
		return p.accent
	}
}

func (p palette) lift(c color.Color, amount float64) color.Color {
	if amount < 0 {
		amount = 0
	}
	if amount > 1 {
		amount = 1
	}
	if p.dark {
		return lipgloss.Lighten(c, amount)
	}
	return lipgloss.Darken(c, amount)
}

func (p palette) gradient(text string, phase float64) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return ""
	}
	cols := lipgloss.Blend1D(len(runes), p.stops()...)
	var b strings.Builder
	for i, r := range runes {
		t := 0.0
		if len(runes) > 1 {
			t = float64(i) / float64(len(runes)-1)
		}
		wave := 0.5 + 0.5*math.Sin(2*math.Pi*(t*1.4-phase))
		c := p.lift(cols[i], wave*0.4)
		b.WriteString(lipgloss.NewStyle().Foreground(c).Bold(true).Render(string(r)))
	}
	return b.String()
}

func (p palette) rule(width int, phase float64) string {
	if width <= 0 {
		return ""
	}
	cols := lipgloss.Blend1D(width, p.stops()...)
	var b strings.Builder
	for i := 0; i < width; i++ {
		t := float64(i) / float64(max(1, width-1))
		wave := 0.5 + 0.5*math.Sin(2*math.Pi*(t*1.6-phase))
		c := p.lift(cols[i], wave*0.45)
		b.WriteString(lipgloss.NewStyle().Foreground(c).Render("─"))
	}
	return b.String()
}

func pill(text string, fg, bg color.Color) string {
	return lipgloss.NewStyle().Foreground(fg).Background(bg).Bold(true).Padding(0, 1).Render(text)
}

func clipWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= width {
		return s
	}
	return ansi.Truncate(s, width, "…")
}

func padRight(s string, width int) string {
	s = clipWidth(s, width)
	if pad := width - ansi.StringWidth(s); pad > 0 {
		s += strings.Repeat(" ", pad)
	}
	return s
}

func padLeft(s string, width int) string {
	s = clipWidth(s, width)
	if pad := width - ansi.StringWidth(s); pad > 0 {
		s = strings.Repeat(" ", pad) + s
	}
	return s
}

type seg struct {
	text  string
	style lipgloss.Style
}

func renderSegs(base lipgloss.Style, segs []seg, width int) string {
	if width <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	for _, s := range segs {
		if used >= width {
			break
		}
		text := s.text
		if tw := ansi.StringWidth(text); tw > width-used {
			text = ansi.Truncate(text, width-used, "…")
		}
		if text == "" {
			continue
		}
		st := s.style.Inherit(base)
		b.WriteString(st.Render(text))
		used += ansi.StringWidth(text)
	}
	if used < width {
		b.WriteString(base.Render(strings.Repeat(" ", width-used)))
	}
	return b.String()
}

func renderSplit(left, right []seg, width int, base lipgloss.Style, gap int) string {
	if width <= 0 {
		return ""
	}
	rightWidth := 0
	for _, s := range right {
		rightWidth += ansi.StringWidth(s.text)
	}
	if rightWidth > 0 && rightWidth > width-gap-1 {
		rightWidth = max(0, width-gap-1)
	}
	leftWidth := width - rightWidth
	if rightWidth > 0 {
		leftWidth -= gap
	}
	if leftWidth < 0 {
		leftWidth = 0
	}
	var b strings.Builder
	b.WriteString(renderSegs(base, left, leftWidth))
	if rightWidth <= 0 {
		if leftWidth < width {
			b.WriteString(base.Render(strings.Repeat(" ", width-leftWidth)))
		}
		return b.String()
	}
	if gapW := width - leftWidth - rightWidth; gapW > 0 {
		b.WriteString(base.Render(strings.Repeat(" ", gapW)))
	}
	b.WriteString(renderSegs(base, right, rightWidth))
	out := b.String()
	if w := ansi.StringWidth(out); w < width {
		out += base.Render(strings.Repeat(" ", width-w))
	}
	return out
}
