package engine

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"updater-charm/internal/config"
	"updater-charm/internal/log"
	"updater-charm/internal/source"
	"updater-charm/internal/types"
)

type AvailableSource struct {
	Source    types.Source
	Available bool
}

type Engine struct {
	Config   config.LoadedConfig
	Sources  []AvailableSource
	Warnings []string
}

type Events struct {
	OnScanStart func(source types.Source)
	OnScanDone  func(source types.Source, items []types.UpgradeItem)
	OnScanError func(source types.Source, message string)
	OnResult    func(result types.UpgradeResult)
}

type ScanResult struct {
	Items   []types.UpgradeItem
	Ignored int
	Pinned  int
	Errors  []string
}

type Group struct {
	Source types.Source
	Items  []types.UpgradeItem
}

type DiscoverOptions struct {
	Cwd          string
	SourceFilter []string
}

func errorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func Discover(ctx context.Context, options DiscoverOptions) (*Engine, error) {
	cwd := options.Cwd
	if cwd == "" {
		wd, err := os.Getwd()
		if err == nil {
			cwd = wd
		}
	}
	filter := options.SourceFilter
	if filter == nil {
		filter = []string{}
	}
	log.Log("discover.start", log.Fields{"cwd": cwd, "filter": filter}, log.Info)

	cfg := config.LoadConfig(cwd)
	all := source.CreateSources(cfg)
	candidates := make([]types.Source, 0, len(all))
	for _, candidate := range all {
		if len(filter) == 0 || slices.Contains(filter, candidate.ID()) {
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		return nil, fmt.Errorf("Unknown source(s): %s", strings.Join(filter, ", "))
	}

	available := make([]AvailableSource, 0, len(candidates))
	for _, candidate := range candidates {
		ok, err := candidate.Available(ctx)
		if err != nil {
			ok = false
		}
		available = append(available, AvailableSource{Source: candidate, Available: ok})
		level := log.Info
		if !ok {
			level = log.Warn
		}
		log.Log("discover.source", log.Fields{
			"src":       candidate.ID(),
			"title":     candidate.Title(),
			"available": ok,
		}, level)
	}

	anyAvailable := false
	for _, entry := range available {
		if entry.Available {
			anyAvailable = true
			break
		}
	}
	if !anyAvailable {
		return nil, fmt.Errorf("No usable sources found.")
	}

	unknown := make([]string, 0)
	for _, id := range filter {
		found := false
		for _, candidate := range all {
			if candidate.ID() == id {
				found = true
				break
			}
		}
		if !found {
			unknown = append(unknown, id)
		}
	}
	warnings := make([]string, 0, 1)
	if len(unknown) > 0 {
		warnings = append(warnings, "Ignoring unknown source(s): "+strings.Join(unknown, ", "))
	}

	sourceStates := make([]string, 0, len(available))
	for _, entry := range available {
		state := "off"
		if entry.Available {
			state = "on"
		}
		sourceStates = append(sourceStates, entry.Source.ID()+":"+state)
	}
	log.Log("discover.done", log.Fields{
		"filter":   filter,
		"sources":  sourceStates,
		"warnings": warnings,
	}, log.Info)

	// The config's loaded scripts are also the custom source's input; nothing
	// else needs to read them.
	return &Engine{Config: cfg, Sources: available, Warnings: warnings}, nil
}

func Scan(ctx context.Context, eng *Engine, wanted []string, events Events) ScanResult {
	chosen := make([]AvailableSource, 0, len(eng.Sources))
	for _, entry := range eng.Sources {
		if entry.Available && slices.Contains(wanted, entry.Source.ID()) {
			chosen = append(chosen, entry)
		}
	}
	for _, entry := range chosen {
		if events.OnScanStart != nil {
			events.OnScanStart(entry.Source)
		}
	}

	type outcome struct {
		kept    []types.UpgradeItem
		ignored int
		pinned  int
		errText string
	}
	outcomes := make([]outcome, len(chosen))
	var wg sync.WaitGroup
	for index, entry := range chosen {
		wg.Add(1)
		go func(index int, entry AvailableSource) {
			defer wg.Done()
			src := entry.Source
			startedAt := time.Now()
			log.Log("scan.start", log.Fields{"src": src.ID()}, log.Info)
			listed, err := src.List(ctx)
			if err != nil {
				detail := errorMessage(err)
				outcomes[index] = outcome{errText: fmt.Sprintf("%s: %s", src.Title(), detail)}
				log.Log("scan.error", log.Fields{
					"src":       src.ID(),
					"error":     detail,
					"elapsedMs": time.Since(startedAt).Milliseconds(),
				}, log.Error)
				if events.OnScanError != nil {
					events.OnScanError(src, detail)
				}
				return
			}
			applied := config.ApplyConfig(listed, config.UpdaterConfig{
				Ignore: eng.Config.Ignore,
				Pin:    eng.Config.Pin,
			})
			outcomes[index] = outcome{kept: applied.Kept, ignored: applied.Ignored, pinned: applied.Pinned}
			log.Log("scan.done", log.Fields{
				"src":       src.ID(),
				"listed":    len(listed),
				"items":     len(applied.Kept),
				"ignored":   applied.Ignored,
				"pinned":    applied.Pinned,
				"elapsedMs": time.Since(startedAt).Milliseconds(),
			}, log.Info)
			if events.OnScanDone != nil {
				events.OnScanDone(src, applied.Kept)
			}
		}(index, entry)
	}
	wg.Wait()

	result := ScanResult{Items: make([]types.UpgradeItem, 0), Errors: make([]string, 0)}
	for _, entry := range outcomes {
		result.Items = append(result.Items, entry.kept...)
		result.Ignored += entry.ignored
		result.Pinned += entry.pinned
		if entry.errText != "" {
			result.Errors = append(result.Errors, entry.errText)
		}
	}
	return result
}

func ApplyGroup(ctx context.Context, src types.Source, items []types.UpgradeItem, dryRun bool, events Events) []types.UpgradeResult {
	startedAt := time.Now()
	emitted := 0
	emit := func(result types.UpgradeResult) {
		emitted++
		level := log.Info
		if !result.OK {
			level = log.Warn
		}
		log.Log("engine.result", log.Fields{
			"src":     src.ID(),
			"item":    result.Item.ID,
			"ok":      result.OK,
			"error":   result.Error,
			"command": result.Command,
		}, level)
		if events.OnResult != nil {
			events.OnResult(result)
		}
	}

	batch, isBatch := src.(types.BatchSource)
	log.Log("engine.group", log.Fields{
		"src":    src.ID(),
		"title":  src.Title(),
		"items":  len(items),
		"batch":  isBatch,
		"dryRun": dryRun,
	}, log.Info)

	failed := func(item types.UpgradeItem, err error) types.UpgradeResult {
		return types.UpgradeResult{Item: item, OK: false, Command: src.Title(), Error: errorMessage(err)}
	}
	finish := func(results []types.UpgradeResult) []types.UpgradeResult {
		level := log.Info
		if len(results) != emitted {
			level = log.Error
		}
		log.Log("engine.group.end", log.Fields{
			"src":       src.ID(),
			"returned":  len(results),
			"emitted":   emitted,
			"elapsedMs": time.Since(startedAt).Milliseconds(),
		}, level)
		return results
	}
	options := types.UpgradeOptions{DryRun: dryRun}

	if isBatch {
		if err := ctx.Err(); err != nil {
			results := make([]types.UpgradeResult, 0, len(items))
			for _, item := range items {
				results = append(results, failed(item, err))
			}
			for _, result := range results {
				emit(result)
			}
			return finish(results)
		}
		results, err := batch.UpgradeBatch(ctx, items, options)
		if err != nil {
			results = make([]types.UpgradeResult, 0, len(items))
			for _, item := range items {
				results = append(results, failed(item, err))
			}
		}
		for _, result := range results {
			emit(result)
		}
		return finish(results)
	}

	results := make([]types.UpgradeResult, 0, len(items))
	for _, item := range items {
		var result types.UpgradeResult
		if err := ctx.Err(); err != nil {
			result = failed(item, err)
		} else {
			var upgradeErr error
			result, upgradeErr = src.Upgrade(ctx, item, options)
			if upgradeErr != nil {
				result = failed(item, upgradeErr)
			}
		}
		results = append(results, result)
		emit(result)
	}
	return finish(results)
}

func GroupBySource(eng *Engine, items []types.UpgradeItem) []Group {
	groups := make([]Group, 0)
	for _, entry := range eng.Sources {
		groupItems := make([]types.UpgradeItem, 0)
		for _, item := range items {
			if item.Source == entry.Source.ID() {
				groupItems = append(groupItems, item)
			}
		}
		if len(groupItems) > 0 {
			groups = append(groups, Group{Source: entry.Source, Items: groupItems})
		}
	}
	return groups
}

func SourceByID(eng *Engine, id string) types.Source {
	for _, entry := range eng.Sources {
		if entry.Source.ID() == id {
			return entry.Source
		}
	}
	return nil
}
