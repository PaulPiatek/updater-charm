package app

import (
	"fmt"
	"image/color"
	"math"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"updater-charm/internal/log"
	"updater-charm/internal/state"
	"updater-charm/internal/types"
)

var plainStyle = lipgloss.NewStyle()

func single(text string) []seg {
	return []seg{{text: text, style: plainStyle}}
}

func fitLines(lines []string, width, height int) []string {
	out := make([]string, 0, height)
	for i := 0; i < height; i++ {
		if i < len(lines) {
			out = append(out, padRight(lines[i], width))
		} else {
			out = append(out, strings.Repeat(" ", width))
		}
	}
	return out
}

func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

const (
	minWidth  = 40
	minHeight = 18
)

func (m *Model) View() tea.View {
	p := newPalette(m.dark)
	if m.width < minWidth || m.height < minHeight {
		msg := lipgloss.NewStyle().Foreground(p.accent).Bold(true).Render("◆ updater") + "\n\n" +
			lipgloss.NewStyle().Foreground(p.muted).Render(fmt.Sprintf("pane is %d×%d — resize to at least %d×%d", m.width, m.height, minWidth, minHeight))
		content := lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, msg)
		v := tea.NewView(content)
		v.AltScreen = true
		v.WindowTitle = "updater"
		return v
	}

	base := lipgloss.JoinVertical(lipgloss.Left,
		m.headerView(p),
		m.cardView(p),
		m.footerView(p),
	)
	content := base
	if m.form != nil {
		content = m.overlay(base, p, m.form.View())
	} else if m.showHelp {
		content = m.overlay(base, p, m.helpBody)
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "updater — flight deck"
	return v
}

func (m *Model) headerView(p palette) string {
	phase := m.animPhase()
	logo := p.gradient("◆ updater", phase)
	verText := m.opts.Version
	if verText == "" {
		verText = "dev"
	}
	ver := lipgloss.NewStyle().Foreground(p.dim).Render("  v" + strings.TrimPrefix(verText, "v"))
	status := pill("● "+m.phaseLabel(), p.chipText, p.chipBg)
	if m.toastText != "" {
		status = pill("✓ "+m.toastText, p.ok, p.surface) + "  " + status
	}

	row1 := renderSplit(
		single(logo+ver),
		single(status),
		m.width, plainStyle, 2,
	)
	rule := p.rule(m.width, phase)
	stepper := m.stepperView(p)
	return lipgloss.JoinVertical(lipgloss.Left, row1, rule, stepper, "")
}

func (m *Model) stepperView(p palette) string {
	steps := []string{"Sources", "Packages", "Upgrade", "Summary"}
	current := m.phaseIndex()
	phase := m.animPhase()
	parts := make([]string, 0, len(steps)*2)
	for i, name := range steps {
		if i > 0 {
			parts = append(parts, lipgloss.NewStyle().Foreground(p.dim).Render(" ━━ "))
		}
		switch {
		case i < current:
			parts = append(parts, lipgloss.NewStyle().Foreground(p.ok).Bold(true).Render("✓ "+name))
		case i == current:
			parts = append(parts, p.gradient("● "+name, phase))
		default:
			parts = append(parts, lipgloss.NewStyle().Foreground(p.dim).Render("○ "+name))
		}
	}
	row := clipWidth(strings.Join(parts, ""), m.width-2)
	return lipgloss.NewStyle().PaddingLeft(1).Render(row)
}

func (m *Model) cardView(p palette) string {
	style := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForegroundBlend(p.stops()...).
		BorderForegroundBlendOffset(m.frame).
		Padding(1, 2).
		Width(m.width).
		Height(m.cardHeight())

	var lines []string
	switch m.phase {
	case phaseSources:
		lines = m.sourcesView(p)
	case phaseScanning:
		lines = m.scanView(p)
	case phasePackages:
		lines = m.packagesView(p)
	case phaseRunning:
		lines = m.runningView(p)
	case phaseDone:
		if m.doneOutput {
			lines = m.doneOutputView(p)
		} else {
			lines = m.doneView(p)
		}
	}
	body := strings.Join(fitLines(lines, m.innerWidth(), m.innerHeight()), "\n")
	return style.Render(body)
}

