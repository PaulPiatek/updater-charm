package app

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

const helpMarkdown = "# Keys & flow\n\n" +
	"**Sources**  `↑↓` move · `space` toggle · `a` all/none · `enter` scan\n\n" +
	"**Packages**  `↑↓` move · `space` toggle · `a` all/none · `/` filter · `enter` upgrade · `esc` back\n\n" +
	"**Upgrade**  `esc` cancels the run\n\n" +
	"**Summary**  `o` toggles the upgrade output · `c` copies the report · `enter` / `q` exits\n\n" +
	"`?` closes this help · `q` quits the app\n"

func (p palette) huhTheme() huh.Theme {
	return huh.ThemeFunc(func(bool) *huh.Styles {
		styles := huh.ThemeCharm(p.dark)
		focused := lipgloss.NewStyle().
			BorderStyle(lipgloss.ThickBorder()).
			BorderLeft(true).
			BorderForeground(p.accent).
			PaddingLeft(1)
		styles.Focused.Base = focused
		styles.Focused.Title = lipgloss.NewStyle().Foreground(p.text).Bold(true)
		styles.Focused.Description = lipgloss.NewStyle().Foreground(p.muted)
		styles.Focused.FocusedButton = lipgloss.NewStyle().
			Foreground(p.keyText).
			Background(p.accent).
			Bold(true).
			Padding(0, 2).
			MarginRight(1)
		styles.Focused.BlurredButton = lipgloss.NewStyle().
			Foreground(p.muted).
			Background(p.surface).
			Padding(0, 2).
			MarginRight(1)
		styles.Blurred = styles.Focused
		styles.Form.Base = lipgloss.NewStyle()
		return styles
	})
}

func renderHelp(dark bool, width int) string {
	styleName := "dark"
	if !dark {
		styleName = "light"
	}
	renderer, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(styleName),
		glamour.WithWordWrap(max(24, width-2)),
	)
	if err != nil {
		return helpMarkdown
	}
	out, err := renderer.Render(helpMarkdown)
	if err != nil {
		return helpMarkdown
	}
	return strings.TrimRight(out, "\n")
}

func (m *Model) openHelp() {
	width := min(max(40, m.innerWidth()-10), 78)
	m.helpWidth = width
	m.helpBody = renderHelp(m.dark, width-4)
	m.showHelp = true
}

func (m *Model) openConfirm() tea.Cmd {
	count := 0
	for _, on := range m.flow.SelectedItems {
		if on {
			count++
		}
	}
	m.confirmValue = true
	title := "Start the upgrade?"
	description := fmt.Sprintf("%d package%s selected — this runs the real upgrade commands.", count, pluralSuffix(count))
	affirmative := "Upgrade"
	if m.opts.DryRun {
		title = "Preview the upgrade?"
		description = fmt.Sprintf("%d package%s selected — dry run only, nothing will be changed.", count, pluralSuffix(count))
		affirmative = "Preview"
	}
	confirm := huh.NewConfirm().
		Title(title).
		Description(description).
		Affirmative(affirmative).
		Negative("Cancel").
		Value(&m.confirmValue)

	keymap := huh.NewDefaultKeyMap()
	keymap.Quit = key.NewBinding(key.WithKeys("esc", "ctrl+c"))
	width := min(62, max(36, m.width-16))
	form := huh.NewForm(huh.NewGroup(confirm)).
		WithTheme(newPalette(m.dark).huhTheme()).
		WithKeyMap(keymap).
		WithWidth(width).
		WithShowHelp(false).
		WithShowErrors(false)
	m.form = form
	return form.Init()
}

func (m *Model) updateForm(msg tea.Msg) (tea.Cmd, bool) {
	if m.form == nil {
		return nil, false
	}
	_, cmd := m.form.Update(msg)
	switch m.form.State {
	case huh.StateCompleted:
		confirmed := m.confirmValue
		m.form = nil
		if confirmed {
			m.startRun()
		}
		return cmd, true
	case huh.StateAborted:
		m.form = nil
		return cmd, true
	}
	return cmd, true
}

func (m *Model) overlay(base string, p palette, body string) string {
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForegroundBlend(p.stops()...).
		BorderForegroundBlendOffset(m.frame).
		Padding(1, 2).
		Render(body)
	boxWidth, boxHeight := lipgloss.Size(box)
	x := max(0, (m.width-boxWidth)/2)
	y := max(0, (m.height-boxHeight)/2)
	compositor := lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(box).X(x).Y(y).Z(1),
	)
	rendered := compositor.Render()
	lines := strings.Split(rendered, "\n")
	return strings.Join(fitLines(lines, m.width, m.height), "\n")
}
