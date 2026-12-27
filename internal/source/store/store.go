package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"updater-charm/internal/log"
	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

type Runner func(ctx context.Context, cmd []string, options proc.Options) (proc.Result, error)

type Source struct {
	runner   Runner
	store    string
	hasStore bool
}

func New() *Source {
	path := "store.exe"
	present := false
	if located, err := exec.LookPath("store"); err == nil {
		path = located
		present = true
	}
	return NewWithRunner(proc.Run, path, present)
}

func NewWithRunner(runner Runner, storePath string, present bool) *Source {
	return &Source{runner: runner, store: storePath, hasStore: present}
}

func (s *Source) ID() string { return "store" }

func (s *Source) Title() string { return "Microsoft Store apps" }

func (s *Source) Available(ctx context.Context) (bool, error) {
	if runtime.GOOS != "windows" || !s.hasStore {
		return false, nil
	}
	res, err := s.runner(ctx, []string{s.store, "--help"}, proc.Options{Src: "store"})
	if err != nil {
		return false, nil
	}
	return res.Code == 0, nil
}

var (
	ansiRE          = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")
	upToDateRE      = regexp.MustCompile(`(?i)up\s*to\s*date|no update|not available|^current$`)
	failedRE        = regexp.MustCompile(`(?i)unknown parameter|no product found|not found|❌|✗|\berror\b|\bfailed\b|cancel|denied|unable|cannot`)
	succeededRE     = regexp.MustCompile(`✅|\binstalled\b|\bupdated\b|already up to date`)
	updatePendingRE = regexp.MustCompile(`(?i)update available for|would you like to apply`)
	updateAppliedRE = regexp.MustCompile(`(?i)already up to date|no update`)
	notAProductRE   = regexp.MustCompile(`(?i)update check failed|no product found|could not find installed product metadata`)
	noUpdatesRE     = regexp.MustCompile(`(?i)no updates found`)
	crlfRE          = regexp.MustCompile(`\r\n?`)
	spawnFailureRE  = regexp.MustCompile(`(?i)uv_spawn|EUNKNOWN|ENOENT|EACCES|EBUSY`)
)

const (
	managedPollDefault  = 10_000
	managedLimitDefault = 3 * 60_000
	watchFirstDefault   = 60_000
	watchEveryDefault   = 45_000
	applyLimitDefault   = 10 * 60_000
	spawnAttempts       = 4
	spawnRetryDefault   = 2_000
)

var nameHeaders = []string{"name", "app", "application", "product"}
var idHeaders = []string{"id", "product id", "package id", "update id", "package family name"}
var versionHeaders = []string{"version", "installed version", "current version", "current"}
var availableHeaders = []string{"available", "update available", "available version", "new version", "latest", "latest version", "update"}
var stateHeaders = []string{"state", "status"}

func StripAnsi(text string) string {
	return ansiRE.ReplaceAllString(text, "")
}

type StoreParseStats struct {
	Tables          int
	HeaderRow       *int
	TableLines      int
	RowLines        int
	Continuations   int
	Rows            int
	SkippedUpToDate int
	Columns         []string
}

func splitCells(line string) []string {
	parts := strings.Split(line, "│")
	if len(parts) > 0 && strings.TrimSpace(parts[0]) == "" {
		parts = parts[1:]
	}
	if len(parts) > 0 && strings.TrimSpace(parts[len(parts)-1]) == "" {
		parts = parts[:len(parts)-1]
	}
	cells := make([]string, len(parts))
	for i, part := range parts {
		cells[i] = strings.TrimSpace(part)
	}
	return cells
}

func containsFold(list []string, value string) bool {
	lower := strings.ToLower(value)
	for _, item := range list {
		if item == lower {
			return true
		}
	}
	return false
}

