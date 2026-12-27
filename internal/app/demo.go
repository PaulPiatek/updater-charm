package app

import (
	"fmt"
	"strings"

	"updater-charm/internal/state"
	"updater-charm/internal/types"
)

func demoSources() []sourceInfo {
	return []sourceInfo{
		{ID: "npm", Title: "Global npm packages", Desc: "npm outdated -g", Available: true},
		{ID: "winget", Title: "Windows Package Manager", Desc: "winget upgrade", Available: true},
		{ID: "store", Title: "Microsoft Store apps", Desc: "StoreCLI updates", Available: true},
		{ID: "windows-update", Title: "Windows Update", Desc: "pending updates", Available: true},
		{ID: "custom", Title: "Custom scripts", Desc: "configured scripts", Available: true},
	}
}

func demoItems() []types.UpgradeItem {
	return []types.UpgradeItem{
		{ID: "npm:opencode-ai", Source: "npm", Name: "opencode-ai", Current: "0.4.12", Latest: "0.5.0"},
		{ID: "npm:typescript", Source: "npm", Name: "typescript", Current: "5.6.2", Latest: "5.7.2", Pinned: true},
		{ID: "npm:pnpm", Source: "npm", Name: "pnpm", Current: "9.12.0", Latest: "9.15.1"},
		{ID: "npm:eslint", Source: "npm", Name: "eslint", Current: "9.13.0", Latest: "9.16.0"},
		{ID: "winget:Git.Git", Source: "winget", Name: "Git", Current: "2.47.0", Latest: "2.47.1"},
		{ID: "winget:Microsoft.PowerShell", Source: "winget", Name: "PowerShell", Current: "7.4.5", Latest: "7.4.6"},
		{ID: "winget:7zip.7zip", Source: "winget", Name: "7-Zip", Current: "24.08", Latest: "24.09"},
		{ID: "store:9NKSQGP7F2NH", Source: "store", Name: "Windows Terminal", Hint: "1.21.3231.0 → update"},
		{ID: "store:9WZDNCRFHVN5", Source: "store", Name: "WhatsApp", Hint: "2.2440.6.0 → update"},
		{ID: "windows-update:KB5041580", Source: "windows-update", Name: "KB5041580", Hint: "Cumulative update"},
		{ID: "windows-update:KB5041571", Source: "windows-update", Name: "KB5041571", Hint: ".NET Framework update"},
		{ID: "custom:msys-update", Source: "custom", Name: "msys-update", Current: "1.0.0", Latest: "1.1.0"},
		{ID: "custom:legacy-sync", Source: "custom", Name: "legacy-sync", Hint: "missing executable", Disabled: true},
	}
}

func demoCounts(sources []sourceInfo, items []types.UpgradeItem) map[string]int {
	counts := make(map[string]int, len(sources))
	for _, item := range items {
		counts[item.Source]++
	}
	return counts
}

func demoCommand(item types.UpgradeItem) string {
	switch item.Source {
	case "npm":
		return fmt.Sprintf("npm install -g %s@latest", item.Name)
	case "winget":
		id := strings.TrimPrefix(item.ID, "winget:")
		return fmt.Sprintf("winget upgrade --id %s --silent --accept-package-agreements", id)
	case "store":
		key := strings.TrimPrefix(item.ID, "store:")
		return fmt.Sprintf("store update %s --apply", key)
	case "windows-update":
		return fmt.Sprintf("wu-batch.ps1 -Install %s", strings.TrimPrefix(item.ID, "windows-update:"))
	case "custom":
		return fmt.Sprintf("%s --non-interactive", item.Name)
	default:
		return item.Name
	}
}

func demoFails(item types.UpgradeItem) bool {
	return item.ID == "winget:7zip.7zip"
}

func demoFailureText(item types.UpgradeItem) string {
	if demoFails(item) {
		return "exit code 1: No applicable update found"
	}
	return "failed"
}

func demoReboot(item types.UpgradeItem) bool {
	return item.ID == "windows-update:KB5041580"
}

func demoTranscript(item types.UpgradeItem) []logLine {
	switch item.Source {
	case "npm":
		return []logLine{
			{kind: logOut, text: fmt.Sprintf("  resolving %s@latest", item.Name)},
			{kind: logOK, text: fmt.Sprintf("  ✓ changed 1 package in 1.8s — %s", state.VersionLabel(item))},
		}
	case "winget":
		if demoFails(item) {
			return []logLine{
				{kind: logOut, text: fmt.Sprintf("  Found %s [%s] Version %s", item.Name, strings.TrimPrefix(item.ID, "winget:"), item.Latest)},
				{kind: logErr, text: "  ✖ exit code 1: No applicable update found"},
			}
		}
		return []logLine{
			{kind: logOut, text: fmt.Sprintf("  Found %s [%s] Version %s", item.Name, strings.TrimPrefix(item.ID, "winget:"), item.Latest)},
			{kind: logOK, text: fmt.Sprintf("  ✓ successfully installed — %s", state.VersionLabel(item))},
		}
	case "store":
		return []logLine{
			{kind: logOut, text: "  checking update status…"},
			{kind: logOK, text: "  ✓ update applied"},
		}
	case "windows-update":
		lines := []logLine{{kind: logOut, text: "  starting elevated Windows Update batch…"}}
		if demoReboot(item) {
			lines = append(lines, logLine{kind: logOK, text: "  ✓ installed — restart required"})
		} else {
			lines = append(lines, logLine{kind: logOK, text: "  ✓ installed"})
		}
		return lines
	case "custom":
		return []logLine{
			{kind: logOut, text: fmt.Sprintf("  running %s", item.Name)},
			{kind: logOK, text: fmt.Sprintf("  ✓ [updater] updated %s -> %s", item.Current, item.Latest)},
		}
	default:
		return nil
	}
}
