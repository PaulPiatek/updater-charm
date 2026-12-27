package custom

import (
	"context"
	"fmt"
	"os"
	"strings"
	"unicode"

	"updater-charm/internal/config"
	"updater-charm/internal/log"
	"updater-charm/internal/marker"
	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

type Runner func(ctx context.Context, cmd []string, options proc.Options) (proc.Result, error)

type Source struct {
	scripts []config.ResolvedScript
	run     Runner
	exists  func(string) bool
}

func New(scripts []config.ResolvedScript) *Source {
	return NewWithRunner(scripts, proc.Run, func(path string) bool {
		_, err := os.Stat(path)
		return err == nil
	})
}

func NewWithRunner(scripts []config.ResolvedScript, runner Runner, exists func(string) bool) *Source {
	copied := make([]config.ResolvedScript, len(scripts))
	copy(copied, scripts)
	return &Source{scripts: copied, run: runner, exists: exists}
}

func (s *Source) ID() string { return "custom" }

func (s *Source) Title() string { return "Custom scripts" }

func (s *Source) Available(context.Context) (bool, error) {
	return len(s.scripts) > 0, nil
}

func (s *Source) List(context.Context) ([]types.UpgradeItem, error) {
	nameCounts := make(map[string]int, len(s.scripts))
	for _, script := range s.scripts {
		nameCounts[script.Name]++
	}
	seen := make(map[string]int)
	items := make([]types.UpgradeItem, 0, len(s.scripts))
	for _, script := range s.scripts {
		exists := s.exists(script.Path) && (script.Interpreter == "" || s.exists(script.Interpreter))
		id := "custom:" + script.Name
		if nameCounts[script.Name] > 1 {
			ordinal := seen[script.Name] + 1
			seen[script.Name] = ordinal
			id = fmt.Sprintf("custom:%s#%d", script.Name, ordinal)
		}
		items = append(items, types.UpgradeItem{
			ID:       id,
			Source:   "custom",
			Name:     script.Name,
			Current:  "script",
			Latest:   "run",
			Hint:     script.Path,
			Disabled: !exists,
			Meta:     map[string]any{"script": script},
		})
	}
	return items, nil
}

func quoteArg(value string) string {
	if strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return `"` + value + `"`
	}
	return value
}

func argvFor(script config.ResolvedScript) []string {
	if script.Interpreter != "" {
		argv := []string{script.Target, script.Path}
		return append(argv, script.Args...)
	}
	argv := []string{script.Target}
	return append(argv, script.Args...)
}

func (s *Source) Upgrade(ctx context.Context, item types.UpgradeItem, opts types.UpgradeOptions) (types.UpgradeResult, error) {
	var script config.ResolvedScript
	if item.Meta != nil {
		if value, ok := item.Meta["script"].(config.ResolvedScript); ok {
			script = value
		}
	}
	if script.Path == "" {
		return types.UpgradeResult{Item: item, OK: false, Command: item.Name, Error: "script definition missing"}, nil
	}

	argv := argvFor(script)
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		quoted[i] = quoteArg(arg)
	}
	command := strings.Join(quoted, " ")

	if opts.DryRun {
		return types.UpgradeResult{Item: item, OK: true, Command: fmt.Sprintf("(in %s) %s", script.Cwd, command)}, nil
	}

	log.Log("custom.run", log.Fields{
		"src":     "custom",
		"item":    item.ID,
		"host":    "capture",
		"cwd":     script.Cwd,
		"argv":    argv,
		"command": command,
	}, log.Info)

	res, err := s.run(ctx, argv, proc.Options{Cwd: script.Cwd, Src: "custom", Item: item.ID})
	if err != nil {
		log.Log("custom.error", log.Fields{"src": "custom", "item": item.ID, "error": err}, log.Error)
		return types.UpgradeResult{Item: item, OK: false, Command: command, Error: err.Error()}, nil
	}

	code := res.Code
	output := res.Stdout
	parsed := marker.Parse(output)
	fail := func() types.UpgradeResult {
		return types.UpgradeResult{Item: item, OK: false, Command: command, Error: fmt.Sprintf("exit code %d", code), Output: output}
	}

	if !parsed.SawMarker {
		level := log.Debug
		if code == 0 {
			level = log.Info
		}
		log.Log("custom.result", log.Fields{
			"src":      "custom",
			"item":     item.ID,
			"marker":   false,
			"captured": true,
			"exitCode": code,
		}, level)
		if code == 0 {
			return types.UpgradeResult{Item: item, OK: true, Command: command, Output: output}, nil
		}
		return fail(), nil
	}

	if parsed.Report == nil {
		log.Log("custom.result", log.Fields{
			"src":      "custom",
			"item":     item.ID,
			"marker":   "invalid",
			"reason":   parsed.Error,
			"exitCode": code,
		}, log.Warn)
		if code == 0 {
			return types.UpgradeResult{Item: item, OK: true, Command: command, Output: output}, nil
		}
		return fail(), nil
	}

	report := *parsed.Report
	if report.Kind == marker.KindError {
		var message any
		if report.Message != "" {
			message = report.Message
		}
		log.Log("custom.result", log.Fields{
			"src":      "custom",
			"item":     item.ID,
			"status":   "error",
			"message":  message,
			"exitCode": code,
		}, log.Warn)
		errText := report.Message
		if errText == "" {
			errText = "failed"
		}
		return types.UpgradeResult{Item: item, OK: false, Command: command, Error: errText, Output: output}, nil
	}

	if code != 0 {
		log.Log("custom.result", log.Fields{
			"src":      "custom",
			"item":     item.ID,
			"status":   report.Kind,
			"exitCode": code,
			"ignored":  "non-zero exit",
		}, log.Warn)
		return fail(), nil
	}

	fields := log.Fields{
		"src":      "custom",
		"item":     item.ID,
		"status":   report.Kind,
		"from":     nil,
		"to":       nil,
		"version":  nil,
		"exitCode": code,
	}
	if report.Kind == marker.KindUpdated {
		if report.From != "" {
			fields["from"] = report.From
		}
		if report.To != "" {
			fields["to"] = report.To
		}
	}
	if report.Kind == marker.KindCurrent && report.Version != "" {
		fields["version"] = report.Version
	}
	log.Log("custom.result", fields, log.Info)
	return types.UpgradeResult{Item: marker.Apply(item, report), OK: true, Command: command, Output: output}, nil
}
