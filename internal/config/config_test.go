package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"updater-charm/internal/types"
)

func npmItem(name string) types.UpgradeItem {
	return types.UpgradeItem{ID: "npm:" + name, Source: "npm", Name: name, Current: "1.0.0", Latest: "2.0.0"}
}

func wingetItem(id string) types.UpgradeItem {
	return types.UpgradeItem{ID: "winget:" + id, Source: "winget", Name: id, Current: "1.0.0", Latest: "2.0.0"}
}

func TestMatchesRulePatterns(t *testing.T) {
	cases := []struct {
		rule string
		item types.UpgradeItem
		want bool
	}{
		{"npm:@types/*", npmItem("@types/node"), true},
		{"npm:@types/*", wingetItem("@types/node"), false},
		{"@types/*", npmItem("@types/node"), true},
		{"@opencode/cli", npmItem("@opencode/cli"), true},
		{"@opencode/cli", npmItem("@opencode/other"), false},
		{"npm", npmItem("@types/node"), true},
		{"npm", wingetItem("Ubisoft.Connect"), false},
		{"npm:*", npmItem("@types/node"), true},
		{"npm:*", wingetItem("Ubisoft.Connect"), false},
		{"winget:ubisoft.connect", wingetItem("Ubisoft.Connect"), true},
		{"npm:foo?ar", npmItem("foobar"), true},
		{"winget:Nadeo.ManiaPlanet", types.UpgradeItem{ID: "winget:Nadeo.ManiaPlanet", Source: "winget", Name: "ManiaPlanet"}, true},
		{"Nadeo.ManiaPlanet", types.UpgradeItem{ID: "winget:Nadeo.ManiaPlanet", Source: "winget", Name: "ManiaPlanet"}, true},
		{"winget:blizzard.battlenet", types.UpgradeItem{ID: "winget:Blizzard.BattleNet", Source: "winget", Name: "Battle.net"}, true},
		{"winget:Other.Id", types.UpgradeItem{ID: "winget:Nadeo.ManiaPlanet", Source: "winget", Name: "ManiaPlanet"}, false},
		{"npm:", npmItem("anything"), true},
		{"npm:", wingetItem("Ubuntu"), false},
		{"", npmItem("anything"), false},
	}
	for _, tc := range cases {
		if got := MatchesRule(tc.rule, tc.item); got != tc.want {
			t.Errorf("MatchesRule(%q, %+v) = %v, want %v", tc.rule, tc.item, got, tc.want)
		}
	}
}

func TestApplyConfigIgnoreWinsOverPin(t *testing.T) {
	items := []types.UpgradeItem{
		npmItem("keep-me"),
		npmItem("ignore-me"),
		npmItem("pin-me"),
		npmItem("both"),
	}
	applied := ApplyConfig(items, UpdaterConfig{
		Ignore: []string{"npm:ignore-me", "npm:both"},
		Pin:    []string{"npm:pin-me", "npm:both"},
	})
	if applied.Ignored != 2 || applied.Pinned != 1 {
		t.Fatalf("ignored=%d pinned=%d", applied.Ignored, applied.Pinned)
	}
	names := make([]string, 0, len(applied.Kept))
	for _, item := range applied.Kept {
		names = append(names, item.Name)
	}
	if strings.Join(names, ",") != "keep-me,pin-me" {
		t.Fatalf("kept = %v", names)
	}
	if !applied.Kept[1].Pinned {
		t.Fatal("pin-me should be pinned")
	}
	if applied.Kept[0].Pinned {
		t.Fatal("keep-me should not be pinned")
	}
}