func (m *Model) footerView(p palette) string {
	parts := make([]string, 0, len(m.hints()))
	for _, h := range m.hints() {
		parts = append(parts, pill(h.key, p.keyText, p.keyBg)+" "+lipgloss.NewStyle().Foreground(p.muted).Render(h.desc))
	}
	left := strings.Join(parts, "   ")
	badge := "LIVE"
	badgeFg, badgeBg := p.ok, p.surface
	if m.opts.Demo {
		badge = "DEMO DATA"
		badgeFg, badgeBg = p.chipText, p.chipBg
	} else if m.opts.DryRun {
		badge = "DRY RUN"
		badgeFg, badgeBg = p.warn, p.surface
	}
	right := pill(badge, badgeFg, badgeBg)
	row := renderSplit(single(left), single(right), m.width-2, plainStyle, 2)
	return lipgloss.JoinVertical(lipgloss.Left, "", " "+row)
}

type hintItem struct {
	key  string
	desc string
}

func (m *Model) hints() []hintItem {
	if m.filtering {
		return []hintItem{{"enter", "apply filter"}, {"esc", "clear"}, {"type", "to filter"}}
	}
	if m.form != nil {
		return []hintItem{{"enter", "confirm"}, {"←/→", "toggle"}, {"esc", "cancel"}}
	}
	var hints []hintItem
	switch m.phase {
	case phaseSources:
		hints = []hintItem{{"↑↓", "move"}, {"space", "toggle"}, {"a", "all/none"}, {"enter", "scan"}, {"q", "quit"}}
	case phaseScanning:
		hints = []hintItem{{"q", "quit"}}
	case phasePackages:
		hints = []hintItem{{"↑↓", "move"}, {"space", "toggle"}, {"a", "all/none"}, {"enter", "upgrade"}, {"esc", "back"}, {"q", "quit"}}
		if m.width >= 116 {
			hints = append(hints[:len(hints)-1], append([]hintItem{{"/", "filter"}}, hints[len(hints)-1:]...)...)
		}
	case phaseRunning:
		hints = []hintItem{{"esc", "cancel"}, {"q", "quit"}}
	default:
		if m.doneOutput {
			hints = []hintItem{{"↑↓", "scroll"}, {"esc", "summary"}, {"c", "copy report"}, {"enter / q", "exit"}}
		} else {
			hints = []hintItem{{"o", "output"}, {"c", "copy report"}, {"enter / q", "exit"}}
		}
	}
	if m.width >= 100 {
		hints = append(hints[:len(hints)-1], append([]hintItem{{"?", "help"}}, hints[len(hints)-1:]...)...)
	}
	return hints
}

func (m *Model) cursorBackground(p palette) color.Color {
	if m.cursorGlow <= 0 {
		return p.cursorBg
	}
	return p.lift(p.cursorBg, min(0.45, m.cursorGlow*0.35))
}

func (m *Model) sourceByID(id string) sourceInfo {
	for _, src := range m.sources {
		if src.ID == id {
			return src
		}
	}
	return sourceInfo{ID: id, Title: id}
}

func (m *Model) sourcesView(p palette) []string {
	innerW := m.innerWidth()
	innerH := m.innerHeight()
	phase := m.animPhase()

	if !m.opts.Demo && m.engine == nil {
		lines := make([]string, 0, innerH)
		if m.fatalErr != "" {
			lines = append(lines, lipgloss.NewStyle().Foreground(p.fail).Bold(true).Render("Could not start"))
			lines = append(lines, "")
			lines = append(lines, lipgloss.NewStyle().Foreground(p.muted).Render(clipWidth(m.fatalErr, innerW)))
			lines = append(lines, "")
			lines = append(lines, lipgloss.NewStyle().Foreground(p.dim).Render("Press q to quit."))
			return lines
		}
		lines = append(lines, p.gradient("Discovering sources", phase))
		lines = append(lines, "")
		lines = append(lines, " "+m.spinner.View()+" "+lipgloss.NewStyle().Foreground(p.muted).Render("Loading config and checking available package managers…"))
		return lines
	}

	lines := make([]string, 0, innerH)
	title := p.gradient("Choose your sources", phase)
	right := pill(fmt.Sprintf("%d of %d selected", m.selectedSourceCount(), len(m.flow.Sources)), p.chipText, p.chipBg)
	lines = append(lines, renderSplit(single(title), single(right), innerW, plainStyle, 2))
	lines = append(lines, lipgloss.NewStyle().Foreground(p.muted).Render("Pick where to look for upgrades, then press enter to scan."))
	lines = append(lines, "")

	for i, src := range m.sources {
		lines = append(lines, m.sourceRow(p, src, i))
	}
	return lines
}

