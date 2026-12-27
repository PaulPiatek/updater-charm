package npm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"updater-charm/internal/log"
	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

type Runner func(ctx context.Context, cmd []string, options proc.Options) (proc.Result, error)

type Source struct {
	runner Runner
	npm    string
}

func New() *Source {
	return &Source{runner: proc.Run, npm: proc.Which("npm", "npm")}
}

func NewWithRunner(runner Runner, npmPath string) *Source {
	return &Source{runner: runner, npm: npmPath}
}

func (s *Source) ID() string { return "npm" }

func (s *Source) Title() string { return "Global npm packages" }

func (s *Source) Available(ctx context.Context) (bool, error) {
	res, err := s.runner(ctx, []string{s.npm, "--version"}, proc.Options{Src: "npm"})
	if err != nil {
		return false, nil
	}
	return res.Code == 0, nil
}

type outdatedEntry struct {
	Current  string `json:"current"`
	Wanted   string `json:"wanted"`
	Latest   string `json:"latest"`
	Location string `json:"location"`
}

func (s *Source) List(ctx context.Context) ([]types.UpgradeItem, error) {
	res, err := s.runner(ctx, []string{s.npm, "outdated", "-g", "--json"}, proc.Options{Src: "npm"})
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(res.Stdout)
	level := log.Info
	if res.Code != 0 && res.Code != 1 {
		level = log.Warn
	}
	log.Log("npm.list", log.Fields{
		"src":         "npm",
		"code":        res.Code,
		"chars":       len([]rune(text)),
		"stderrChars": len([]rune(res.Stderr)),
	}, level)

	if text == "" {
		if res.Code != 0 && res.Code != 1 {
			message := strings.TrimSpace(res.Stderr)
			if message == "" {
				message = fmt.Sprintf("npm outdated exited with code %d", res.Code)
			}
			return nil, fmt.Errorf("%s", message)
		}
		return []types.UpgradeItem{}, nil
	}

	var parsed any
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return []types.UpgradeItem{}, nil
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return []types.UpgradeItem{}, nil
	}
	if errorValue, exists := record["error"]; exists {
		message := npmErrorDetail(errorValue)
		if message == "" {
			message = "npm outdated failed"
		}
		return nil, fmt.Errorf("%s", message)
	}

	names := make([]string, 0, len(record))
	for name := range record {
		names = append(names, name)
	}
	slices.Sort(names)

	items := make([]types.UpgradeItem, 0, len(names))
	for _, name := range names {
		raw, ok := record[name]
		if !ok {
			continue
		}
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		var info outdatedEntry
		if err := json.Unmarshal(encoded, &info); err != nil {
			continue
		}
		if info.Current == "" && info.Latest == "" && info.Wanted == "" {
			continue
		}
		current := info.Current
		if current == "" {
			current = "unknown"
		}
		latest := info.Latest
		if latest == "" {
			latest = info.Wanted
		}
		if latest == "" {
			latest = "unknown"
		}
		item := types.UpgradeItem{
			ID:      "npm:" + name,
			Source:  "npm",
			Name:    name,
			Current: current,
			Latest:  latest,
		}
		if info.Location != "" {
			item.Meta = map[string]any{"location": info.Location}
		}
		items = append(items, item)
	}
	log.Log("npm.list.parsed", log.Fields{
		"src":     "npm",
		"entries": len(record),
		"items":   len(items),
	}, log.Info)
	return items, nil
}

func npmErrorDetail(value any) string {
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	if summary, ok := record["summary"].(string); ok && summary != "" {
		return summary
	}
	if detail, ok := record["detail"].(string); ok && detail != "" {
		return detail
	}
	return ""
}

func (s *Source) Upgrade(ctx context.Context, item types.UpgradeItem, opts types.UpgradeOptions) (types.UpgradeResult, error) {
	command := fmt.Sprintf("npm install -g %s@latest", item.Name)
	if opts.DryRun {
		return types.UpgradeResult{Item: item, OK: true, Command: command}, nil
	}
	res, err := s.runner(ctx, []string{s.npm, "install", "-g", item.Name + "@latest"}, proc.Options{
		Src:  "npm",
		Item: item.ID,
	})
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