func writeTemp(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProjectOverridePerKey(t *testing.T) {
	dir := t.TempDir()
	user := writeTemp(t, dir, "user.json", `{"ignore":["npm:a"],"pin":["npm:b"]}`)
	project := writeTemp(t, dir, "project.json", `{"ignore":["npm:c"]}`)

	cfg := LoadConfigFiles(Paths{User: user, Project: project})
	if strings.Join(cfg.Ignore, ",") != "npm:c" {
		t.Fatalf("ignore = %v", cfg.Ignore)
	}
	if strings.Join(cfg.Pin, ",") != "npm:b" {
		t.Fatalf("pin = %v", cfg.Pin)
	}
	if strings.Join(cfg.Files, ",") != user+","+project {
		t.Fatalf("files = %v", cfg.Files)
	}
	if len(cfg.Errors) != 0 {
		t.Fatalf("errors = %v", cfg.Errors)
	}
}

func TestMissingFilesAreFine(t *testing.T) {
	dir := t.TempDir()
	user := filepath.Join(dir, "nope.json")
	project := filepath.Join(dir, "also-nope.json")
	cfg := LoadConfigFiles(Paths{User: user, Project: project})
	if len(cfg.Ignore) != 0 || len(cfg.Pin) != 0 || len(cfg.Files) != 0 || len(cfg.Errors) != 0 {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.UserPath != user || cfg.ProjectPath != "" {
		t.Fatalf("paths: user=%q project=%q", cfg.UserPath, cfg.ProjectPath)
	}
}

func TestScriptsParsedAndResolved(t *testing.T) {
	dir := t.TempDir()
	content := `{"scripts":[
		{"name":"update-all","path":"scripts\\update-all.cmd","args":["--yes"]},
		{"path":"C:\\absolute\\tool.exe"},
		"scripts\\plain.ps1",
		{"name":"py","path":"scripts\\update.py","interpreter":"C:\\Python\\python.exe"},
		{"name":"no-path"}
	]}`
	user := writeTemp(t, dir, "config.json", content)
	cfg := LoadConfigFiles(Paths{User: user, Project: filepath.Join(dir, "x.json")})
	if len(cfg.Scripts) != 4 {
		t.Fatalf("got %d scripts: %+v", len(cfg.Scripts), cfg.Scripts)
	}
	first := cfg.Scripts[0]
	wantPath := filepath.Join(dir, "scripts", "update-all.cmd")
	if first.Name != "update-all" || first.Path != wantPath || first.Cwd != filepath.Join(dir, "scripts") || first.Target != wantPath || strings.Join(first.Args, ",") != "--yes" || first.Interpreter != "" {
		t.Fatalf("first script: %+v", first)
	}
	second := cfg.Scripts[1]
	if second.Name != "tool.exe" || second.Path != `C:\absolute\tool.exe` || second.Cwd != `C:\absolute` || second.Target != `C:\absolute\tool.exe` || len(second.Args) != 0 {
		t.Fatalf("second script: %+v", second)
	}
	if cfg.Scripts[2].Name != "plain.ps1" {
		t.Fatalf("third name: %q", cfg.Scripts[2].Name)
	}
	fourth := cfg.Scripts[3]
	if fourth.Interpreter != `C:\Python\python.exe` || fourth.Target != `C:\Python\python.exe` || fourth.Path != filepath.Join(dir, "scripts", "update.py") {
		t.Fatalf("fourth script: %+v", fourth)
	}
}

func TestMissingScriptsKey(t *testing.T) {
	dir := t.TempDir()
	user := writeTemp(t, dir, "config.json", `{"ignore":[],"pin":[]}`)
	cfg := LoadConfigFiles(Paths{User: user, Project: filepath.Join(dir, "x.json")})
	if len(cfg.Scripts) != 0 {
		t.Fatalf("expected no scripts, got %d", len(cfg.Scripts))
	}
}

func TestUserScriptsResolveAgainstUserFile(t *testing.T) {
	dir := t.TempDir()
	user := writeTemp(t, dir, "user.json", `{"scripts":[{"path":"scripts\\mine.ps1"}]}`)
	project := writeTemp(t, dir, "project.json", `{"ignore":["npm:a"]}`)
	cfg := LoadConfigFiles(Paths{User: user, Project: project})
	if len(cfg.Scripts) != 1 {
		t.Fatalf("got %d scripts", len(cfg.Scripts))
	}
	if cfg.Scripts[0].Path != filepath.Join(dir, "scripts", "mine.ps1") {
		t.Fatalf("path = %q", cfg.Scripts[0].Path)
	}
}

func TestInvalidJSONIsReported(t *testing.T) {
	dir := t.TempDir()
	user := writeTemp(t, dir, "broken.json", "{ not valid json")
	cfg := LoadConfigFiles(Paths{User: user, Project: filepath.Join(dir, "none.json")})
	if len(cfg.Errors) != 1 || !strings.Contains(cfg.Errors[0], "broken.json") {
		t.Fatalf("errors = %v", cfg.Errors)
	}
	if len(cfg.Ignore) != 0 {
		t.Fatalf("ignore = %v", cfg.Ignore)
	}
}

func TestLoadConfigCreatesDefaultUserFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	cfg := LoadConfig(home)
	wantUser := filepath.Join(home, ".config", "updater", "config.json")
	if cfg.UserPath != wantUser {
		t.Fatalf("user path = %q", cfg.UserPath)
	}
	raw, err := os.ReadFile(wantUser)
	if err != nil {
		t.Fatalf("user config was not created: %v", err)
	}
	if string(raw) != DefaultConfigText() {
		t.Fatalf("default text mismatch:\n%s", raw)
	}
}