func (m *Model) sourceRow(p palette, src sourceInfo, index int) string {
	innerW := m.innerWidth()
	cursor := index == m.flow.SourceCursor
	selected := m.flow.SelectedSources[src.ID]

	base := lipgloss.NewStyle().Foreground(p.text)
	if cursor {
		base = base.Background(m.cursorBackground(p)).Foreground(p.cursorText)
	}

	bar := "  "
	if cursor {
		bar = "▌ "
	}
	barStyle := lipgloss.NewStyle().Foreground(p.sourceColor(src.ID)).Bold(true)

	check := "○ "
	checkStyle := lipgloss.NewStyle().Foreground(p.muted)
	if !src.Available {
		check = "⊘ "
		checkStyle = lipgloss.NewStyle().Foreground(p.dim)
	} else if selected {
		check = "✓ "
		checkStyle = lipgloss.NewStyle().Foreground(p.accent).Bold(true)
	}

	nameStyle := lipgloss.NewStyle().Foreground(p.text).Bold(true)
	if cursor {
		nameStyle = lipgloss.NewStyle().Foreground(p.cursorText).Bold(true)
	}
	if !src.Available {
		nameStyle = lipgloss.NewStyle().Foreground(p.dim)
	}

	left := []seg{
		{text: bar, style: barStyle},
		{text: check, style: checkStyle},
		{text: "● ", style: lipgloss.NewStyle().Foreground(p.sourceColor(src.ID))},
		{text: src.Title + "  ", style: nameStyle},
		{text: src.ID, style: lipgloss.NewStyle().Foreground(p.muted)},
	}

	var right []seg
	switch {
	case !src.Available:
		right = append(right, seg{text: "unavailable", style: lipgloss.NewStyle().Foreground(p.dim)})
	case m.opts.Demo:
		right = append(right, seg{text: plural(src.Count, "upgrade"), style: lipgloss.NewStyle().Foreground(p.muted)})
	default:
		right = append(right, seg{text: "ready", style: lipgloss.NewStyle().Foreground(p.muted)})
	}
	return renderSplit(left, right, innerW, base, 2)
}

func (m *Model) scanView(p palette) []string {
	innerW := m.innerWidth()
	phase := m.animPhase()

	lines := make([]string, 0, m.innerHeight())
	title := p.gradient("Scanning sources", phase)
	count := fmt.Sprintf("%d / %d", min(m.scanIndex, len(m.scanList)), len(m.scanList))
	right := pill(count, p.chipText, p.chipBg)
	lines = append(lines, renderSplit(single(title), single(right), innerW, plainStyle, 2))
	lines = append(lines, lipgloss.NewStyle().Foreground(p.muted).Render("Looking for available upgrades…"))
	lines = append(lines, "")

	for i, id := range m.scanList {
		src := m.sourceByID(id)
		failed := i < len(m.scanFailed) && m.scanFailed[i]
		var icon string
		switch {
		case m.scanDone[i] && failed:
			icon = lipgloss.NewStyle().Foreground(p.fail).Bold(true).Render("✖ ")
		case m.scanDone[i]:
			icon = lipgloss.NewStyle().Foreground(p.ok).Bold(true).Render("✔ ")
		case i == m.scanIndex:
			icon = m.spinner.View() + " "
		default:
			icon = lipgloss.NewStyle().Foreground(p.dim).Render("○ ")
		}
		dot := lipgloss.NewStyle().Foreground(p.sourceColor(id)).Render("● ")
		prefix := " " + icon + dot
		statusText := "  scanning…"
		status := lipgloss.NewStyle().Foreground(p.muted).Render(statusText)
		if m.scanDone[i] && failed {
			statusText = "  failed"
			status = lipgloss.NewStyle().Foreground(p.fail).Render(statusText)
		} else if m.scanDone[i] {
			statusText = "  " + plural(src.Count, "upgrade") + " found"
			status = lipgloss.NewStyle().Foreground(p.ok).Render(statusText)
		}
		nameWidth := innerW - ansi.StringWidth(ansi.Strip(prefix)) - ansi.StringWidth(statusText)
		name := lipgloss.NewStyle().Foreground(p.text).Bold(true).Render(clipWidth(src.Title, max(1, nameWidth)))
		lines = append(lines, prefix+name+status)
	}
	return lines
}

