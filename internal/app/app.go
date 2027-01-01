package app

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/harmonica"

	"updater-charm/internal/engine"
	"updater-charm/internal/log"
	"updater-charm/internal/state"
	"updater-charm/internal/types"
)

type Options struct {
	Version      string
	Demo         bool
	DryRun       bool
	AutoYes      bool
	SourceFilter []string
	Cwd          string
}

type phase int

const (
	phaseSources phase = iota
	phaseScanning
	phasePackages
	phaseRunning
	phaseDone
)

type sourceInfo struct {
	ID        string
	Title     string
	Desc      string
	Available bool
	Count     int
}

type runStatus int

const (
	runPending runStatus = iota
	runActive
	runDone
	runFailed
)

type runRow struct {
	item   types.UpgradeItem
	status runStatus
}

type logKind int

const (
	logOut logKind = iota
	logCmd
	logOK
	logErr
)

type logLine struct {
	kind logKind
	text string
}

type summaryRow struct {
	item   types.UpgradeItem
	status runStatus
	err    string
	reboot bool
}

type summaryInfo struct {
	upgraded  int
	failed    int
	skipped   int
	reboot    bool
	cancelled bool
	rows      []summaryRow
}

const (
	animFPS            = 60
	animPhasePerSecond = 0.5625
	animPhaseStep      = animPhasePerSecond / animFPS
	scanFrames         = animFPS / 6
	spinnerFPS         = 20
	toastFrameCount    = animFPS * 8 / 5
	finishHoldFrames   = animFPS * 3 / 10
)

type tickMsg time.Time

type discoveredMsg struct {
	eng *engine.Engine
	err error
}

type scanDoneMsg struct {
	sourceID string
	items    []types.UpgradeItem
}

type scanErrorMsg struct {
	sourceID string
	message  string
}

type scanFinishedMsg struct {
	result engine.ScanResult
}

type resultMsg struct {
	result types.UpgradeResult
}

type applyFinishedMsg struct {
	cancelled bool
}

type Model struct {
	opts Options

	width, height int
	dark          bool
	frame         int

	phase phase

	flow    state.FlowState
	sources []sourceInfo
	items   []types.UpgradeItem

	scanList   []string
	scanDone   []bool
	scanFailed []bool
	scanIndex  int
	scanTick   int
	scanErrors []string

	runRows         []runRow
	runIndex        int
	runStep         int
	progress        progress.Model
	progressShown   float64
	progressTarget  float64
	progressVel     float64
	cursorGlow      float64
	cursorVel       float64
	progressSpring  harmonica.Spring
	cursorSpring    harmonica.Spring
	finishPending   bool
	finishCancelled bool
	finishHold      int
	spinner         spinner.Model
	viewport        viewport.Model
	output          []logLine
	doneOutput      bool

	results    []types.UpgradeResult
	summary    summaryInfo
	exitCode   int
	quitReason string

	engine       *engine.Engine
	events       chan tea.Msg
	fatalErr     string
	warnings     []string
	runCancel    context.CancelFunc
	runCancelled bool

	form         *huh.Form
	confirmValue bool
	showHelp     bool
	helpBody     string
	helpWidth    int

	filtering   bool
	filter      string
	filterInput textinput.Model

	toastText   string
	toastFrames int

	keys keyMap
}

func New(opts Options) *Model {
	spin := spinner.MiniDot
	spin.FPS = time.Second / spinnerFPS
	m := &Model{
		opts:           opts,
		width:          110,
		height:         34,
		dark:           true,
		keys:           defaultKeyMap(),
		spinner:        spinner.New(spinner.WithSpinner(spin)),
		viewport:       viewport.New(viewport.WithWidth(60), viewport.WithHeight(12)),
		filterInput:    textinput.New(),
		events:         make(chan tea.Msg, 128),
		progressShown:  0,
		progressSpring: harmonica.NewSpring(harmonica.FPS(animFPS), 18.0, 1.0),
		cursorSpring:   harmonica.NewSpring(harmonica.FPS(animFPS), 14.0, 1.0),
	}
	m.viewport.FillHeight = true
	m.filterInput.Prompt = ""
	m.filterInput.Placeholder = "filter packages…"
	if opts.Demo {
		m.sources = demoSources()
		m.items = demoItems()
		counts := demoCounts(m.sources, m.items)
		for i := range m.sources {
			m.sources[i].Count = counts[m.sources[i].ID]
		}
	}
	rows := make([]state.SourceRow, 0, len(m.sources))
	for _, src := range m.sources {
		rows = append(rows, state.SourceRow{ID: src.ID, Title: src.Title, Available: src.Available})
	}
	m.flow = state.InitialFlow(rows)
	m.applyPalette()
	m.layout()
	log.Log("ui.stage", log.Fields{"stage": string(state.StageSources)}, log.Info)
	return m
}