func ParseStoreUpdates(output string, stats *StoreParseStats) []types.UpgradeItem {
	lines := strings.Split(crlfRE.ReplaceAllString(StripAnsi(output), "\n"), "\n")

	items := make([]types.UpgradeItem, 0)
	seen := make(map[string]bool)
	var header []string
	var rows [][]string
	var markers []int
	nameIndex, idIndex, versionIndex, availableIndex, stateIndex := -1, -1, -1, -1, -1
	tables := 0
	headerRow := -1
	continuations := 0
	skippedUpToDate := 0

	cell := func(cells []string, index int) string {
		if index < 0 || index >= len(cells) {
			return ""
		}
		return strings.TrimSpace(cells[index])
	}

	emit := func() {
		if header == nil || nameIndex < 0 {
			return
		}
		for _, cells := range rows {
			name := cell(cells, nameIndex)
			if name == "" {
				continue
			}
			if stateIndex >= 0 && upToDateRE.MatchString(cell(cells, stateIndex)) {
				skippedUpToDate++
				continue
			}
			storeID := cell(cells, idIndex)
			key := storeID
			if key == "" {
				key = name
			}
			id := "store:" + key
			if seen[id] {
				continue
			}
			seen[id] = true
			item := types.UpgradeItem{
				ID:      id,
				Source:  "store",
				Name:    name,
				Current: cell(cells, versionIndex),
				Latest:  cell(cells, availableIndex),
			}
			if item.Current == "" {
				item.Current = "installed"
			}
			if item.Latest == "" {
				item.Latest = "update"
			}
			if storeID != "" {
				item.Meta = map[string]any{"storeId": storeID}
			}
			items = append(items, item)
		}
	}

	record := func() {
		if stats == nil {
			return
		}
		stats.Tables = tables
		if header != nil && headerRow >= 0 {
			value := headerRow
			stats.HeaderRow = &value
		} else {
			stats.HeaderRow = nil
		}
		stats.RowLines = len(rows)
		stats.Rows = len(items)
		stats.Continuations = continuations
		stats.SkippedUpToDate = skippedUpToDate
		if header != nil {
			stats.Columns = append([]string(nil), header...)
		} else {
			stats.Columns = []string{}
		}
	}

	for index, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "│") {
			continue
		}
		if stats != nil {
			stats.TableLines++
		}
		cells := splitCells(line)
		isHeader := false
		for _, value := range cells {
			if containsFold(nameHeaders, value) {
				isHeader = true
				break
			}
		}
		if isHeader {
			emit()
			tables++
			headerRow = index + 1
			header = cells
			rows = nil
			column := func(names []string) int {
				for i, value := range header {
					if containsFold(names, value) {
						return i
					}
				}
				return -1
			}
			nameIndex = column(nameHeaders)
			idIndex = column(idHeaders)
			versionIndex = column(versionHeaders)
			availableIndex = column(availableHeaders)
			stateIndex = column(stateHeaders)
			publisherIndex := column([]string{"publisher"})
			markers = markers[:0]
			for i := range header {
				if i != nameIndex && i != publisherIndex {
					markers = append(markers, i)
				}
			}
			continue
		}

		if header == nil || nameIndex < 0 {
			continue
		}
		var previous []string
		if len(rows) > 0 {
			previous = rows[len(rows)-1]
		}
		isContinuation := false
		if len(markers) > 0 {
			isContinuation = true
			for _, marker := range markers {
				if cell(cells, marker) != "" {
					isContinuation = false
					break
				}
			}
		} else {
			isContinuation = cell(cells, nameIndex) == ""
		}
		if previous != nil && isContinuation {
			continuations++
			for i := 0; i < len(header); i++ {
				value := ""
				if i < len(cells) {
					value = cells[i]
				}
				if value == "" {
					continue
				}
				if i < len(previous) && previous[i] != "" {
					previous[i] = previous[i] + " " + value
				} else if i < len(previous) {
					previous[i] = value
				}
			}
			continue
		}
		rows = append(rows, append([]string(nil), cells...))
	}
	emit()
	record()
	return items
}

func clean(output string) string {
	return strings.TrimSpace(crlfRE.ReplaceAllString(StripAnsi(output), "\n"))
}

func LooksFailed(text string) bool {
	return failedRE.MatchString(text)
}

func LooksSucceeded(text string) bool {
	return succeededRE.MatchString(text)
}

func envMs(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
		return fallback
	}
	return int(math.Round(value))
}

func isSpawnFailure(err error) bool {
	if err == nil {
		return false
	}
	return spawnFailureRE.MatchString(err.Error())
}

