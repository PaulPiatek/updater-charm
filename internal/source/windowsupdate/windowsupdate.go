package windowsupdate

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"updater-charm/internal/log"
	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

//go:embed scripts/list.ps1 scripts/install.ps1
var scripts embed.FS

type Runner func(ctx context.Context, cmd []string, options proc.Options) (proc.Result, error)

type Source struct {
	runner     Runner
	powershell string
	present    bool
}

func New() *Source {
	powershell := "powershell.exe"
	present := false
	if located, err := exec.LookPath("pwsh"); err == nil {
		powershell = located
		present = true
	} else if located, err := exec.LookPath("powershell"); err == nil {
		powershell = located
		present = true
	}
	return NewWithRunner(proc.Run, powershell, present)
}

func NewWithRunner(runner Runner, powershell string, present bool) *Source {
	return &Source{runner: runner, powershell: powershell, present: present}
}

func (s *Source) ID() string { return "windows-update" }

func (s *Source) Title() string { return "Windows Update" }

func (s *Source) Available(context.Context) (bool, error) {
	if runtime.GOOS != "windows" || !s.present {
		return false, nil
	}
	return true, nil
}

func psLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func listScript() string {
	data, err := scripts.ReadFile("scripts/list.ps1")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(data), "\n")
}

func stripBOM(text string) string {
	return strings.TrimPrefix(text, "\uFEFF")
}

func FormatSize(sizeMB float64) string {
	if math.IsNaN(sizeMB) || math.IsInf(sizeMB, 0) || sizeMB <= 0 {
		return ""
	}
	if sizeMB >= 1024 {
		return fmt.Sprintf("%.1f GB", sizeMB/1024)
	}
	return fmt.Sprintf("%d MB", max(1, int(math.Round(sizeMB))))
}

func jsString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case []any:
		parts := make([]string, 0, len(v))
		for _, entry := range v {
			parts = append(parts, jsString(entry))
		}
		return strings.Join(parts, ",")
	default:
		return fmt.Sprint(v)
	}
}

func toNumber(value any) float64 {
	switch v := value.(type) {
	case nil:
		return 0
	case float64:
		return v
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0
		}
		if parsed, err := strconv.ParseFloat(trimmed, 64); err == nil {
			return parsed
		}
		return math.NaN()
	case bool:
		if v {
			return 1
		}
		return 0
	default:
		return math.NaN()
	}
}

func decodeJSONRecords(text string) []map[string]any {
	records := make([]map[string]any, 0)
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "{") && !strings.HasPrefix(line, "[") {
			continue
		}
		var parsed any
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			continue
		}
		switch value := parsed.(type) {
		case []any:
			for _, entry := range value {
				if record, ok := entry.(map[string]any); ok {
					records = append(records, record)
				}
			}
		case map[string]any:
			records = append(records, value)
		}
	}
	return records
}

func ParseWindowsUpdates(stdout string) []types.UpgradeItem {
	text := strings.TrimSpace(stripBOM(stdout))
	if text == "" {
		return []types.UpgradeItem{}
	}
	items := make([]types.UpgradeItem, 0)
	for _, record := range decodeJSONRecords(text) {
		updateID, _ := record["UpdateID"].(string)
		updateID = strings.TrimSpace(updateID)
		if updateID == "" {
			continue
		}
		rawKB := jsString(record["KB"])
		kb := make([]string, 0)
		for _, part := range strings.Split(rawKB, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				kb = append(kb, part)
			}
		}
		sizeMB := toNumber(record["SizeMB"])
		hintParts := make([]string, 0, len(kb)+1)
		for _, value := range kb {
			hintParts = append(hintParts, "KB"+value)
		}
		if size := FormatSize(sizeMB); size != "" {
			hintParts = append(hintParts, size)
		}
		title := ""
		if rawTitle, ok := record["Title"].(string); ok {
			title = strings.TrimSpace(rawTitle)
		}
		if title == "" {
			title = updateID
		}
		latest := "update"
		if len(kb) > 0 {
			latest = "KB" + kb[0]
		}
		meta := map[string]any{
			"updateId": updateID,
			"kb":       kb,
		}
		if severity, ok := record["Severity"]; ok && severity != nil {
			meta["severity"] = severity
		}
		if !math.IsNaN(sizeMB) && !math.IsInf(sizeMB, 0) {
			meta["sizeMB"] = sizeMB
		}
		items = append(items, types.UpgradeItem{
			ID:      "windows-update:" + updateID,
			Source:  "windows-update",
			Name:    title,
			Current: "not installed",
			Latest:  latest,
			Hint:    strings.Join(hintParts, " · "),
			Meta:    meta,
		})
	}
	return items
}