func (m *Model) Init() tea.Cmd {
	if m.opts.Demo {
		if m.opts.AutoYes {
			m.startScan()
		}
		return tea.Batch(tick(), m.spinner.Tick, tea.RequestBackgroundColor)
	}
	return tea.Batch(tick(), m.spinner.Tick, tea.RequestBackgroundColor, waitEvent(m.events), m.discoverCmd())
}

func waitEvent(events chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		return <-events
	}
}

func (m *Model) discoverCmd() tea.Cmd {
	options := engine.DiscoverOptions{
		Cwd:          m.opts.Cwd,
		SourceFilter: append([]string(nil), m.opts.SourceFilter...),
	}
	return func() tea.Msg {
		eng, err := engine.Discover(context.Background(), options)
		return discoveredMsg{eng: eng, err: err}
	}
}

func tick() tea.Cmd {
	return tea.Tick(time.Second/animFPS, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m *Model) animPhase() float64 {
	return float64(m.frame) * animPhaseStep
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.form != nil {
		if size, ok := msg.(tea.WindowSizeMsg); ok {
			m.width, m.height = size.Width, size.Height
			m.layout()
		}
		if bg, ok := msg.(tea.BackgroundColorMsg); ok {
			m.dark = bg.IsDark()
			m.applyPalette()
			m.layout()
		}
		switch msg.(type) {
		case tickMsg, spinner.TickMsg:
		default:
			cmd, _ := m.updateForm(msg)
			return m, cmd
		}
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.layout()
		return m, nil

	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		m.applyPalette()
		m.layout()
		return m, nil

	case tickMsg:
		m.frame++
		m.animate()
		if m.toastFrames > 0 {
			m.toastFrames--
			if m.toastFrames == 0 {
				m.toastText = ""
			}
		}
		var cmd tea.Cmd
		if m.opts.Demo {
			switch m.phase {
			case phaseScanning:
				cmd = m.advanceScan()
			case phaseRunning:
				cmd = m.advanceRun()
			}
		}
		return m, tea.Batch(tick(), cmd)

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.KeyPressMsg:
		return m.handleKey(msg)

	case discoveredMsg:
		m.handleDiscovered(msg)
		return m, nil

	case scanDoneMsg, scanErrorMsg, scanFinishedMsg, resultMsg, applyFinishedMsg:
		cmd := m.handleEvent(msg)
		return m, tea.Batch(cmd, waitEvent(m.events))
	}

	if m.phase == phaseRunning || (m.phase == phaseDone && m.doneOutput) {
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *Model) applyPalette() {
	p := newPalette(m.dark)
	m.spinner.Style = lipgloss.NewStyle().Foreground(p.accent2)
	m.progress = progress.New(
		progress.WithColors(p.accent, p.accent2, p.accent3),
		progress.WithWidth(max(1, m.innerWidth())),
		progress.WithFillCharacters(progress.DefaultFullCharFullBlock, '░'),
		progress.WithoutPercentage(),
	)
	m.progress.EmptyColor = p.dim
	m.progress.PercentageStyle = lipgloss.NewStyle().Foreground(p.muted)
	styles := textinput.DefaultDarkStyles()
	styles.Focused.Text = lipgloss.NewStyle().Foreground(p.text)
	styles.Focused.Placeholder = lipgloss.NewStyle().Foreground(p.dim)
	styles.Focused.Prompt = lipgloss.NewStyle().Foreground(p.accent)
	styles.Blurred = styles.Focused
	m.filterInput.SetStyles(styles)
	m.syncViewport()
}

func (m *Model) animate() {
	pos, vel := m.progressSpring.Update(m.progressShown, m.progressVel, m.progressTarget)
	if math.Abs(pos-m.progressTarget) < 0.0005 && math.Abs(vel) < 0.0005 {
		m.progressShown = m.progressTarget
		m.progressVel = 0
	} else {
		m.progressShown = max(0, min(1, pos))
		m.progressVel = vel
	}
	glow, glowVel := m.cursorSpring.Update(m.cursorGlow, m.cursorVel, 0)
	if math.Abs(glow) < 0.002 && math.Abs(glowVel) < 0.002 {
		m.cursorGlow = 0
		m.cursorVel = 0
	} else {
		m.cursorGlow = glow
		m.cursorVel = glowVel
	}
	if m.finishPending && m.progressShown == m.progressTarget {
		if m.finishHold > 0 {
			m.finishHold--
		} else {
			m.completeFinish()
		}
	}
}

func (m *Model) pulseCursor() {
	m.cursorGlow = 1
	m.cursorVel = 0
}

func (m *Model) innerWidth() int {
	return max(1, m.width-6)
}

func (m *Model) cardHeight() int {
	return max(6, m.height-6)
}

func (m *Model) innerHeight() int {
	return max(1, m.cardHeight()-4)
}

func (m *Model) layout() {
	if m.width <= 0 {
		m.width = 110
	}
	if m.height <= 0 {
		m.height = 34
	}
	if m.phase == phaseDone {
		m.viewport.SetWidth(max(1, m.innerWidth()))
		m.viewport.SetHeight(max(1, m.innerHeight()-2))
	} else {
		_, _, outW, outH, _ := m.runningDims()
		m.viewport.SetWidth(max(1, outW))
		m.viewport.SetHeight(max(1, outH))
	}
	m.progress.SetWidth(max(1, m.innerWidth()))
	m.filterInput.SetWidth(max(12, m.innerWidth()-34))
}

func (m *Model) runningDims() (listW, listH, outW, outH int, split bool) {
	innerW := m.innerWidth()
	contentH := max(1, m.innerHeight()-3)
	if innerW >= 84 {
		leftW := innerW * 34 / 100
		if leftW < 30 {
			leftW = 30
		}
		return leftW, contentH, max(1, innerW-leftW-3), contentH, true
	}
	topH := max(2, contentH*40/100)
	if n := len(m.runRows); n > 0 && topH > n {
		topH = n
	}
	outH = contentH - topH - 1
	if outH < 1 {
		outH = 1
	}
	return innerW, topH, innerW, outH, false
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()

	if m.filtering {
		switch k {
		case "esc":
			m.stopFilter(true)
			return m, nil
		case "enter":
			m.stopFilter(false)
			return m, nil
		}
		var cmd tea.Cmd
		m.filterInput, cmd = m.filterInput.Update(msg)
		next := m.filterInput.Value()
		if next != m.filter {
			m.filter = next
			m.cursorToVisible()
		}
		return m, cmd
	}

	if m.showHelp {
		switch k {
		case "?", "esc":
			m.showHelp = false
		case "q":
			return m, m.quit(130, "q")
		}
		return m, nil
	}
	if k == "?" {
		m.openHelp()
		return m, nil
	}
	if m.phase == phaseDone {
		if m.doneOutput {
			switch k {
			case "o", "tab", "esc":
				m.doneOutput = false
				return m, nil
			case "enter", "q":
				_, code := m.summaryText()
				return m, m.quit(code, "summary-key")
			case "ctrl+c":
				_, code := m.summaryText()
				return m, m.quit(code, "ctrl+c")
			case "c":
				return m, m.copyOutput()
			default:
				var cmd tea.Cmd
				m.viewport, cmd = m.viewport.Update(msg)
				return m, cmd
			}
		}
		switch k {
		case "o", "tab":
			m.doneOutput = true
			return m, nil
		case "enter", "esc", "q":
			_, code := m.summaryText()
			return m, m.quit(code, "summary-key")
		case "ctrl+c":
			_, code := m.summaryText()
			return m, m.quit(code, "ctrl+c")
		case "c":
			return m, m.copyOutput()
		}
		return m, nil
	}
	if k == "q" {
		return m, m.quit(130, "q")
	}
	if m.phase == phaseRunning {
		if k == "esc" || k == "ctrl+c" {
			m.cancelRun()
		}
		return m, nil
	}
	if m.phase == phaseScanning {
		return m, nil
	}
	if k == "esc" || k == "ctrl+c" {
		if m.phase == phasePackages {
			if k == "esc" && m.filter != "" {
				m.clearFilter()
				return m, nil
			}
			m.clearFilter()
			m.phase = phaseSources
			m.flow.Stage = state.StageSources
			log.Log("ui.stage", log.Fields{"stage": string(state.StageSources)}, log.Info)
			m.layout()
			return m, nil
		}
		reason := "escape"
		if k == "ctrl+c" {
			reason = "ctrl+c"
		}
		return m, m.quit(130, reason)
	}

	switch m.phase {
	case phaseSources:
		switch {
		case key.Matches(msg, m.keys.Up):
			m.flow.SourceCursor = state.ClampIndex(m.flow.SourceCursor, -1, len(m.flow.Sources))
			m.pulseCursor()
		case key.Matches(msg, m.keys.Down):
			m.flow.SourceCursor = state.ClampIndex(m.flow.SourceCursor, 1, len(m.flow.Sources))
			m.pulseCursor()
		case key.Matches(msg, m.keys.Toggle):
			if row, ok := m.currentSource(); ok {
				m.flow = state.ToggleSource(m.flow, row.ID)
				m.pulseCursor()
			}
		case key.Matches(msg, m.keys.All):
			allAvailable := state.AllSelectedSourcesAvailable(m.flow)
			m.flow = state.SetAllSources(m.flow, len(m.flow.SelectedSources) != allAvailable)
			m.pulseCursor()
		case key.Matches(msg, m.keys.Enter):
			m.startScan()
		}
	case phasePackages:
		switch {
		case k == "/":
			return m, m.openFilter()
		case key.Matches(msg, m.keys.Up):
			m.moveItemCursor(-1)
		case key.Matches(msg, m.keys.Down):
			m.moveItemCursor(1)
		case key.Matches(msg, m.keys.Toggle):
			if id, ok := m.currentItemID(); ok {
				m.flow = state.ToggleItem(m.flow, id)
				m.pulseCursor()
			}
		case key.Matches(msg, m.keys.All):
			allOn := len(m.flow.SelectedItems) == len(state.DefaultSelection(m.flow.Groups))
			m.flow = state.SetAllItems(m.flow, !allOn)
			m.pulseCursor()
		case key.Matches(msg, m.keys.Enter):
			if len(state.SelectedUpgradableIDs(m.flow)) > 0 {
				return m, m.openConfirm()
			}
			m.startRun()
		}
	}
	return m, nil
}

func (m *Model) currentSource() (state.SourceRow, bool) {
	if m.flow.SourceCursor < 0 || m.flow.SourceCursor >= len(m.flow.Sources) {
		return state.SourceRow{}, false
	}
	return m.flow.Sources[m.flow.SourceCursor], true
}

func (m *Model) currentItemID() (string, bool) {
	if m.flow.ItemCursor < 0 || m.flow.ItemCursor >= len(m.flow.ItemOrder) {
		return "", false
	}
	return m.flow.ItemOrder[m.flow.ItemCursor], true
}

func (m *Model) openFilter() tea.Cmd {
	m.filtering = true
	if m.filterInput.Value() != m.filter {
		m.filterInput.SetValue(m.filter)
	}
	return m.filterInput.Focus()
}

func (m *Model) stopFilter(clear bool) {
	m.filtering = false
	m.filterInput.Blur()
	if clear {
		m.filter = ""
		m.filterInput.SetValue("")
	}
	m.cursorToVisible()
}

func (m *Model) clearFilter() {
	m.filtering = false
	m.filter = ""
	m.filterInput.Blur()
	m.filterInput.SetValue("")
}

func (m *Model) matchesFilter(item types.UpgradeItem) bool {
	if m.filter == "" {
		return true
	}
	needle := strings.ToLower(m.filter)
	return strings.Contains(strings.ToLower(item.Name), needle) ||
		strings.Contains(strings.ToLower(item.ID), needle) ||
		strings.Contains(strings.ToLower(item.Source), needle)
}

func (m *Model) visibleItemIndexes() []int {
	out := make([]int, 0, len(m.flow.ItemOrder))
	for i, id := range m.flow.ItemOrder {
		item, ok := state.FindItem(m.flow.Groups, id)
		if !ok {
			continue
		}
		if m.matchesFilter(item) {
			out = append(out, i)
		}
	}
	return out
}

func (m *Model) cursorToVisible() {
	visible := m.visibleItemIndexes()
	if len(visible) == 0 {
		m.flow.ItemCursor = 0
		return
	}
	for _, index := range visible {
		if index == m.flow.ItemCursor {
			return
		}
	}
	m.flow.ItemCursor = visible[0]
}

func (m *Model) moveItemCursor(delta int) {
	visible := m.visibleItemIndexes()
	if len(visible) == 0 {
		return
	}
	position := 0
	found := false
	for i, index := range visible {
		if index == m.flow.ItemCursor {
			position = i
			found = true
			break
		}
	}
	if !found {
		position = 0
	}
	position = max(0, min(len(visible)-1, position+delta))
	m.flow.ItemCursor = visible[position]
	m.pulseCursor()
}

func (m *Model) startScan() {
	m.clearFilter()
	m.flow = state.BeginScan(m.flow)
	m.phase = phaseScanning
	log.Log("ui.stage", log.Fields{"stage": string(state.StageScanning)}, log.Info)
	m.scanList = m.scanList[:0]
	for _, row := range m.flow.Sources {
		if m.flow.SelectedSources[row.ID] {
			m.scanList = append(m.scanList, row.ID)
		}
	}
	m.scanDone = make([]bool, len(m.scanList))
	m.scanFailed = make([]bool, len(m.scanList))
	m.scanIndex = 0
	m.scanTick = 0
	m.scanErrors = nil
	if !m.opts.Demo {
		eng := m.engine
		events := m.events
		wanted := append([]string(nil), m.scanList...)
		go func() {
			if eng == nil {
				events <- scanFinishedMsg{result: engine.ScanResult{Errors: []string{"engine not ready"}}}
				return
			}
			result := engine.Scan(context.Background(), eng, wanted, engine.Events{
				OnScanDone: func(src types.Source, items []types.UpgradeItem) {
					list := append([]types.UpgradeItem(nil), items...)
					events <- scanDoneMsg{sourceID: src.ID(), items: list}
				},
				OnScanError: func(src types.Source, message string) {
					events <- scanErrorMsg{sourceID: src.ID(), message: message}
				},
			})
			events <- scanFinishedMsg{result: result}
		}()
	}
	m.layout()
}

func (m *Model) advanceScan() tea.Cmd {
	m.scanTick++
	if m.scanTick < scanFrames {
		return nil
	}
	m.scanTick = 0
	if m.scanIndex < len(m.scanList) {
		m.scanDone[m.scanIndex] = true
		m.scanIndex++
	}
	if m.scanIndex >= len(m.scanList) {
		m.finishScan()
	}
	return nil
}

func (m *Model) finishScan() {
	filtered := make([]types.UpgradeItem, 0, len(m.items))
	for _, item := range m.items {
		if m.flow.SelectedSources[item.Source] {
			filtered = append(filtered, item)
		}
	}
	m.flow = state.ApplyScanResults(m.flow, filtered, nil)
	m.phase = phasePackages
	log.Log("ui.stage", log.Fields{"stage": string(state.StagePackages)}, log.Info)
	m.layout()
	if m.opts.AutoYes {
		m.startRun()
	}
}

func (m *Model) startRun() {
	ids := state.SelectedUpgradableIDs(m.flow)
	if len(ids) == 0 {
		m.finishWithNoWork()
		return
	}
	m.results = nil
	m.output = nil
	m.doneOutput = false
	m.runRows = m.runRows[:0]
	m.clearFilter()
	selectedItems := make([]types.UpgradeItem, 0, len(ids))
	for _, id := range ids {
		item, _ := state.FindItem(m.flow.Groups, id)
		selectedItems = append(selectedItems, item)
		m.runRows = append(m.runRows, runRow{item: item, status: runPending})
	}
	m.runIndex = 0
	m.runStep = 0
	m.progressShown = 0
	m.progressTarget = 0
	m.finishPending = false
	m.finishCancelled = false
	m.finishHold = 0
	m.runCancelled = false
	m.phase = phaseRunning
	log.Log("ui.stage", log.Fields{"stage": string(state.StageApplying), "items": len(m.runRows), "dryRun": m.opts.DryRun}, log.Info)
	groupSources := map[string]bool{}
	for _, item := range selectedItems {
		groupSources[item.Source] = true
	}
	log.Log("ui.upgrade", log.Fields{"items": len(m.runRows), "groups": len(groupSources), "dryRun": m.opts.DryRun}, log.Info)
	if m.opts.Demo {
		m.activateRow(0)
	} else {
		m.runRows[0].status = runActive
	}
	m.layout()
	m.syncViewport()
	if m.opts.Demo {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	m.runCancel = cancel
	eng := m.engine
	events := m.events
	var groups []engine.Group
	if eng != nil {
		groups = engine.GroupBySource(eng, selectedItems)
	}
	go func() {
		for _, group := range groups {
			if ctx.Err() != nil {
				break
			}
			engine.ApplyGroup(ctx, group.Source, group.Items, m.opts.DryRun, engine.Events{
				OnResult: func(result types.UpgradeResult) {
					events <- resultMsg{result: result}
				},
			})
		}
		events <- applyFinishedMsg{cancelled: ctx.Err() != nil}
	}()
}

func (m *Model) activateRow(index int) {
	if index < 0 || index >= len(m.runRows) {
		return
	}
	m.runRows[index].status = runActive
	if m.opts.Demo {
		m.output = append(m.output, logLine{kind: logCmd, text: "$ " + demoCommand(m.runRows[index].item)})
		m.syncViewport()
	}
}

func (m *Model) advanceRun() tea.Cmd {
	if m.runIndex >= len(m.runRows) {
		return nil
	}
	m.runStep++
	row := &m.runRows[m.runIndex]
	lines := demoTranscript(row.item)

	if m.runStep == 1 {
		if len(lines) > 0 {
			m.output = append(m.output, lines[0])
		}
		m.syncViewport()
		return nil
	}
	if len(lines) > 1 {
		m.output = append(m.output, lines[1:]...)
		m.syncViewport()
	}

	failed := demoFails(row.item)
	if failed {
		row.status = runFailed
	} else {
		row.status = runDone
	}
	result := types.UpgradeResult{
		Item:           row.item,
		OK:             !failed,
		Command:        demoCommand(row.item),
		RebootRequired: demoReboot(row.item),
		Output:         strings.Join(transcriptTexts(lines), "\n"),
	}
	if failed {
		result.Error = demoFailureText(row.item)
	}
	m.results = append(m.results, result)

	completed := float64(m.runIndex+1) / float64(len(m.runRows))
	m.progressTarget = completed

	m.runIndex++
	m.runStep = 0
	if m.runIndex < len(m.runRows) {
		m.activateRow(m.runIndex)
		return nil
	}
	m.beginFinish(false)
	return nil
}

func transcriptTexts(lines []logLine) []string {
	texts := make([]string, 0, len(lines))
	for _, line := range lines {
		texts = append(texts, line.text)
	}
	return texts
}

func (m *Model) cancelRun() {
	if m.finishPending {
		m.completeFinish()
		return
	}
	if m.opts.Demo {
		m.finishRun(true)
		return
	}
	if m.runCancel != nil && !m.runCancelled {
		m.runCancelled = true
		m.output = append(m.output, logLine{kind: logOut, text: "cancelling…"})
		m.syncViewport()
		m.runCancel()
	}
}

func (m *Model) beginFinish(cancelled bool) {
	if cancelled {
		m.finishRun(true)
		return
	}
	m.finishPending = true
	m.finishCancelled = false
	m.finishHold = finishHoldFrames
	m.progressTarget = 1
}

func (m *Model) completeFinish() {
	cancelled := m.finishCancelled
	m.finishPending = false
	m.finishCancelled = false
	m.finishHold = 0
	m.finishRun(cancelled)
}

func (m *Model) finishRun(cancelled bool) {
	m.phase = phaseDone
	m.summary = m.buildSummary(cancelled)
	m.logSummary()
	level := log.Info
	if m.summary.failed > 0 || cancelled {
		level = log.Warn
	}
	log.Log("ui.upgrade.end", log.Fields{
		"ok":        m.summary.upgraded,
		"failed":    m.summary.failed,
		"skipped":   m.summary.skipped,
		"reboot":    m.summary.reboot,
		"dryRun":    m.opts.DryRun,
		"cancelled": cancelled,
	}, level)
	m.layout()
}

func (m *Model) finishWithNoWork() {
	m.phase = phaseDone
	m.summary = m.buildSummary(false)
	m.logSummary()
	m.layout()
}

func (m *Model) logSummary() {
	text, code := m.summaryText()
	level := log.Info
	if code != 0 {
		level = log.Warn
	}
	log.Log("ui.stage", log.Fields{"stage": string(state.StageDone)}, log.Info)
	log.Log("ui.summary", log.Fields{"summary": text, "exitCode": code}, level)
}

func (m *Model) summaryText() (string, int) {
	s := m.summary
	verb := "upgraded"
	if m.opts.DryRun {
		verb = "would upgrade"
	}
	switch {
	case s.cancelled:
		return "Run cancelled", 130
	case s.failed > 0:
		return fmt.Sprintf("Done: %d %s, %d failed.", s.upgraded, verb, s.failed), 1
	case s.upgraded == 0:
		return "Nothing to do", 0
	default:
		return fmt.Sprintf("Done: %d %s, 0 failed.", s.upgraded, verb), 0
	}
}

func (m *Model) buildSummary(cancelled bool) summaryInfo {
	s := summaryInfo{cancelled: cancelled}
	rows := make([]summaryRow, len(m.runRows))
	for i, row := range m.runRows {
		rows[i] = summaryRow{item: row.item, status: runPending}
	}
	filled := make([]bool, len(rows))
	for _, result := range m.results {
		if result.OK {
			s.upgraded++
		} else {
			s.failed++
		}
		if result.RebootRequired {
			s.reboot = true
		}
		rowIndex := -1
		for i := range rows {
			if !filled[i] && rows[i].item.ID == result.Item.ID {
				rowIndex = i
				break
			}
		}
		if rowIndex < 0 {
			rows = append(rows, summaryRow{})
			filled = append(filled, false)
			rowIndex = len(rows) - 1
		}
		filled[rowIndex] = true
		status := runFailed
		if result.OK {
			status = runDone
		}
		rows[rowIndex] = summaryRow{
			item:   result.Item,
			status: status,
			err:    result.Error,
			reboot: result.RebootRequired,
		}
	}
	s.rows = rows
	for _, group := range m.flow.Groups {
		for _, item := range group.Items {
			if state.IsLocked(item) {
				s.skipped++
			}
		}
	}
	return s
}

func (m *Model) handleDiscovered(msg discoveredMsg) {
	if msg.err != nil {
		m.fatalErr = msg.err.Error()
		log.Log("session.discover.error", log.Fields{"error": msg.err}, log.Error)
		return
	}
	m.engine = msg.eng
	m.warnings = append(m.warnings, msg.eng.Warnings...)
	rows := make([]state.SourceRow, 0, len(msg.eng.Sources))
	sources := make([]sourceInfo, 0, len(msg.eng.Sources))
	for _, entry := range msg.eng.Sources {
		id := entry.Source.ID()
		title := entry.Source.Title()
		rows = append(rows, state.SourceRow{ID: id, Title: title, Available: entry.Available})
		sources = append(sources, sourceInfo{ID: id, Title: title, Available: entry.Available})
	}
	m.sources = sources
	m.flow = state.InitialFlow(rows)
	m.layout()
	if m.opts.AutoYes {
		m.startScan()
	}
}

func (m *Model) handleEvent(msg tea.Msg) tea.Cmd {
	switch event := msg.(type) {
	case scanDoneMsg:
		for i, id := range m.scanList {
			if id == event.sourceID {
				if !m.scanDone[i] {
					m.scanDone[i] = true
					m.scanIndex++
				}
				break
			}
		}
		for i := range m.sources {
			if m.sources[i].ID == event.sourceID {
				m.sources[i].Count = len(event.items)
				break
			}
		}
	case scanErrorMsg:
		for i, id := range m.scanList {
			if id == event.sourceID {
				if !m.scanDone[i] {
					m.scanDone[i] = true
					m.scanFailed[i] = true
					m.scanIndex++
				}
				break
			}
		}
	case scanFinishedMsg:
		m.scanErrors = append(m.scanErrors, event.result.Errors...)
		m.flow = state.ApplyScanResults(m.flow, event.result.Items, event.result.Errors)
		m.phase = phasePackages
		log.Log("ui.stage", log.Fields{"stage": string(state.StagePackages)}, log.Info)
		m.layout()
		if m.opts.AutoYes {
			m.startRun()
		}
	case resultMsg:
		m.handleResult(event.result)
	case applyFinishedMsg:
		cancelled := event.cancelled || m.runCancelled
		m.runCancel = nil
		m.beginFinish(cancelled)
	}
	return nil
}

func (m *Model) handleResult(result types.UpgradeResult) {
	m.results = append(m.results, result)
	rowIndex := -1
	for i := range m.runRows {
		if m.runRows[i].item.ID == result.Item.ID && m.runRows[i].status != runDone && m.runRows[i].status != runFailed {
			rowIndex = i
			break
		}
	}
	if rowIndex >= 0 {
		m.runRows[rowIndex].item = result.Item
		if result.OK {
			m.runRows[rowIndex].status = runDone
		} else {
			m.runRows[rowIndex].status = runFailed
		}
	}
	if result.Command != "" {
		m.output = append(m.output, logLine{kind: logCmd, text: "$ " + result.Command})
	}
	if result.Output != "" {
		for _, raw := range strings.Split(result.Output, "\n") {
			line := strings.TrimRight(raw, "\r")
			if strings.TrimSpace(line) == "" {
				continue
			}
			m.output = append(m.output, logLine{kind: logOut, text: "  " + line})
		}
	}
	if result.OK {
		text := "✓ " + result.Item.Name
		if label := state.VersionLabel(result.Item); label != "" {
			text += "  " + label
		}
		if result.RebootRequired {
			text += " — restart required"
		}
		m.output = append(m.output, logLine{kind: logOK, text: text})
	} else {
		m.output = append(m.output, logLine{kind: logErr, text: "✖ " + result.Item.Name + ": " + result.Error})
	}
	completed := 0
	for _, row := range m.runRows {
		if row.status == runDone || row.status == runFailed {
			completed++
		}
	}
	if len(m.runRows) > 0 {
		m.progressTarget = float64(completed) / float64(len(m.runRows))
	}
	m.runIndex = rowIndex + 1
	if m.runIndex >= 0 && m.runIndex < len(m.runRows) {
		m.runRows[m.runIndex].status = runActive
	}
	m.syncViewport()
}

func (m *Model) copyOutput() tea.Cmd {
	report := m.copyReport()
	m.toastText = "copied"
	m.toastFrames = toastFrameCount
	log.Log("ui.clipboard", log.Fields{"chars": len([]rune(report))}, log.Info)
	return tea.SetClipboard(report)
}

func (m *Model) copyReport() string {
	var b strings.Builder
	summary, _ := m.summaryText()
	fmt.Fprintf(&b, "updater-charm %s — %s\n", m.opts.Version, summary)
	for _, result := range m.results {
		if result.OK {
			fmt.Fprintf(&b, "✔ %s %s\n", result.Item.Name, state.LockedHint(result.Item))
			continue
		}
		message := result.Error
		if message == "" {
			message = "failed"
		}
		fmt.Fprintf(&b, "✖ %s: %s\n", result.Item.Name, message)
	}
	if m.summary.reboot {
		b.WriteString("⚠ A restart is required to finish some updates.\n")
	}
	if path := log.Path(); path != "" {
		fmt.Fprintf(&b, "log: %s\n", path)
	}
	return b.String()
}

func (m *Model) ExitCode() int {
	if m.fatalErr != "" {
		return 1
	}
	if m.phase == phaseDone {
		_, code := m.summaryText()
		if code == 0 && len(m.scanErrors) > 0 {
			return 1
		}
		return code
	}
	return m.exitCode
}

func (m *Model) QuitReason() string {
	return m.quitReason
}

func (m *Model) quit(code int, reason string) tea.Cmd {
	m.exitCode = code
	m.exitCode = m.ExitCode()
	m.quitReason = reason
	log.Log("ui.quit", log.Fields{"code": m.exitCode, "reason": reason}, log.Info)
	return tea.Quit
}

func (m *Model) phaseLabel() string {
	switch m.phase {
	case phaseSources:
		return "SOURCES"
	case phaseScanning:
		return "SCANNING"
	case phasePackages:
		return "PACKAGES"
	case phaseRunning:
		return "UPGRADING"
	default:
		return "SUMMARY"
	}
}

func (m *Model) phaseIndex() int {
	switch m.phase {
	case phaseSources, phaseScanning:
		return 0
	case phasePackages:
		return 1
	case phaseRunning:
		return 2
	default:
		return 3
	}
}

func (m *Model) selectedSourceCount() int {
	count := 0
	for _, row := range m.flow.Sources {
		if m.flow.SelectedSources[row.ID] {
			count++
		}
	}
	return count
}

func (m *Model) upgradeCount() int {
	count := 0
	for _, group := range m.flow.Groups {
		for _, item := range group.Items {
			if !state.IsLocked(item) {
				count++
			}
		}
	}
	return count
}