func (m *Model) packagesView(p palette) []string {
	innerW := m.innerWidth()
	innerH := m.innerHeight()
	phase := m.animPhase()

	selected := 0
	for _, on := range m.flow.SelectedItems {
		if on {
			selected++
		}
	}
	skipped := 0
	for _, group := range m.flow.Groups {
		for _, item := range group.Items {
			if state.IsLocked(item) {
				skipped++
			}
		}
	}

	lines := make([]string, 0, innerH)
	title := p.gradient("Choose upgrades", phase)
	right := pill(fmt.Sprintf("%d selected · %d skipped", selected, skipped), p.chipText, p.chipBg)
	lines = append(lines, renderSplit(single(title), single(right), innerW, plainStyle, 2))
	if m.filtering || m.filter != "" {
		label := lipgloss.NewStyle().Foreground(p.accent).Bold(true).Render("/ ")
		inputView := m.filterInput.View()
		hint := lipgloss.NewStyle().Foreground(p.muted).Render("  enter apply · esc clear")
		if !m.filtering {
			inputView = lipgloss.NewStyle().Foreground(p.text).Render(m.filter)
			hint = lipgloss.NewStyle().Foreground(p.muted).Render("  enter edit · esc clear")
		}
		lines = append(lines, clipWidth(label+inputView+hint, innerW))
	} else {
		lines = append(lines, lipgloss.NewStyle().Foreground(p.muted).Render("Space toggles · A selects all · / filters · Esc goes back to sources"))
	}
	if len(m.scanErrors) > 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(p.warn).Render("⚠ "+clipWidth(m.scanErrors[0], max(10, innerW-4))))
	} else {
		lines = append(lines, "")
	}

	type entry struct {
		text      string
		itemIndex int
	}
	entries := make([]entry, 0, len(m.flow.ItemOrder)+len(m.flow.Groups)*2)
	itemIndex := 0
	wroteGroup := false
	for _, group := range m.flow.Groups {
		visible := make([]types.UpgradeItem, 0, len(group.Items))
		for _, item := range group.Items {
			if m.matchesFilter(item) {
				visible = append(visible, item)
			}
		}
		if len(visible) == 0 {
			itemIndex += len(group.Items)
			continue
		}
		if wroteGroup {
			entries = append(entries, entry{text: "", itemIndex: -1})
		}
		wroteGroup = true
		visibleGroup := state.PackageGroup{SourceID: group.SourceID, SourceTitle: group.SourceTitle, Items: visible}
		entries = append(entries, entry{text: m.groupHeader(p, visibleGroup), itemIndex: -1})
		for _, item := range group.Items {
			if m.matchesFilter(item) {
				entries = append(entries, entry{text: m.packageRow(p, item, itemIndex), itemIndex: itemIndex})
			}
			itemIndex++
		}
	}

	if len(entries) == 0 {
		area := innerH - len(lines)
		top := max(0, (area-3)/2)
		for i := 0; i < top; i++ {
			lines = append(lines, "")
		}
		bigText := "✦  Everything is up to date  ✦"
		subText := "No upgrades available in the selected sources."
		if m.filter != "" {
			bigText = "No packages match"
			subText = fmt.Sprintf("Nothing matches “%s”. Press esc to clear the filter.", m.filter)
		}
		big := p.gradient(clipWidth(bigText, innerW), phase)
		sub := lipgloss.NewStyle().Foreground(p.muted).Render(clipWidth(subText, innerW))
		lines = append(lines,
			lipgloss.NewStyle().Width(innerW).AlignHorizontal(lipgloss.Center).Render(big),
			lipgloss.NewStyle().Width(innerW).AlignHorizontal(lipgloss.Center).Render(sub),
		)
		return lines
	}

	area := innerH - len(lines)
	cursorLine := 0
	for i, e := range entries {
		if e.itemIndex == m.flow.ItemCursor {
			cursorLine = i
			break
		}
	}
	start := 0
	if len(entries) > area {
		start = cursorLine - area/2
		if start < 0 {
			start = 0
		}
		if start+area > len(entries) {
			start = len(entries) - area
		}
	}
	end := min(len(entries), start+area)
	for _, e := range entries[start:end] {
		lines = append(lines, e.text)
	}
	return lines
}

func (m *Model) groupHeader(p palette, group state.PackageGroup) string {
	innerW := m.innerWidth()
	col := p.sourceColor(group.SourceID)
	label := lipgloss.NewStyle().Foreground(col).Bold(true).Render("◆ "+strings.ToUpper(group.SourceTitle)) +
		lipgloss.NewStyle().Foreground(p.muted).Render(fmt.Sprintf("  %d", len(group.Items)))
	labelW := lipgloss.Width(label)
	fill := max(2, innerW-labelW-2)
	return label + lipgloss.NewStyle().Foreground(p.dim).Render("  "+strings.Repeat("─", fill))
}