func ParseListMarker(stdout string) (int, bool) {
	for _, rawLine := range strings.Split(stripBOM(stdout), "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(rawLine, "\r"))
		if !strings.HasPrefix(line, "{") && !strings.HasPrefix(line, "[") {
			continue
		}
		var parsed any
		if err := json.Unmarshal([]byte(line), &parsed); err != nil {
			continue
		}
		candidates := make([]any, 0, 1)
		if list, ok := parsed.([]any); ok {
			candidates = append(candidates, list...)
		} else {
			candidates = append(candidates, parsed)
		}
		for _, candidate := range candidates {
			record, ok := candidate.(map[string]any)
			if !ok {
				continue
			}
			if record["__list"] != "windows-update" {
				continue
			}
			rawCount, exists := record["count"]
			if !exists {
				continue
			}
			count := toNumber(rawCount)
			if !math.IsNaN(count) && !math.IsInf(count, 0) {
				return int(count), true
			}
		}
	}
	return 0, false
}

type InstallRecord struct {
	UpdateID       string `json:"UpdateID"`
	Title          string `json:"Title"`
	ResultCode     int    `json:"ResultCode"`
	RebootRequired bool   `json:"RebootRequired"`
	HResult        int64  `json:"HResult"`
	Message        string `json:"Message"`
}

func ParseInstallResults(text string) []InstallRecord {
	clean := strings.TrimSpace(stripBOM(text))
	if clean == "" {
		return nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(clean), &parsed); err != nil {
		return nil
	}
	raw, err := json.Marshal(parsed)
	if err != nil {
		return nil
	}
	switch parsed.(type) {
	case []any:
		var records []InstallRecord
		if err := json.Unmarshal(raw, &records); err != nil {
			return nil
		}
		return records
	case map[string]any:
		var record InstallRecord
		if err := json.Unmarshal(raw, &record); err != nil {
			return nil
		}
		return []InstallRecord{record}
	default:
		return nil
	}
}

func BuildInstallScript(updateIDs []string, resultPath string) string {
	template, err := scripts.ReadFile("scripts/install.ps1")
	if err != nil {
		return ""
	}
	ids := make([]string, len(updateIDs))
	for i, id := range updateIDs {
		ids[i] = psLiteral(id)
	}
	script := strings.ReplaceAll(string(template), "{{IDS}}", strings.Join(ids, ", "))
	script = strings.ReplaceAll(script, "{{OUT}}", psLiteral(resultPath))
	return strings.TrimSuffix(script, "\n")
}

func describeBatch(items []types.UpgradeItem) string {
	labels := make([]string, 0, len(items))
	for _, item := range items {
		kb, _ := item.Meta["kb"].([]string)
		if len(kb) > 0 {
			parts := make([]string, len(kb))
			for i, value := range kb {
				parts[i] = "KB" + value
			}
			labels = append(labels, strings.Join(parts, " / "))
			continue
		}
		labels = append(labels, item.Latest)
	}
	return fmt.Sprintf("Install %d Windows update(s) (elevated): %s", len(items), strings.Join(labels, ", "))
}

func randomStamp() string {
	buf := make([]byte, 5)
	_, _ = rand.Read(buf)
	return fmt.Sprintf("%d-%s", time.Now().UnixMilli(), hex.EncodeToString(buf))
}

func (s *Source) List(ctx context.Context) ([]types.UpgradeItem, error) {
	res, err := s.runner(ctx, []string{
		s.powershell,
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy",
		"Bypass",
		"-Command",
		listScript(),
	}, proc.Options{Src: "windows-update"})
	if err != nil {
		return nil, err
	}
	if res.Code != 0 {
		message := strings.TrimSpace(res.Stderr)
		if message == "" {
			message = fmt.Sprintf("Windows Update search failed (exit %d)", res.Code)
		}
		return nil, fmt.Errorf("%s", message)
	}
	items := ParseWindowsUpdates(res.Stdout)
	count, hasCount := ParseListMarker(res.Stdout)
	var countValue any
	if hasCount {
		countValue = count
	}
	level := log.Warn
	if hasCount && count == len(items) {
		level = log.Info
	}
	log.Log("wu.list", log.Fields{
		"src":    "windows-update",
		"code":   res.Code,
		"chars":  len([]rune(res.Stdout)),
		"count":  countValue,
		"parsed": len(items),
	}, level)
	return items, nil
}

func (s *Source) Upgrade(ctx context.Context, item types.UpgradeItem, opts types.UpgradeOptions) (types.UpgradeResult, error) {
	results := s.runBatch(ctx, []types.UpgradeItem{item}, opts)
	if len(results) == 0 {
		return types.UpgradeResult{Item: item, OK: false, Command: describeBatch([]types.UpgradeItem{item}), Error: "no result"}, nil
	}
	return results[0], nil
}

