package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"updater-charm/internal/log"
	"updater-charm/internal/types"
)

type CustomScript struct {
	Name        string
	Path        string
	Interpreter string
	Args        []string
	Cwd         string
}

type UpdaterConfig struct {
	Ignore  []string
	Pin     []string
	Scripts []CustomScript
}

type ResolvedScript struct {
	Name        string   `json:"name"`
	Path        string   `json:"path"`
	Cwd         string   `json:"cwd"`
	Args        []string `json:"args"`
	Interpreter string   `json:"interpreter,omitempty"`
	Target      string   `json:"target"`
}

type LoadedConfig struct {
	Ignore      []string
	Pin         []string
	Scripts     []ResolvedScript
	Files       []string
	Errors      []string
	UserPath    string
	ProjectPath string
}

type Paths struct {
	User    string
	Project string
}

type partialConfig struct {
	Ignore  *[]string
	Pin     *[]string
	Scripts *[]CustomScript
}

type ConfigApplication struct {
	Kept    []types.UpgradeItem
	Ignored int
	Pinned  int
}

func ConfigPaths(cwd string) Paths {
	home := os.Getenv("USERPROFILE")
	if home == "" {
		home = os.Getenv("HOME")
	}
	var user string
	if home != "" {
		user = filepath.Join(home, ".config", "updater", "config.json")
	} else {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			appData = "."
		}
		user = filepath.Join(appData, "updater", "config.json")
	}
	return Paths{User: user, Project: filepath.Join(cwd, "updater.config.json")}
}

func DefaultConfigText() string {
	return "{\n  \"ignore\": [],\n  \"pin\": [],\n  \"scripts\": []\n}\n"
}

func asStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func asScripts(value any) []CustomScript {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]CustomScript, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			if strings.TrimSpace(text) != "" {
				out = append(out, CustomScript{Path: text})
			}
			continue
		}
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		path, _ := record["path"].(string)
		if strings.TrimSpace(path) == "" {
			continue
		}
		script := CustomScript{Path: path}
		if name, ok := record["name"].(string); ok && strings.TrimSpace(name) != "" {
			script.Name = name
		}
		if cwd, ok := record["cwd"].(string); ok && strings.TrimSpace(cwd) != "" {
			script.Cwd = cwd
		}
		if interpreter, ok := record["interpreter"].(string); ok && strings.TrimSpace(interpreter) != "" {
			script.Interpreter = interpreter
		}
		if args, ok := record["args"].([]any); ok {
			_ = args
			script.Args = asStringArray(args)
		}
		out = append(out, script)
	}
	return out
}

func isAbsolutePath(value string) bool {
	if len(value) >= 3 && ((value[0] >= 'a' && value[0] <= 'z') || (value[0] >= 'A' && value[0] <= 'Z')) && value[1] == ':' && (value[2] == '\\' || value[2] == '/') {
		return true
	}
	return strings.HasPrefix(value, `\\`) || strings.HasPrefix(value, "/")
}

func joinPath(base, rel string) string {
	if isAbsolutePath(rel) {
		return rel
	}
	return filepath.Join(base, rel)
}

func ResolveScript(script CustomScript, configDir string) ResolvedScript {
	absPath := joinPath(configDir, script.Path)
	cwd := filepath.Dir(absPath)
	if script.Cwd != "" {
		cwd = joinPath(configDir, script.Cwd)
	}
	name := script.Name
	if name == "" {
		name = filepath.Base(absPath)
	}
	interpreter := ""
	if script.Interpreter != "" {
		interpreter = joinPath(configDir, script.Interpreter)
	}
	target := absPath
	if interpreter != "" {
		target = interpreter
	}
	args := make([]string, 0, len(script.Args))
	args = append(args, script.Args...)
	return ResolvedScript{
		Name:        name,
		Path:        absPath,
		Cwd:         cwd,
		Args:        args,
		Interpreter: interpreter,
		Target:      target,
	}
}

func readConfigFile(path string) (*partialConfig, string) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, ""
		}
		return nil, fmt.Sprintf("%s: %v", path, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Sprintf("%s: %v", path, err)
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Sprintf("%s: %v", path, err)
	}
	record, ok := parsed.(map[string]any)
	if !ok {
		return nil, fmt.Sprintf("%s: expected a JSON object", path)
	}
	config := &partialConfig{}
	if value, ok := record["ignore"]; ok {
		items := asStringArray(value)
		config.Ignore = &items
	}
	if value, ok := record["pin"]; ok {
		items := asStringArray(value)
		config.Pin = &items
	}
	if value, ok := record["scripts"]; ok {
		scripts := asScripts(value)
		config.Scripts = &scripts
	}
	return config, ""
}

