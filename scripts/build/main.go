package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"updater-charm/internal/version"
)

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "build: "+format+"\n", args...)
	os.Exit(1)
}

func run(dir string, name string, args ...string) {
	command := exec.Command(name, args...)
	command.Dir = dir
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		fail("%s %s: %v", name, strings.Join(args, " "), err)
	}
}

func components(windowsVersion string) [4]int {
	parts := strings.Split(windowsVersion, ".")
	var out [4]int
	for i := 0; i < 4 && i < len(parts); i++ {
		value, _ := strconv.Atoi(parts[i])
		out[i] = value
	}
	return out
}

func main() {
	root, err := os.Getwd()
	if err != nil {
		fail("getwd: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		fail("run from the repository root (go.mod not found)")
	}
	rawVersion, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		fail("read VERSION: %v", err)
	}
	versionText := strings.TrimSpace(string(rawVersion))
	if versionText == "" {
		fail("VERSION is empty")
	}
	windowsVersion := version.WindowsVersion(versionText)
	parts := components(windowsVersion)
	fileVersion := map[string]int{"Major": parts[0], "Minor": parts[1], "Patch": parts[2], "Build": parts[3]}
	iconPath := filepath.Join(root, "assets", "icon.ico")
	if _, err := os.Stat(iconPath); err != nil {
		fail("assets/icon.ico not found: %v", err)
	}

	info := map[string]any{
		"FixedFileInfo": map[string]any{
			"FileVersion":    fileVersion,
			"ProductVersion": fileVersion,
			"FileFlagsMask":  "3f",
			"FileFlags":      "00",
			"FileOS":         "040004",
			"FileType":       "01",
			"FileSubType":    "00",
		},
		"StringFileInfo": map[string]any{
			"Comments":         "",
			"CompanyName":      "Paul",
			"FileDescription":  "Flight-deck full-screen terminal updater (Go + Charm) for npm, winget, Microsoft Store, Windows Update and custom scripts",
			"FileVersion":      windowsVersion,
			"InternalName":     "updater-charm",
			"LegalCopyright":   "",
			"LegalTrademarks":  "",
			"OriginalFilename": "updater-charm.exe",
			"PrivateBuild":     "",
			"ProductName":      "updater-charm",
			"ProductVersion":   windowsVersion,
			"SpecialBuild":     "",
		},
		"VarFileInfo": map[string]any{
			"Translation": map[string]any{"LangID": "0409", "CharsetID": "04B0"},
		},
		"IconPath":     iconPath,
		"ManifestPath": "",
	}

	buildDir := filepath.Join(root, ".tmp", "build")
	if err := os.MkdirAll(buildDir, 0o755); err != nil {
		fail("mkdir .tmp/build: %v", err)
	}
	infoPath := filepath.Join(buildDir, "versioninfo.json")
	encoded, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		fail("marshal versioninfo: %v", err)
	}
	if err := os.WriteFile(infoPath, encoded, 0o644); err != nil {
		fail("write versioninfo.json: %v", err)
	}

	sysoPath := filepath.Join(root, "cmd", "updater-charm", "resource_windows_amd64.syso")
	fmt.Printf("Building dist/updater-charm.exe (version %s, file version %s)…\n", versionText, windowsVersion)
	run(root, "go", "tool", "goversioninfo", "-o", sysoPath, infoPath)
	run(root, "go", "build",
		"-trimpath",
		"-ldflags", fmt.Sprintf("-s -w -X updater-charm/internal/version.Version=%s", versionText),
		"-o", filepath.Join("dist", "updater-charm.exe"),
		"./cmd/updater-charm",
	)
	fmt.Println("✔ dist/updater-charm.exe")
}
