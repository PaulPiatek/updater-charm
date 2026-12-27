package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"updater-charm/internal/app"
	"updater-charm/internal/headless"
	"updater-charm/internal/log"
	"updater-charm/internal/version"
)

const helpText = `updater-charm — interactive terminal updater

Usage:
  updater-charm [options]

Options:
  -n, --dry-run        Show what would be upgraded without changing anything.
  -y, --yes            Skip the pickers and upgrade everything (TUI when interactive).
      --json           Print upgradable packages as JSON and exit.
      --source <id>    Only use the given source (repeatable).
      --log <path>     Write the diagnostic log to this file (default folder: %TEMP%\updater-tui).
      --log-level <l>  off | debug | info | warn | error (default: info).
      --no-log         Do not write a log at all.
  -h, --help           Show this help.
  -v, --version        Show the version.

Sources:
  npm                  Globally installed npm packages.
  winget               Windows Package Manager packages.
  store                Microsoft Store apps (Windows 11 StoreCLI).
  windows-update       Pending Windows updates (needs admin to install).
  custom               Scripts defined in the config (shown when configured).

Interactive keys:
  ↑/↓ or j/k move   space toggle   a all/none   / filter packages
  Enter scan / confirm upgrade   Esc back / clear filter / cancel   ? help   q quit
  Summary: c copies the report (OSC 52) · Enter / q exits

Flow: pick sources, pick packages, watch progress and live output, then review the summary.
Pinned packages are shown locked; ignored ones are hidden (see config).`

type cli struct {
	dryRun      bool
	yes         bool
	json        bool
	sources     []string
	logFile     string
	logLevel    log.Level
	hasLogLevel bool
	noLog       bool
	help        bool
	version     bool
	demo        bool
}

type usageError struct{ message string }

func (e usageError) Error() string { return e.message }

func parseLevel(value string) (log.Level, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "off":
		return log.Off, nil
	case "debug":
		return log.Debug, nil
	case "info":
		return log.Info, nil
	case "warn":
		return log.Warn, nil
	case "error":
		return log.Error, nil
	default:
		return log.Off, usageError{message: fmt.Sprintf("Unknown --log-level: %s (off|debug|info|warn|error)", value)}
	}
}

func parseCLI(args []string) (cli, error) {
	var parsed cli
	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func() (string, error) {
			if i+1 >= len(args) {
				return "", usageError{message: fmt.Sprintf("option %s needs a value", arg)}
			}
			i++
			return args[i], nil
		}
		switch {
		case arg == "-n" || arg == "--dry-run":
			parsed.dryRun = true
		case arg == "-y" || arg == "--yes":
			parsed.yes = true
		case arg == "--json":
			parsed.json = true
		case arg == "--source":
			value, err := next()
			if err != nil {
				return parsed, err
			}
			parsed.sources = append(parsed.sources, value)
		case strings.HasPrefix(arg, "--source="):
			parsed.sources = append(parsed.sources, strings.TrimPrefix(arg, "--source="))
		case arg == "--log":
			value, err := next()
			if err != nil {
				return parsed, err
			}
			parsed.logFile = value
		case strings.HasPrefix(arg, "--log="):
			parsed.logFile = strings.TrimPrefix(arg, "--log=")
		case arg == "--log-level":
			value, err := next()
			if err != nil {
				return parsed, err
			}
			level, err := parseLevel(value)
			if err != nil {
				return parsed, err
			}
			parsed.logLevel = level
			parsed.hasLogLevel = true
		case strings.HasPrefix(arg, "--log-level="):
			level, err := parseLevel(strings.TrimPrefix(arg, "--log-level="))
			if err != nil {
				return parsed, err
			}
			parsed.logLevel = level
			parsed.hasLogLevel = true
		case arg == "--no-log":
			parsed.noLog = true
		case arg == "-h" || arg == "--help":
			parsed.help = true
		case arg == "-v" || arg == "--version":
			parsed.version = true
		case arg == "--demo":
			parsed.demo = true
		case strings.HasPrefix(arg, "-"):
			return parsed, usageError{message: fmt.Sprintf("Unknown option: %s", arg)}
		default:
			return parsed, usageError{message: fmt.Sprintf("Unexpected argument: %s", arg)}
		}
	}
	return parsed, nil
}

func isTTY(file *os.File) bool {
	info, err := file.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func useTUI(stdinTTY, stdoutTTY bool, parsed cli) bool {
	return stdinTTY && stdoutTTY && !parsed.json
}

func main() {
	started := time.Now()

	parsed, err := parseCLI(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		fmt.Fprintln(os.Stderr, "Run `updater-charm --help` for usage.")
		os.Exit(2)
	}
	if parsed.help {
		fmt.Fprintf(os.Stdout, "%s\n", helpText)
		os.Exit(0)
	}
	if parsed.version {
		fmt.Fprintln(os.Stdout, version.Version)
		os.Exit(0)
	}

	interactive := useTUI(isTTY(os.Stdin), isTTY(os.Stdout), parsed)

	if parsed.noLog {
		log.SetLevel(log.Off)
	} else if parsed.hasLogLevel {
		log.SetLevel(parsed.logLevel)
	}
	if parsed.logFile != "" {
		log.SetFile(parsed.logFile)
	}
	switch {
	case interactive:
		log.SetMode(log.ModeTUI)
	case parsed.json:
		log.SetMode(log.ModeJSON)
	case parsed.dryRun:
		log.SetMode(log.ModeDryRun)
	default:
		log.SetMode(log.ModeHeadless)
	}
	log.Start(log.Fields{"version": version.Version})

	code := 1
	reason := "headless"
	var runErr error
	if interactive {
		reason = "unknown"
		program := tea.NewProgram(app.New(app.Options{
			Version:      version.Version,
			Demo:         parsed.demo,
			DryRun:       parsed.dryRun,
			AutoYes:      parsed.yes,
			SourceFilter: parsed.sources,
		}))
		finalModel, err := program.Run()
		runErr = err
		if runErr != nil {
			code = 1
			reason = "error"
		} else if model, ok := finalModel.(*app.Model); ok {
			code = model.ExitCode()
			if quitReason := model.QuitReason(); quitReason != "" {
				reason = quitReason
			}
		} else {
			code = 0
		}
	} else {
		code = headless.Run(context.Background(), headless.Options{
			SourceFilter: parsed.sources,
			DryRun:       parsed.dryRun,
			Yes:          parsed.yes,
			JSON:         parsed.json,
		})
	}

	if runErr != nil {
		log.Log("session.error", log.Fields{"error": runErr}, log.Error)
		fmt.Fprintf(os.Stderr, "updater-charm: %v\n", runErr)
	}
	log.End(code, log.Fields{
		"interactive": interactive,
		"durationMs":  time.Since(started).Milliseconds(),
		"reason":      reason,
	})
	if code != 0 && !interactive {
		if file := log.Path(); file != "" {
			fmt.Fprintf(os.Stderr, "log: %s\n", file)
		}
	}
	os.Exit(code)
}
