package headless

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"updater-charm/internal/engine"
	"updater-charm/internal/state"
	"updater-charm/internal/types"
)

type Options struct {
	Cwd          string
	SourceFilter []string
	DryRun       bool
	Yes          bool
	JSON         bool
	Out          io.Writer
	Err          io.Writer
}

func (o *Options) out() io.Writer {
	if o.Out == nil {
		return os.Stdout
	}
	return o.Out
}

func (o *Options) err() io.Writer {
	if o.Err == nil {
		return os.Stderr
	}
	return o.Err
}

func (o *Options) outln(text string) {
	fmt.Fprintln(o.out(), text)
}

func (o *Options) errln(text string) {
	fmt.Fprintln(o.err(), text)
}

func Run(ctx context.Context, opts Options) int {
	eng, err := engine.Discover(ctx, engine.DiscoverOptions{
		Cwd:          opts.Cwd,
		SourceFilter: opts.SourceFilter,
	})
	if err != nil {
		opts.errln(err.Error())
		return 1
	}
	for _, warning := range eng.Warnings {
		opts.errln("warning: " + warning)
	}

	wanted := make([]string, 0, len(eng.Sources))
	for _, entry := range eng.Sources {
		if entry.Available {
			wanted = append(wanted, entry.Source.ID())
		}
	}
	scanned := engine.Scan(ctx, eng, wanted, engine.Events{})
	scanFailed := len(scanned.Errors) > 0

	if opts.JSON {
		encoded, encodeErr := json.MarshalIndent(scanned.Items, "", "  ")
		if encodeErr != nil {
			opts.errln(encodeErr.Error())
			return 1
		}
		opts.outln(string(encoded))
		for _, failure := range scanned.Errors {
			opts.errln(failure)
		}
		if scanFailed {
			return 1
		}
		return 0
	}

	for _, failure := range scanned.Errors {
		opts.errln("error: " + failure)
	}

	upgradable := make([]types.UpgradeItem, 0, len(scanned.Items))
	for _, item := range scanned.Items {
		if !state.IsLocked(item) {
			upgradable = append(upgradable, item)
		}
	}
	if scanned.Ignored+scanned.Pinned > 0 {
		opts.outln(fmt.Sprintf("(%d ignored · %d pinned by config)", scanned.Ignored, scanned.Pinned))
	}

	if len(upgradable) == 0 {
		if len(scanned.Items) > 0 {
			opts.outln("Nothing to do.")
		} else {
			opts.outln("Nothing to do 🎉")
		}
		if scanFailed {
			return 1
		}
		return 0
	}

	groups := engine.GroupBySource(eng, upgradable)
	if opts.DryRun {
		planned := make([]types.UpgradeResult, 0, len(upgradable))
		for _, group := range groups {
			planned = append(planned, engine.ApplyGroup(ctx, group.Source, group.Items, true, engine.Events{})...)
		}
		for _, result := range planned {
			opts.outln(fmt.Sprintf("%s  (%s)", result.Item.Name, state.LockedHint(result.Item)))
			opts.outln("  $ " + result.Command)
		}
		opts.outln(fmt.Sprintf("Would upgrade %d package(s).", len(planned)))
		if scanFailed {
			return 1
		}
		return 0
	}

	if !opts.Yes {
		opts.outln("Interactive selection needs a terminal. Re-run with --yes to upgrade all.")
		return 2
	}

	okCount, failedCount := 0, 0
	reboot := false
	for _, group := range groups {
		results := engine.ApplyGroup(ctx, group.Source, group.Items, false, engine.Events{})
		for _, result := range results {
			if result.OK {
				okCount++
				opts.outln(fmt.Sprintf("✔ %s %s", result.Item.Name, state.LockedHint(result.Item)))
			} else {
				failedCount++
				message := result.Error
				if message == "" {
					message = "failed"
				}
				opts.errln(fmt.Sprintf("✖ %s: %s", result.Item.Name, message))
			}
			if result.RebootRequired {
				reboot = true
			}
		}
	}
	if reboot {
		opts.outln("⚠ A restart is required to finish some updates.")
	}
	opts.outln(fmt.Sprintf("Done: %d upgraded, %d failed.", okCount, failedCount))
	if failedCount > 0 || scanFailed {
		return 1
	}
	return 0
}