func sleepCtx(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			return nil
		}
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (s *Source) runProbe(parent context.Context, key, phase string) (proc.Result, error) {
	retryMs := envMs("UPDATER_STORE_PROBE_RETRY_MS", spawnRetryDefault)
	timeout := time.Duration(envMs("UPDATER_STORE_PROBE_TIMEOUT_MS", 60_000)) * time.Millisecond
	for attempt := 1; ; attempt++ {
		ctx, cancel := context.WithTimeout(parent, timeout)
		res, err := s.runner(ctx, []string{s.store, "update", key}, proc.Options{Src: "store", Item: key})
		expired := ctx.Err() != nil
		cancel()
		if err == nil {
			return res, nil
		}
		retryable := isSpawnFailure(err) && attempt < spawnAttempts && !expired && parent.Err() == nil
		if !retryable {
			return proc.Result{}, err
		}
		log.Log("store.probe.retry", log.Fields{
			"src":     "store",
			"key":     key,
			"phase":   phase,
			"attempt": attempt,
			"retryMs": retryMs,
			"error":   err,
		}, log.Warn)
		if sleepErr := sleepCtx(parent, time.Duration(retryMs)*time.Millisecond); sleepErr != nil {
			return proc.Result{}, err
		}
	}
}

func (s *Source) probePending(ctx context.Context, key, phase string) *bool {
	res, err := s.runProbe(ctx, key, phase)
	if err != nil {
		log.Log("store.probe.error", log.Fields{"src": "store", "key": key, "phase": phase, "error": err}, log.Warn)
		return nil
	}
	output := clean(res.Stdout + "\n" + res.Stderr)
	applied := updateAppliedRE.MatchString(output)
	pending := updatePendingRE.MatchString(output)
	match := "unreadable"
	if applied {
		match = "applied"
	} else if pending {
		match = "pending"
	}
	event := "store.probe"
	if phase == "verify" {
		event = "store.verify"
	}
	level := log.Warn
	if applied || (phase == "verify" && pending) {
		level = log.Info
	} else if pending {
		level = log.Debug
	}
	log.Log(event, log.Fields{
		"src":   "store",
		"key":   key,
		"code":  res.Code,
		"match": match,
		"tail":  log.TailOf(output, 300),
	}, level)
	if applied {
		value := false
		return &value
	}
	if pending {
		value := true
		return &value
	}
	return nil
}

func (s *Source) pendingByFilter(ctx context.Context, key string) *bool {
	probeCtx, cancel := context.WithTimeout(ctx, time.Duration(envMs("UPDATER_STORE_PROBE_TIMEOUT_MS", 60_000))*time.Millisecond)
	defer cancel()
	res, err := s.runner(probeCtx, []string{s.store, "updates", "--filter", key}, proc.Options{Src: "store", Item: key})
	if err != nil {
		log.Log("store.managed.error", log.Fields{"src": "store", "key": key, "error": err}, log.Warn)
		return nil
	}
	output := clean(res.Stdout + "\n" + res.Stderr)
	if noUpdatesRE.MatchString(output) {
		value := false
		return &value
	}
	if len(ParseStoreUpdates(output, nil)) > 0 {
		value := true
		return &value
	}
	if res.Code != 0 || LooksFailed(output) {
		return nil
	}
	value := false
	return &value
}

func (s *Source) installedVersion(ctx context.Context, key string) (string, bool) {
	probeCtx, cancel := context.WithTimeout(ctx, time.Duration(envMs("UPDATER_STORE_PROBE_TIMEOUT_MS", 60_000))*time.Millisecond)
	defer cancel()
	res, err := s.runner(probeCtx, []string{s.store, "installed", "--filter", key}, proc.Options{Src: "store", Item: key})
	if err != nil {
		log.Log("store.installed.error", log.Fields{"src": "store", "key": key, "error": err}, log.Warn)
		return "", false
	}
	output := clean(res.Stdout + "\n" + res.Stderr)
	rows := ParseStoreUpdates(output, nil)
	exact := make([]types.UpgradeItem, 0)
	for _, row := range rows {
		if strings.EqualFold(row.Name, key) {
			exact = append(exact, row)
		}
	}
	var chosen *types.UpgradeItem
	if len(exact) == 1 {
		chosen = &exact[0]
	} else if len(rows) == 1 {
		chosen = &rows[0]
	}
	version := ""
	if chosen != nil {
		version = chosen.Current
	}
	fields := log.Fields{
		"src":     "store",
		"key":     key,
		"code":    res.Code,
		"rows":    len(rows),
		"version": nil,
	}
	if version != "" {
		fields["version"] = version
	} else {
		fields["tail"] = log.TailOf(output, 300)
	}
	level := log.Debug
	if version != "" {
		level = log.Info
	} else if len(rows) > 0 {
		level = log.Warn
	}
	log.Log("store.installed", fields, level)
	if version != "" && version != "installed" {
		return version, true
	}
	return "", false
}

