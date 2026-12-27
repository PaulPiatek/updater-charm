package winget

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"unicode"

	"updater-charm/internal/log"
	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

type Runner func(ctx context.Context, cmd []string, options proc.Options) (proc.Result, error)

type Source struct {
	runner    Runner
	winget    string
	hasWinget bool
}

func New() *Source {
	path := "winget.exe"
	present := false
	if located, err := exec.LookPath("winget"); err == nil {
		path = located
		present = true
	}
	return NewWithRunner(proc.Run, path, present)
}

func NewWithRunner(runner Runner, wingetPath string, present bool) *Source {
	return &Source{runner: runner, winget: wingetPath, hasWinget: present}
}

func (s *Source) ID() string { return "winget" }

func (s *Source) Title() string { return "Windows Package Manager (winget)" }

func (s *Source) Available(ctx context.Context) (bool, error) {
	if runtime.GOOS != "windows" || !s.hasWinget {
		return false, nil
	}
	res, err := s.runner(ctx, []string{s.winget, "--version"}, proc.Options{Src: "winget"})
	if err != nil {
		return false, nil
	}
	return res.Code == 0, nil
}

func isSeparator(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) <= 3 {
		return false
	}
	for _, r := range trimmed {
		if r != '-' {
			return false
		}
	}
	return true
}

var tokenRE = regexp.MustCompile(`\S+`)

func ParseWingetUpgrade(stdout string) []types.UpgradeItem {
	lines := regexp.MustCompile(`\r?\n`).Split(stdout, -1)

	headerIndex := -1
	for i, line := range lines {
		if i+1 >= len(lines) {
			break
		}
		if strings.Contains(line, "Id") && strings.Contains(line, "Available") && isSeparator(lines[i+1]) {
			headerIndex = i
			break
		}
	}
	if headerIndex == -1 {
		return []types.UpgradeItem{}
	}

	header := []rune(lines[headerIndex])
	width := len(header)
	headerText := string(header)

	matches := tokenRE.FindAllStringIndex(headerText, -1)
	starts := make([]int, 0, len(matches))
	tokenNames := make([]string, 0, len(matches))
	columnIndex := make(map[string]int, len(matches))
	for _, match := range matches {
		startRunes := len([]rune(headerText[:match[0]]))
		name := headerText[match[0]:match[1]]
		index := len(starts)
		starts = append(starts, startRunes)
		tokenNames = append(tokenNames, name)
		columnIndex[name] = index
	}

	cellAt := func(lineRunes []rune, name string) string {
		index, ok := columnIndex[name]
		if !ok {
			return ""
		}
		start := starts[index]
		end := len(lineRunes)
		if index+1 < len(starts) {
			end = starts[index+1]
		}
		if start >= len(lineRunes) {
			return ""
		}
		if end > len(lineRunes) {
			end = len(lineRunes)
		}
		return strings.TrimFunc(string(lineRunes[start:end]), unicode.IsSpace)
	}

	_ = tokenNames
	items := make([]types.UpgradeItem, 0)
	for i := headerIndex + 1; i < len(lines); i++ {
		line := lines[i]
		if isSeparator(line) {
			continue
		}
		lineRunes := []rune(line)
		if len(lineRunes) != width {
			break
		}
		id := cellAt(lineRunes, "Id")
		available := cellAt(lineRunes, "Available")
		if id == "" || available == "" {
			continue
		}
		name := cellAt(lineRunes, "Name")
		if name == "" {
			name = id
		}
		current := cellAt(lineRunes, "Version")
		if current == "" {
			current = "unknown"
		}
		sourceName := cellAt(lineRunes, "Source")
		var packageSource any
		if sourceName != "" {
			packageSource = sourceName
		}
		items = append(items, types.UpgradeItem{
			ID:      "winget:" + id,
			Source:  "winget",
			Name:    name,
			Current: current,
			Latest:  available,
			Meta: map[string]any{
				"wingetId":      id,
				"packageSource": packageSource,
			},
		})
	}
	return items
}

func (s *Source) List(ctx context.Context) ([]types.UpgradeItem, error) {
	res, err := s.runner(ctx, []string{
		s.winget,
		"upgrade",
		"--include-unknown",
		"--disable-interactivity",
		"--accept-source-agreements",
	}, proc.Options{Src: "winget"})
	if err != nil {
		return nil, err
	}
	items := ParseWingetUpgrade(res.Stdout)
	level := log.Warn
	if len(items) > 0 {
		level = log.Info
	}
	log.Log("winget.list", log.Fields{
		"src":           "winget",
		"code":          res.Code,
		"chars":         len([]rune(res.Stdout)),
		"items":         len(items),
		"truncatedRows": strings.Count(res.Stdout, "…"),
	}, level)
	if len(items) == 0 && res.Code != 0 {
		message := strings.TrimSpace(res.Stderr)
		if message == "" {
			message = fmt.Sprintf("winget upgrade exited with code %d", res.Code)
		}
		return nil, fmt.Errorf("%s", message)
	}
	return items, nil
}

func quote(arg string) string {
	if strings.IndexFunc(arg, unicode.IsSpace) >= 0 {
		return `"` + arg + `"`
	}
	return arg
}

func (s *Source) Upgrade(ctx context.Context, item types.UpgradeItem, opts types.UpgradeOptions) (types.UpgradeResult, error) {
	wingetID := item.Name
	packageSource := ""
	if item.Meta != nil {
		if id, ok := item.Meta["wingetId"].(string); ok && id != "" {
			wingetID = id
		}
		if source, ok := item.Meta["packageSource"].(string); ok {
			packageSource = source
		}
	}

	args := []string{
		s.winget,
		"upgrade",
		"--id",
		wingetID,
		"--exact",
		"--include-unknown",
		"--accept-package-agreements",
		"--accept-source-agreements",
		"--disable-interactivity",
		"--silent",
	}
	if packageSource != "" {
		args = append(args, "--source", packageSource)
	}
	display := make([]string, 0, len(args))
	display = append(display, "winget")
	for _, arg := range args[1:] {
		display = append(display, quote(arg))
	}
	command := strings.Join(display, " ")
	if opts.DryRun {
		return types.UpgradeResult{Item: item, OK: true, Command: command}, nil
	}

	res, err := s.runner(ctx, args, proc.Options{Src: "winget", Item: item.ID})
	if err != nil {
		return types.UpgradeResult{Item: item, OK: false, Command: command, Error: err.Error()}, nil
	}
	output := strings.TrimSpace(res.Stdout + res.Stderr)
	result := types.UpgradeResult{
		Item:    item,
		OK:      res.Code == 0,
		Command: command,
		Output:  output,
	}
	if res.Code != 0 {
		message := strings.TrimSpace(res.Stderr)
		if message == "" {
			message = output
		}
		if message == "" {
			message = fmt.Sprintf("exit code %d", res.Code)
		}
		result.Error = message
	}
	return result, nil
}
