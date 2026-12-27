package marker

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"updater-charm/internal/types"
)

const (
	KindUpdated = "updated"
	KindCurrent = "current"
	KindError   = "error"
)

type ScriptReport struct {
	Kind    string
	From    string
	To      string
	Version string
	Message string
}

type ParseResult struct {
	SawMarker bool
	Report    *ScriptReport
	Error     string
}

const markerPrefix = "[updater]"
const maxErrorChars = 300

var (
	markerRE = regexp.MustCompile(`(?i)\[updater\]`)
	ansiRE   = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|[@-_])")
)

func Parse(output string) ParseResult {
	stripped := ansiRE.ReplaceAllString(output, "")
	positions := markerRE.FindAllStringIndex(stripped, -1)
	if len(positions) == 0 {
		return ParseResult{SawMarker: false}
	}
	last := positions[len(positions)-1]
	rest := strings.TrimLeftFunc(stripped[last[1]:], unicode.IsSpace)
	if rest == "" {
		return ParseResult{SawMarker: true, Error: "empty marker"}
	}

	keyword := leadingKeyword(rest)
	if keyword == "" {
		return ParseResult{SawMarker: true, Error: "expected updated/current/error keyword"}
	}
	remainder := strings.TrimSpace(rest[len(keyword):])

	switch keyword {
	case "error":
		message := collapseSpaces(remainder)
		runes := []rune(message)
		if len(runes) > maxErrorChars {
			message = string(runes[:maxErrorChars])
		}
		message = strings.TrimSpace(message)
		return ParseResult{SawMarker: true, Report: &ScriptReport{Kind: KindError, Message: message}}

	case "current":
		version := firstToken(remainder)
		return ParseResult{SawMarker: true, Report: &ScriptReport{Kind: KindCurrent, Version: version}}
	}

	if remainder == "" {
		return ParseResult{SawMarker: true, Report: &ScriptReport{Kind: KindUpdated}}
	}
	if from, to, ok := parseArrow(remainder); ok {
		return ParseResult{SawMarker: true, Report: &ScriptReport{Kind: KindUpdated, From: from, To: to}}
	}
	token := firstToken(remainder)
	return ParseResult{SawMarker: true, Report: &ScriptReport{Kind: KindUpdated, To: token}}
}

func leadingKeyword(text string) string {
	lower := strings.ToLower(text)
	for _, keyword := range []string{"updated", "current", "error"} {
		if !strings.HasPrefix(lower, keyword) {
			continue
		}
		if len(text) == len(keyword) {
			return keyword
		}
		next, _ := utf8.DecodeRuneInString(text[len(keyword):])
		if unicode.IsSpace(next) {
			return keyword
		}
	}
	return ""
}

func firstToken(text string) string {
	text = strings.TrimSpace(text)
	for i, r := range text {
		if unicode.IsSpace(r) {
			return text[:i]
		}
	}
	return text
}

func parseArrow(text string) (string, string, bool) {
	runes := []rune(text)
	for i := len(runes) - 1; i > 0; i-- {
		var arrowLen int
		switch {
		case i+1 < len(runes) && runes[i] == '-' && runes[i+1] == '>':
			arrowLen = 2
		case runes[i] == '→':
			arrowLen = 1
		default:
			continue
		}
		prefix := runes[:i]
		for len(prefix) > 0 && unicode.IsSpace(prefix[len(prefix)-1]) {
			prefix = prefix[:len(prefix)-1]
		}
		if len(prefix) == 0 || containsSpace(prefix) {
			continue
		}
		rest := runes[i+arrowLen:]
		for len(rest) > 0 && unicode.IsSpace(rest[0]) {
			rest = rest[1:]
		}
		token := takeToken(rest)
		if token == "" {
			continue
		}
		return string(prefix), token, true
	}
	return "", "", false
}

func takeToken(runes []rune) string {
	for i, r := range runes {
		if unicode.IsSpace(r) {
			return string(runes[:i])
		}
	}
	return string(runes)
}

func containsSpace(runes []rune) bool {
	for _, r := range runes {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func collapseSpaces(text string) string {
	fields := strings.Fields(text)
	return strings.Join(fields, " ")
}

func Apply(item types.UpgradeItem, report ScriptReport) types.UpgradeItem {
	if report.Kind == KindError {
		return item
	}
	base := item
	base.Hint = ""
	switch report.Kind {
	case KindUpdated:
		if report.To == "" {
			base.Hint = "updated"
			return base
		}
		if report.From != "" {
			base.Current = report.From
		}
		base.Latest = report.To
		return base
	default:
		if report.Version != "" {
			base.Current = report.Version
			base.Latest = report.Version
			return base
		}
		base.Hint = "up to date"
		return base
	}
}