func (s *Source) withInstalledVersion(ctx context.Context, key string, result types.UpgradeResult) types.UpgradeResult {
	if !result.OK {
		return result
	}
	version, ok := s.installedVersion(ctx, key)
	if !ok || version == result.Item.Current {
		return result
	}
	log.Log("store.version", log.Fields{
		"src":  "store",
		"item": result.Item.ID,
		"key":  key,
		"from": result.Item.Current,
		"to":   version,
	}, log.Info)
	refined := result
	refined.Item.Latest = version
	return refined
}

func (s *Source) applyStoreManaged(ctx context.Context, key string) (bool, string, error) {
	startedAt := time.Now()
	limitMs := envMs("UPDATER_STORE_MANAGED_TIMEOUT_MS", managedLimitDefault)
	everyMs := envMs("UPDATER_STORE_MANAGED_POLL_MS", managedPollDefault)

	start, err := s.runner(ctx, []string{s.store, "updates", "--filter", key, "--apply"}, proc.Options{Src: "store", Item: key})
	if err != nil {
		return false, "", err
	}
	startOutput := clean(start.Stdout + "\n" + start.Stderr)
	log.Log("store.managed.start", log.Fields{
		"src":  "store",
		"key":  key,
		"code": start.Code,
		"tail": log.TailOf(startOutput, 400),
	}, log.Info)

	for {
		pending := s.pendingByFilter(ctx, key)
		if pending != nil && !*pending {
			return true, startOutput, nil
		}
		if time.Since(startedAt) >= time.Duration(limitMs)*time.Millisecond {
			return false, startOutput, nil
		}
		if err := sleepCtx(ctx, time.Duration(everyMs)*time.Millisecond); err != nil {
			return false, startOutput, err
		}
	}
}

type applyOutcome struct {
	how       string
	result    proc.Result
	elapsedMs int64
	limitMs   int
	err       error
}

func (s *Source) applyWithChecks(ctx context.Context, key string) applyOutcome {
	startedAt := time.Now()
	childCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	resultCh := make(chan proc.Result, 1)
	errCh := make(chan error, 1)
	go func() {
		res, err := s.runner(childCtx, []string{s.store, "update", key, "--apply"}, proc.Options{Src: "store", Item: key})
		if err != nil {
			errCh <- err
			return
		}
		resultCh <- res
	}()

	limitMs := envMs("UPDATER_STORE_TIMEOUT_MS", applyLimitDefault)
	everyMs := envMs("UPDATER_STORE_PROBE_EVERY_MS", watchEveryDefault)
	deadline := time.Now().Add(time.Duration(limitMs) * time.Millisecond)
	nextAt := time.Now().Add(time.Duration(envMs("UPDATER_STORE_PROBE_MS", watchFirstDefault)) * time.Millisecond)

	for {
		waitUntil := nextAt
		if deadline.Before(waitUntil) {
			waitUntil = deadline
		}
		wait := time.Until(waitUntil)
		if wait < 0 {
			wait = 0
		}
		timer := time.NewTimer(wait)
		select {
		case res := <-resultCh:
			timer.Stop()
			return applyOutcome{how: "exit", result: res}
		case err := <-errCh:
			timer.Stop()
			return applyOutcome{how: "error", err: err}
		case <-ctx.Done():
			timer.Stop()
			return applyOutcome{how: "error", err: ctx.Err()}
		case <-timer.C:
		}

		if !time.Now().Before(deadline) {
			cancel()
			return applyOutcome{
				how:       "timeout",
				elapsedMs: time.Since(startedAt).Milliseconds(),
				limitMs:   limitMs,
			}
		}
		if pending := s.probePending(ctx, key, "watch"); pending != nil && !*pending {
			cancel()
			return applyOutcome{how: "applied"}
		}
		nextAt = time.Now().Add(time.Duration(everyMs) * time.Millisecond)
	}
}