func (m *Model) packageRow(p palette, item types.UpgradeItem, index int) string {
	innerW := m.innerWidth()
	cursor := index == m.flow.ItemCursor
	selected := m.flow.SelectedItems[item.ID]
	locked := state.IsLocked(item)
	col := p.sourceColor(item.Source)

	base := lipgloss.NewStyle().Foreground(p.text)
	if cursor {
		base = base.Background(m.cursorBackground(p)).Foreground(p.cursorText)
	}

	bar := "  "
	if cursor {
		bar = "▌ "
	}
	barStyle := lipgloss.NewStyle().Foreground(col).Bold(true)

	check := "○ "
	checkStyle := lipgloss.NewStyle().Foreground(p.muted)
	switch {
	case locked:
		check = "⊘ "
		checkStyle = lipgloss.NewStyle().Foreground(p.dim)
	case selected:
		check = "✓ "
		checkStyle = lipgloss.NewStyle().Foreground(p.accent).Bold(true)
	}

	nameStyle := lipgloss.NewStyle().Foreground(p.text).Bold(true)
	if cursor {
		nameStyle = lipgloss.NewStyle().Foreground(p.cursorText).Bold(true)
	}
	if locked {
		nameStyle = lipgloss.NewStyle().Foreground(p.dim)
	}

	left := []seg{
		{text: bar, style: barStyle},
		{text: check, style: checkStyle},
		{text: item.Name, style: nameStyle},
	}

	right := make([]seg, 0, 4)
	if item.Pinned {
		right = append(right, seg{text: pill("pinned", p.warn, p.chipBg), style: plainStyle})
	}
	if item.Disabled {
		right = append(right, seg{text: pill("not found", p.dim, p.chipBg), style: plainStyle})
	}
	right = append(right, versionSegs(p, item)...)
	return renderSplit(left, right, innerW, base, 2)
}

func versionSegs(p palette, item types.UpgradeItem) []seg {
	muted := lipgloss.NewStyle().Foreground(p.muted)
	accent := lipgloss.NewStyle().Foreground(p.accent2).Bold(true)
	ok := lipgloss.NewStyle().Foreground(p.ok).Bold(true)
	if item.Hint != "" {
		return []seg{{text: item.Hint, style: muted}}
	}
	if item.Current == item.Latest {
		return []seg{{text: item.Current, style: muted}}
	}
	return []seg{
		{text: item.Current, style: muted},
		{text: " → ", style: accent},
		{text: item.Latest, style: ok},
	}
}

func (m *Model) runningView(p palette) []string {
	innerW := m.innerWidth()
	phase := m.animPhase()

	total := len(m.runRows)
	done := 0
	for _, row := range m.runRows {
		if row.status == runDone || row.status == runFailed {
			done++
		}
	}

	lines := make([]string, 0, m.innerHeight())
	heading := fmt.Sprintf("Upgrading %d package%s", total, pluralSuffix(total))
	if m.opts.DryRun {
		heading = fmt.Sprintf("Dry run: %d package%s", total, pluralSuffix(total))
	}
	title := p.gradient(heading, phase)
	right := pill(fmt.Sprintf("%d / %d · %d%%", done, total, int(math.Round(m.progressShown*100))), p.chipText, p.chipBg)
	lines = append(lines, renderSplit(single(title), single(right), innerW, plainStyle, 2))
	lines = append(lines, m.progress.ViewAs(m.progressShown))
	lines = append(lines, "")

	listW, listH, outW, outH, split := m.runningDims()
	listLines := m.runListLines(p, listW, listH)
	outLines := m.outputLines(outW, outH)

	if split {
		div := lipgloss.NewStyle().Foreground(p.dim).Render(" │ ")
		for i := 0; i < listH; i++ {
			leftLine := ""
			if i < len(listLines) {
				leftLine = listLines[i]
			}
			rightLine := ""
			if i < len(outLines) {
				rightLine = outLines[i]
			}
			lines = append(lines, padRight(leftLine, listW)+div+padRight(rightLine, outW))
		}
	} else {
		lines = append(lines, listLines...)
		lines = append(lines, lipgloss.NewStyle().Foreground(p.dim).Render(strings.Repeat("─", innerW)))
		lines = append(lines, outLines...)
	}
	return lines
}

