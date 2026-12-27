package marker

import (
	"strings"
	"testing"

	"updater-charm/internal/types"
)

func TestParseUpdaterMarker(t *testing.T) {
	cases := []struct {
		name      string
		output    string
		sawMarker bool
		kind      string
		from      string
		to        string
		version   string
		message   string
		errText   string
	}{
		{name: "no marker", output: "no marker here", sawMarker: false},
		{
			name:      "ansi and arrow",
			output:    "\x1b[36m[updater]\x1b[0m updated 1.0 → 2.0\r\n",
			sawMarker: true,
			kind:      KindUpdated,
			from:      "1.0",
			to:        "2.0",
		},
		{
			name:      "wrapped and last wins",
			output:    "[updater] error timeout\r\n[updater] updated 1.0\r\n->\r\n2.0\r\n",
			sawMarker: true,
			kind:      KindUpdated,
			from:      "1.0",
			to:        "2.0",
		},
		{name: "missing keyword arrow", output: "[updater] 1.0 -> 2.0", sawMarker: true, errText: "expected updated/current/error keyword"},
		{name: "missing keyword version", output: "[updater] 2.0", sawMarker: true, errText: "expected updated/current/error keyword"},
		{name: "uppercase keyword", output: "[updater] UPDATED 2.0", sawMarker: true, kind: KindUpdated, to: "2.0"},
		{name: "updated only", output: "[updater] updated", sawMarker: true, kind: KindUpdated},
		{name: "current only", output: "[updater] current", sawMarker: true, kind: KindCurrent},
		{name: "empty marker", output: "[updater]", sawMarker: true, errText: "empty marker"},
		{
			name:      "error message collapsed and capped",
			output:    "[updater] error   download\n failed  " + strings.Repeat("x", 400),
			sawMarker: true,
			kind:      KindError,
			message:   "download failed " + strings.Repeat("x", 300-len("download failed ")),
		},
		{
			name:      "current with version",
			output:    "[updater] current 1.25.0\r\n",
			sawMarker: true,
			kind:      KindCurrent,
			version:   "1.25.0",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Parse(tc.output)
			if got.SawMarker != tc.sawMarker {
				t.Fatalf("sawMarker = %v, want %v", got.SawMarker, tc.sawMarker)
			}
			if tc.errText != "" {
				if got.Error != tc.errText || got.Report != nil {
					t.Fatalf("got error %q report %+v", got.Error, got.Report)
				}
				return
			}
			if got.Error != "" {
				t.Fatalf("unexpected error: %q", got.Error)
			}
			if tc.kind == "" {
				if got.Report != nil {
					t.Fatalf("unexpected report: %+v", got.Report)
				}
				return
			}
			if got.Report == nil {
				t.Fatal("expected report")
			}
			if got.Report.Kind != tc.kind || got.Report.From != tc.from || got.Report.To != tc.to || got.Report.Version != tc.version || got.Report.Message != tc.message {
				t.Fatalf("report = %+v", got.Report)
			}
		})
	}
}

func TestApplyReport(t *testing.T) {
	base := types.UpgradeItem{ID: "custom:a", Source: "custom", Name: "a", Current: "script", Latest: "run", Hint: `C:\a.ps1`}

	updated := Apply(base, ScriptReport{Kind: KindUpdated, From: "1.0", To: "2.0"})
	if updated.Hint != "" || updated.Current != "1.0" || updated.Latest != "2.0" {
		t.Fatalf("updated: %+v", updated)
	}
	versionless := Apply(base, ScriptReport{Kind: KindUpdated})
	if versionless.Hint != "updated" || versionless.Current != base.Current || versionless.Latest != base.Latest {
		t.Fatalf("versionless: %+v", versionless)
	}
	current := Apply(base, ScriptReport{Kind: KindCurrent, Version: "3.0"})
	if current.Hint != "" || current.Current != "3.0" || current.Latest != "3.0" {
		t.Fatalf("current version: %+v", current)
	}
	currentBare := Apply(base, ScriptReport{Kind: KindCurrent})
	if currentBare.Hint != "up to date" {
		t.Fatalf("bare current: %+v", currentBare)
	}
	errored := Apply(base, ScriptReport{Kind: KindError, Message: "boom"})
	if errored.ID != base.ID || errored.Name != base.Name || errored.Current != base.Current || errored.Latest != base.Latest || errored.Hint != base.Hint {
		t.Fatalf("error should leave item unchanged: %+v", errored)
	}
}