func lastLines(text string, count int) string {
	lines := make([]string, 0)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > count {
		lines = lines[len(lines)-count:]
	}
	return strings.Join(lines, " ")
}

func (s *Source) List(ctx context.Context) ([]types.UpgradeItem, error) {
	res, err := s.runner(ctx, []string{s.store, "updates"}, proc.Options{Src: "store"})
	if err != nil {
		return nil, err
	}
	output := clean(res.Stdout + "\n" + res.Stderr)
	noUpdates := noUpdatesRE.MatchString(output)

	stats := &StoreParseStats{Columns: []string{}}
	items := []types.UpgradeItem{}
	if !noUpdates {
		items = ParseStoreUpdates(output, stats)
	}
	level := log.Warn
	if len(items) > 0 || noUpdates {
		level = log.Info
	}
	fields := log.Fields{
		"src":             "store",
		"code":            res.Code,
		"chars":           len([]rune(output)),
		"noUpdates":       noUpdates,
		"items":           len(items),
		"tables":          stats.Tables,
		"tableLines":      stats.TableLines,
		"rowLines":        stats.RowLines,
		"continuations":   stats.Continuations,
		"rows":            stats.Rows,
		"skippedUpToDate": stats.SkippedUpToDate,
		"columns":         stats.Columns,
	}
	if stats.HeaderRow != nil {
		fields["headerRow"] = *stats.HeaderRow
	} else {
		fields["headerRow"] = nil
	}
	log.Log("store.list", fields, level)

	if noUpdates {
		return []types.UpgradeItem{}, nil
	}
	if len(items) > 0 {
		return items, nil
	}
	if res.Code != 0 || LooksFailed(output) {
		snippet := lastLines(output, 3)
		message := snippet
		if message == "" {
			message = fmt.Sprintf("store updates exited with code %d", res.Code)
		}
		log.Log("store.list.error", log.Fields{
			"src":   "store",
			"code":  res.Code,
			"error": message,
			"tail":  log.TailOf(output, 2048),
		}, log.Error)
		return nil, errors.New(message)
	}
	return []types.UpgradeItem{}, nil
}