func (s *Source) UpgradeBatch(ctx context.Context, items []types.UpgradeItem, opts types.UpgradeOptions) ([]types.UpgradeResult, error) {
	return s.runBatch(ctx, items, opts), nil
}

func (s *Source) failAll(items []types.UpgradeItem, command, message string) []types.UpgradeResult {
	results := make([]types.UpgradeResult, 0, len(items))
	for _, item := range items {
		results = append(results, types.UpgradeResult{Item: item, OK: false, Command: command, Error: message})
	}
	return results
}

func (s *Source) runBatch(ctx context.Context, items []types.UpgradeItem, opts types.UpgradeOptions) []types.UpgradeResult {
	command := describeBatch(items)
	if opts.DryRun {
		results := make([]types.UpgradeResult, 0, len(items))
		for _, item := range items {
			results = append(results, types.UpgradeResult{Item: item, OK: true, Command: command})
		}
		return results
	}

	stamp := randomStamp()
	scriptPath := filepath.Join(os.TempDir(), "updater-wu-"+stamp+".ps1")
	resultPath := filepath.Join(os.TempDir(), "updater-wu-"+stamp+".json")
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if id, ok := item.Meta["updateId"].(string); ok && id != "" {
			ids = append(ids, id)
		}
	}

	log.Log("wu.batch", log.Fields{
		"src":        "windows-update",
		"items":      len(items),
		"ids":        ids,
		"scriptPath": scriptPath,
		"resultPath": resultPath,
		"elevated":   true,
	}, log.Info)

	defer func() {
		_ = os.Remove(scriptPath)
		_ = os.Remove(resultPath)
	}()

	if err := os.WriteFile(scriptPath, []byte(BuildInstallScript(ids, resultPath)), 0o644); err != nil {
		log.Log("wu.error", log.Fields{"src": "windows-update", "error": err, "ids": ids}, log.Error)
		return s.failAll(items, command, err.Error())
	}

	launch := "$ErrorActionPreference = 'Stop'; " +
		"Start-Process -FilePath " + psLiteral(s.powershell) + " -Verb RunAs -Wait " +
		"-ArgumentList " + psLiteral(fmt.Sprintf(`-NoProfile -NonInteractive -ExecutionPolicy Bypass -File "%s"`, scriptPath))

	res, err := s.runner(ctx, []string{
		s.powershell,
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy",
		"Bypass",
		"-Command",
		launch,
	}, proc.Options{Src: "windows-update"})
	if err != nil {
		log.Log("wu.error", log.Fields{"src": "windows-update", "error": err, "ids": ids}, log.Error)
		return s.failAll(items, command, err.Error())
	}
	if res.Code != 0 {
		message := strings.TrimSpace(res.Stderr)
		if message == "" {
			message = fmt.Sprintf("elevation failed (exit code %d)", res.Code)
		}
		log.Log("wu.error", log.Fields{"src": "windows-update", "error": errors.New(message), "ids": ids}, log.Error)
		return s.failAll(items, command, message)
	}

	records := make([]InstallRecord, 0)
	found := false
	if data, err := os.ReadFile(resultPath); err == nil {
		found = true
		records = ParseInstallResults(string(data))
	}
	tailSource := res.Stdout
	if tailSource == "" {
		tailSource = res.Stderr
	}
	level := log.Warn
	if len(records) == len(ids) {
		level = log.Info
	}
	log.Log("wu.results", log.Fields{
		"src":             "windows-update",
		"code":            res.Code,
		"resultFileFound": found,
		"records":         len(records),
		"ids":             ids,
		"tail":            log.TailOf(tailSource, 512),
	}, level)

	results := make([]types.UpgradeResult, 0, len(items))
	for _, item := range items {
		updateID, _ := item.Meta["updateId"].(string)
		var matched *InstallRecord
		for i := range records {
			if records[i].UpdateID == updateID {
				matched = &records[i]
				break
			}
		}
		if matched == nil {
			results = append(results, types.UpgradeResult{
				Item:    item,
				OK:      false,
				Command: command,
				Error:   "No result returned (the update may no longer be applicable)",
			})
			continue
		}
		ok := matched.ResultCode == 2 || matched.ResultCode == 3
		result := types.UpgradeResult{
			Item:           item,
			OK:             ok,
			Command:        command,
			RebootRequired: matched.RebootRequired,
			Output:         matched.Message,
		}
		if !ok {
			if matched.Message != "" {
				result.Error = matched.Message
			} else {
				result.Error = fmt.Sprintf("install result code %d", matched.ResultCode)
			}
		}
		results = append(results, result)
	}
	return results
}