func LoadConfigFiles(paths Paths) LoadedConfig {
	userRead, userErr := readConfigFile(paths.User)
	projectRead, projectErr := readConfigFile(paths.Project)

	files := make([]string, 0, 2)
	errors := make([]string, 0, 2)
	if userRead != nil {
		files = append(files, paths.User)
	}
	if projectRead != nil {
		files = append(files, paths.Project)
	}
	if userErr != "" {
		errors = append(errors, userErr)
	}
	if projectErr != "" {
		errors = append(errors, projectErr)
	}

	var rawScripts []CustomScript
	scriptsDir := filepath.Dir(paths.User)
	if projectRead != nil && projectRead.Scripts != nil {
		rawScripts = *projectRead.Scripts
		scriptsDir = filepath.Dir(paths.Project)
	} else if userRead != nil && userRead.Scripts != nil {
		rawScripts = *userRead.Scripts
		scriptsDir = filepath.Dir(paths.User)
	}
	scripts := make([]ResolvedScript, 0, len(rawScripts))
	for _, script := range rawScripts {
		scripts = append(scripts, ResolveScript(script, scriptsDir))
	}

	var ignore []string
	if projectRead != nil && projectRead.Ignore != nil {
		ignore = *projectRead.Ignore
	} else if userRead != nil && userRead.Ignore != nil {
		ignore = *userRead.Ignore
	}
	var pin []string
	if projectRead != nil && projectRead.Pin != nil {
		pin = *projectRead.Pin
	} else if userRead != nil && userRead.Pin != nil {
		pin = *userRead.Pin
	}
	if ignore == nil {
		ignore = []string{}
	}
	if pin == nil {
		pin = []string{}
	}

	projectPath := ""
	if projectRead != nil {
		projectPath = paths.Project
	}
	loaded := LoadedConfig{
		Ignore:      ignore,
		Pin:         pin,
		Scripts:     scripts,
		Files:       files,
		Errors:      errors,
		UserPath:    paths.User,
		ProjectPath: projectPath,
	}

	logScripts := make([]map[string]any, 0, len(scripts))
	for _, script := range scripts {
		var interpreter any
		if script.Interpreter != "" {
			interpreter = script.Interpreter
		}
		logScripts = append(logScripts, map[string]any{
			"name":        script.Name,
			"path":        script.Path,
			"cwd":         script.Cwd,
			"interpreter": interpreter,
			"args":        script.Args,
		})
	}
	level := log.Info
	if len(errors) > 0 {
		level = log.Warn
	}
	log.Log("config.load", log.Fields{
		"user":    paths.User,
		"project": paths.Project,
		"files":   files,
		"errors":  errors,
		"ignore":  ignore,
		"pin":     pin,
		"scripts": logScripts,
	}, level)
	return loaded
}

func LoadConfig(cwd string) LoadedConfig {
	paths := ConfigPaths(cwd)
	if _, err := os.Stat(paths.User); err != nil && os.IsNotExist(err) {
		if mkErr := os.MkdirAll(filepath.Dir(paths.User), 0o755); mkErr == nil {
			_ = os.WriteFile(paths.User, []byte(DefaultConfigText()), 0o644)
		}
	}
	return LoadConfigFiles(paths)
}

var (
	regexCacheMu sync.Mutex
	regexCache   = make(map[string]*regexp.Regexp)
)

func GlobToRegExp(pattern string) *regexp.Regexp {
	regexCacheMu.Lock()
	if cached, ok := regexCache[pattern]; ok {
		regexCacheMu.Unlock()
		return cached
	}
	regexCacheMu.Unlock()

	var b strings.Builder
	b.WriteString("(?i)^")
	for _, r := range pattern {
		switch r {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(r)))
		}
	}
	b.WriteString("$")
	regex := regexp.MustCompile(b.String())
	regexCacheMu.Lock()
	regexCache[pattern] = regex
	regexCacheMu.Unlock()
	return regex
}

func MatchesRule(entry string, item types.UpgradeItem) bool {
	colon := strings.Index(entry, ":")
	hasSource := colon != -1
	sourcePattern := ""
	namePattern := entry
	if hasSource {
		sourcePattern = entry[:colon]
		namePattern = entry[colon+1:]
	}
	if hasSource && !GlobToRegExp(sourcePattern).MatchString(item.Source) {
		return false
	}
	if hasSource && namePattern == "" {
		return true
	}
	bareID := item.ID
	prefix := item.Source + ":"
	if strings.HasPrefix(bareID, prefix) {
		bareID = bareID[len(prefix):]
	}
	regex := GlobToRegExp(namePattern)
	if regex.MatchString(item.Name) || regex.MatchString(item.ID) || regex.MatchString(bareID) {
		return true
	}
	return !hasSource && regex.MatchString(item.Source)
}

func ApplyConfig(items []types.UpgradeItem, cfg UpdaterConfig) ConfigApplication {
	kept := make([]types.UpgradeItem, 0, len(items))
	ignored := 0
	pinned := 0
	for _, item := range items {
		skip := false
		for _, rule := range cfg.Ignore {
			if MatchesRule(rule, item) {
				skip = true
				break
			}
		}
		if skip {
			ignored++
			continue
		}
		matchedPin := false
		for _, rule := range cfg.Pin {
			if MatchesRule(rule, item) {
				matchedPin = true
				break
			}
		}
		if matchedPin {
			pinned++
			item.Pinned = true
			kept = append(kept, item)
			continue
		}
		kept = append(kept, item)
	}
	return ConfigApplication{Kept: kept, Ignored: ignored, Pinned: pinned}
}