func pluralSuffix(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (m *Model) runListLines(p palette, width, height int) []string {
	start := 0
	if len(m.runRows) > height && height > 0 {
		start = m.runIndex - height/2
		if start < 0 {
			start = 0
		}
		if start+height > len(m.runRows) {
			start = len(m.runRows) - height
		}
	}
	end := min(len(m.runRows), start+height)

	lines := make([]string, 0, height)
	for i := start; i < end; i++ {
		row := m.runRows[i]
		active := row.status == runActive
		base := lipgloss.NewStyle().Foreground(p.text)
		if active {
			base = base.Background(p.cursorBg).Foreground(p.cursorText)
		}
		var icon string
		switch row.status {
		case runActive:
			icon = m.spinner.View() + " "
		case runDone:
			icon = lipgloss.NewStyle().Foreground(p.ok).Bold(true).Render("✔ ")
		case runFailed:
			icon = lipgloss.NewStyle().Foreground(p.fail).Bold(true).Render("✖ ")
		default:
			icon = lipgloss.NewStyle().Foreground(p.dim).Render("○ ")
		}
		nameStyle := lipgloss.NewStyle().Foreground(p.text)
		if active {
			nameStyle = lipgloss.NewStyle().Foreground(p.cursorText).Bold(true)
		}
		if row.status == runPending {
			nameStyle = lipgloss.NewStyle().Foreground(p.dim)
		}
		left := []seg{
			{text: icon, style: plainStyle},
			{text: row.item.Name, style: nameStyle},
		}
		lines = append(lines, renderSplit(left, statusVersionSegs(p, row.status, row.item), width, base, 1))
	}
	for len(lines) < height {
		lines = append(lines, lipgloss.NewStyle().Foreground(p.dim).Render(strings.Repeat(" ", width)))
	}
	return lines
}

func (m *Model) outputLines(width, height int) []string {
	view := m.viewport.View()
	raw := strings.Split(view, "\n")
	return fitLines(raw, width, height)
}

func (m *Model) syncViewport() {
	p := newPalette(m.dark)
	lines := make([]string, 0, len(m.output))
	for _, line := range m.output {
		var style lipgloss.Style
		switch line.kind {
		case logCmd:
			style = lipgloss.NewStyle().Foreground(p.accent).Bold(true)
		case logOK:
			style = lipgloss.NewStyle().Foreground(p.ok)
		case logErr:
			style = lipgloss.NewStyle().Foreground(p.fail)
		default:
			style = lipgloss.NewStyle().Foreground(p.muted)
		}
		lines = append(lines, style.Render(line.text))
	}
	m.viewport.SetContent(strings.Join(lines, "\n"))
	m.viewport.GotoBottom()
}

func (m *Model) doneOutputView(p palette) []string {
	innerW := m.innerWidth()
	innerH := m.innerHeight()
	phase := m.animPhase()

	heading := "Upgrade output"
	if m.opts.DryRun {
		heading = "Dry run output"
	}
	title := p.gradient(heading, phase)
	count := pill(plural(len(m.output), "line"), p.chipText, p.chipBg)
	lines := make([]string, 0, innerH)
	lines = append(lines, renderSplit(single(title), single(count), innerW, plainStyle, 2))
	lines = append(lines, "")
	if len(m.output) == 0 {
		blank := fitLines(nil, innerW, max(1, innerH-2))
		blank[0] = lipgloss.NewStyle().Foreground(p.muted).Render("No output was captured.")
		lines = append(lines, blank...)
		return lines
	}
	lines = append(lines, m.outputLines(innerW, max(0, innerH-2))...)
	return lines
}

func (m *Model) doneView(p palette) []string {
	innerW := m.innerWidth()
	innerH := m.innerHeight()
	phase := m.animPhase()
	s := m.summary

	headline := "All set"
	subtitle := "Everything selected is up to date."
	switch {
	case s.cancelled:
		headline = "Run cancelled"
		subtitle = "Stopped before every package finished."
	case m.opts.DryRun && (s.upgraded > 0 || s.failed > 0):
		headline = "Dry run complete"
		subtitle = "No changes were made — the upgrade commands were only reported."
	case s.failed > 0:
		headline = "Finished with issues"
		subtitle = "Some packages need a second look."
	case s.upgraded == 0:
		headline = "Nothing to do"
		subtitle = "No upgrades were needed — you're already current."
	}

	lines := make([]string, 0, innerH)
	title := p.gradient(headline, phase)
	action := "upgraded"
	if m.opts.DryRun {
		action = "would upgrade"
	}
	pillText := fmt.Sprintf("%d %s · %d failed", s.upgraded, action, s.failed)
	if innerW < 56 {
		pillText = fmt.Sprintf("%d ok · %d fail", s.upgraded, s.failed)
	}
	right := pill(pillText, p.chipText, p.chipBg)
	lines = append(lines, renderSplit(single(title), single(right), innerW, plainStyle, 2))
	lines = append(lines, lipgloss.NewStyle().Foreground(p.muted).Render(subtitle))
	lines = append(lines, "")

	// Failures first so they survive clipping on short panes.
	var failed, succeeded, pending []summaryRow
	for _, row := range s.rows {
		switch row.status {
		case runFailed:
			failed = append(failed, row)
		case runDone:
			succeeded = append(succeeded, row)
		default:
			pending = append(pending, row)
		}
	}
	sections := make([]summarySection, 0, 3)
	if len(failed) > 0 {
		sections = append(sections, summarySection{title: "NEEDS ATTENTION", col: p.fail, rows: failed})
	}
	if len(succeeded) > 0 {
		label := "UPGRADED"
		if m.opts.DryRun {
			label = "WOULD UPGRADE"
		}
		sections = append(sections, summarySection{title: label, col: p.ok, rows: succeeded})
	}
	if len(pending) > 0 {
		sections = append(sections, summarySection{title: "NOT RUN", col: p.muted, rows: pending})
	}

	rebootLines := 0
	if s.reboot {
		rebootLines = 2
	}

	// Keep the KPI tiles only when enough room remains for the results list;
	// on short panes collapse them to a single strip.
	kpiLines := 5
	if len(sections) > 0 {
		if avail := innerH - len(lines) - rebootLines - kpiLines - 1; avail < 4 {
			kpiLines = 2
		}
	}
	if kpiLines == 5 {
		lines = append(lines, m.kpiTiles(p, s)...)
	} else {
		lines = append(lines, m.kpiStrip(p, s))
	}
	lines = append(lines, "")

	if s.reboot {
		warn := pill("⚠ restart required to finish", p.warn, p.surface)
		note := lipgloss.NewStyle().Foreground(p.muted).Render("  Some updates only take effect after a reboot.")
		lines = append(lines, warn+note)
		lines = append(lines, "")
	}

	if len(sections) > 0 {
		// Reserve the last line for the log path.
		if budget := innerH - len(lines) - 1; budget > 0 {
			lines = append(lines, m.summarySectionLines(p, sections, budget, innerW)...)
			if len(lines) < innerH-1 {
				lines = append(lines, "")
			}
		}
	}

	logTarget := log.Path()
	if logTarget == "" {
		logTarget = `%TEMP%\updater\updater-<timestamp>-<pid>.log`
	}
	logLine := lipgloss.NewStyle().Foreground(p.dim).Render("log  ") +
		lipgloss.NewStyle().Foreground(p.muted).Render(clipWidth(logTarget, max(10, innerW-5)))
	lines = append(lines, logLine)
	return lines
}

type summarySection struct {
	title string
	col   color.Color
	rows  []summaryRow
}

func (m *Model) summarySectionLines(p palette, sections []summarySection, budget, innerW int) []string {
	if budget <= 0 || len(sections) == 0 {
		return nil
	}
	totalRows := 0
	fixed := 0
	for i, sec := range sections {
		totalRows += len(sec.rows)
		fixed++
		if i > 0 {
			fixed++
		}
	}
	rowsBudget := budget - fixed
	hidden := 0
	if rowsBudget < totalRows {
		rowsBudget--
		if rowsBudget < 0 {
			rowsBudget = 0
		}
	}
	out := make([]string, 0, budget)
	usedRows := 0
	for i, sec := range sections {
		need := 1
		if i > 0 {
			need = 2
		}
		if len(out)+need > budget {
			hidden += len(sec.rows)
			continue
		}
		if i > 0 {
			out = append(out, "")
		}
		out = append(out, lipgloss.NewStyle().Foreground(sec.col).Bold(true).Render(sec.title))
		for _, row := range sec.rows {
			if usedRows >= rowsBudget || len(out)+1 > budget {
				hidden++
				continue
			}
			out = append(out, m.summaryRowLine(p, row, innerW))
			usedRows++
		}
	}
	if hidden > 0 && len(out) < budget {
		out = append(out, lipgloss.NewStyle().Foreground(p.muted).Render(fmt.Sprintf("  … +%d more", hidden)))
	}
	return out
}

func (m *Model) summaryRowLine(p palette, row summaryRow, width int) string {
	var icon string
	switch row.status {
	case runDone:
		icon = lipgloss.NewStyle().Foreground(p.ok).Bold(true).Render("  ✔ ")
	case runFailed:
		icon = lipgloss.NewStyle().Foreground(p.fail).Bold(true).Render("  ✖ ")
	default:
		icon = lipgloss.NewStyle().Foreground(p.dim).Render("  ○ ")
	}
	nameStyle := lipgloss.NewStyle().Foreground(p.text).Bold(true)
	if row.status == runPending {
		nameStyle = lipgloss.NewStyle().Foreground(p.muted)
	}
	left := []seg{
		{text: icon, style: plainStyle},
		{text: row.item.Name, style: nameStyle},
	}
	if row.status == runFailed && row.err != "" {
		left = append(left, seg{text: "  " + strings.Join(strings.Fields(row.err), " "), style: lipgloss.NewStyle().Foreground(p.fail)})
	}
	return renderSplit(left, statusVersionSegs(p, row.status, row.item), width, plainStyle, 2)
}

// statusVersionSegs renders `current → latest` (or the item hint) with colors
// matching the row outcome: green once upgraded, red when the upgrade failed,
// muted while still pending.
func statusVersionSegs(p palette, status runStatus, item types.UpgradeItem) []seg {
	muted := lipgloss.NewStyle().Foreground(p.muted)
	if item.Hint != "" {
		return []seg{{text: item.Hint, style: muted}}
	}
	if item.Current == "" && item.Latest == "" {
		return nil
	}
	if item.Current == item.Latest {
		return []seg{{text: item.Current, style: muted}}
	}
	arrow := lipgloss.NewStyle().Foreground(p.accent2)
	target := lipgloss.NewStyle().Foreground(p.ok).Bold(true)
	switch status {
	case runFailed:
		arrow = lipgloss.NewStyle().Foreground(p.dim)
		target = lipgloss.NewStyle().Foreground(p.fail)
	case runPending:
		arrow = lipgloss.NewStyle().Foreground(p.dim)
		target = muted
	}
	return []seg{
		{text: item.Current, style: muted},
		{text: " → ", style: arrow},
		{text: item.Latest, style: target},
	}
}

func (m *Model) kpiStrip(p palette, s summaryInfo) string {
	action := "upgraded"
	if m.opts.DryRun {
		action = "would upgrade"
	}
	okStyle := lipgloss.NewStyle().Foreground(p.ok).Bold(true)
	failStyle := lipgloss.NewStyle().Foreground(p.fail).Bold(true)
	skipStyle := lipgloss.NewStyle().Foreground(p.muted)
	if m.innerWidth() < 56 {
		return "  " + okStyle.Render(fmt.Sprintf("✔ %d", s.upgraded)) + "   " +
			failStyle.Render(fmt.Sprintf("✖ %d", s.failed)) + "   " +
			skipStyle.Render(fmt.Sprintf("⊘ %d", s.skipped))
	}
	return "  " + okStyle.Render(fmt.Sprintf("✔ %d %s", s.upgraded, action)) + "   " +
		failStyle.Render(fmt.Sprintf("✖ %d failed", s.failed)) + "   " +
		skipStyle.Render(fmt.Sprintf("⊘ %d skipped", s.skipped))
}

func (m *Model) kpiTiles(p palette, s summaryInfo) []string {
	innerW := m.innerWidth()
	gap := 2
	tileW := (innerW - gap*2) / 3
	if tileW < 10 {
		tileW = 10
	}
	upgradedLabel := "UPGRADED"
	if m.opts.DryRun {
		upgradedLabel = "WOULD UPGRADE"
		if tileW-4 < len(upgradedLabel) {
			upgradedLabel = "UPGRADE"
		}
	}
	tiles := []struct {
		label string
		value string
		col   color.Color
	}{
		{upgradedLabel, fmt.Sprintf("%d", s.upgraded), p.ok},
		{"FAILED", fmt.Sprintf("%d", s.failed), p.fail},
		{"SKIPPED", fmt.Sprintf("%d", s.skipped), p.muted},
	}

	const boxH = 4
	rows := make([]string, 0, boxH)
	rendered := make([][]string, 0, len(tiles))
	for _, t := range tiles {
		content := lipgloss.JoinVertical(lipgloss.Left,
			lipgloss.NewStyle().Foreground(p.muted).Bold(true).Render(t.label),
			lipgloss.NewStyle().Foreground(t.col).Bold(true).Render(t.value),
		)
		box := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(t.col).
			Padding(0, 1).
			Width(tileW).
			Height(boxH).
			Render(content)
		rendered = append(rendered, strings.Split(box, "\n"))
	}
	for r := 0; r < boxH; r++ {
		parts := make([]string, 0, len(rendered)*2-1)
		for i, tile := range rendered {
			if i > 0 {
				parts = append(parts, strings.Repeat(" ", gap))
			}
			line := ""
			if r < len(tile) {
				line = tile[r]
			}
			parts = append(parts, line)
		}
		rows = append(rows, padRight(strings.Join(parts, ""), innerW))
	}
	return rows
}