func (s *Source) Upgrade(ctx context.Context, item types.UpgradeItem, opts types.UpgradeOptions) (types.UpgradeResult, error) {
	key := item.Name
	if item.Meta != nil {
		if storeID, ok := item.Meta["storeId"].(string); ok && storeID != "" {
			key = storeID
		}
	}
	command := fmt.Sprintf(`store update "%s" --apply`, key)
	if opts.DryRun {
		return types.UpgradeResult{Item: item, OK: true, Command: command}, nil
	}

	outcome := s.applyWithChecks(ctx, key)
	switch outcome.how {
	case "applied":
		log.Log("store.verdict", log.Fields{
			"src":    "store",
			"item":   item.ID,
			"key":    key,
			"reason": "watch",
			"ok":     true,
		}, log.Info)
		return s.withInstalledVersion(ctx, key, types.UpgradeResult{
			Item:    item,
			OK:      true,
			Command: command,
			Output:  fmt.Sprintf("✓ verified: the check reports '%s' is already up to date — stopped the CLI, which was still showing progress", key),
		}), nil

	case "timeout":
		stillPending := s.probePending(ctx, key, "verify")
		ok := stillPending != nil && !*stillPending
		minutes := max(1, int(math.Round(float64(outcome.limitMs)/60_000)))
		var pendingValue any
		if stillPending != nil {
			pendingValue = *stillPending
		}
		level := log.Warn
		if ok {
			level = log.Info
		}
		log.Log("store.verdict", log.Fields{
			"src":       "store",
			"item":      item.ID,
			"key":       key,
			"reason":    "timeout",
			"elapsedMs": outcome.elapsedMs,
			"pending":   pendingValue,
			"ok":        ok,
		}, level)
		if ok {
			return s.withInstalledVersion(ctx, key, types.UpgradeResult{
				Item:    item,
				OK:      true,
				Command: command,
				Output:  fmt.Sprintf("✓ verified: the check reports '%s' is already up to date — the CLI was stopped after %d min without progress", key, minutes),
			}), nil
		}
		message := fmt.Sprintf("timed out after %d min without the CLI reporting completion", minutes)
		if stillPending != nil && *stillPending {
			message += " (the update is still pending)"
		}
		return types.UpgradeResult{Item: item, OK: false, Command: command, Error: message}, nil

	case "error":
		log.Log("store.verdict", log.Fields{
			"src":    "store",
			"item":   item.ID,
			"key":    key,
			"reason": "error",
			"ok":     false,
			"error":  outcome.err,
		}, log.Error)
		return types.UpgradeResult{}, outcome.err
	}

	res := outcome.result
	output := clean(res.Stdout + "\n" + res.Stderr)
	failed := LooksFailed(output)
	succeeded := LooksSucceeded(output)

	if failed && notAProductRE.MatchString(output) {
		managedOK, managedDetail, err := s.applyStoreManaged(ctx, key)
		if err != nil {
			return types.UpgradeResult{}, err
		}
		managedCommand := fmt.Sprintf(`store updates --filter "%s" --apply`, key)
		minutes := max(1, int(math.Round(float64(envMs("UPDATER_STORE_MANAGED_TIMEOUT_MS", managedLimitDefault))/60_000)))
		level := log.Warn
		if managedOK {
			level = log.Info
		}
		log.Log("store.verdict", log.Fields{
			"src":    "store",
			"item":   item.ID,
			"key":    key,
			"reason": "store-managed",
			"ok":     managedOK,
			"perApp": log.TailOf(output, 300),
			"tail":   log.TailOf(managedDetail, 400),
		}, level)
		if managedOK {
			text := fmt.Sprintf("'%s' is a store-managed component, which `store update <app>` cannot install (its update check fails).\n%s\n✓ verified: it is no longer listed by `store updates --filter \"%s\"`", key, managedDetail, key)
			return s.withInstalledVersion(ctx, key, types.UpgradeResult{
				Item:    item,
				OK:      true,
				Command: managedCommand,
				Output:  log.Clip(text, log.MaxFieldChars),
			}), nil
		}
		return types.UpgradeResult{
			Item:    item,
			OK:      false,
			Command: managedCommand,
			Error:   fmt.Sprintf("store-managed component: `store update <app>` cannot install it (update check fails), and it is still listed after %d min of `store updates --filter \"%s\" --apply`", minutes, key),
		}, nil
	}

	ambiguous := !failed && !succeeded && res.Code != 0
	var pending *bool
	if ambiguous {
		pending = s.probePending(ctx, key, "verify")
	}
	ok := !failed && (succeeded || res.Code == 0 || (pending != nil && !*pending))

	verdictFields := log.Fields{
		"src":       "store",
		"item":      item.ID,
		"key":       key,
		"reason":    "exit",
		"code":      res.Code,
		"failed":    failed,
		"succeeded": succeeded,
		"ambiguous": ambiguous,
		"ok":        ok,
		"chars":     len([]rune(output)),
	}
	if ambiguous {
		if pending != nil {
			verdictFields["pending"] = *pending
		} else {
			verdictFields["pending"] = nil
		}
	}
	if ok {
		verdictFields["tail"] = nil
	} else {
		verdictFields["tail"] = log.TailOf(output, 1024)
	}
	level := log.Warn
	if ok {
		level = log.Info
	}
	log.Log("store.verdict", verdictFields, level)

	detail := output
	if pending != nil && !*pending {
		if detail != "" {
			detail += "\n"
		}
		detail += "✓ verified: store update reports it is already up to date"
	}
	result := types.UpgradeResult{
		Item:    item,
		OK:      ok,
		Command: command,
		Output:  log.Clip(detail, log.MaxFieldChars),
	}
	if !ok {
		message := lastLines(detail, 2)
		if message == "" {
			message = fmt.Sprintf("exit code %d", res.Code)
		}
		result.Error = message
	}
	return s.withInstalledVersion(ctx, key, result), nil
}
