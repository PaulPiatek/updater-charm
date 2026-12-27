package windowsupdate

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"updater-charm/internal/types"
)

const defenderLine = `{"UpdateID":"9a788d9c-f355-44e0-b62a-e341c3c0e7bc","Title":"Security Intelligence Update for Microsoft Defender Antivirus - KB2267602 (Version 1.459.378.0) - Current Channel (Broad)","KB":"2267602","Severity":null,"SizeMB":1578.7,"Downloaded":false,"RebootBehavior":0}`

func markerLine(count int) string {
	raw, _ := json.Marshal(map[string]any{"__list": "windows-update", "count": count})
	return string(raw)
}

func TestParsesWindowsUpdateJSONLines(t *testing.T) {
	items := ParseWindowsUpdates(defenderLine)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	item := items[0]
	if item.ID != "windows-update:9a788d9c-f355-44e0-b62a-e341c3c0e7bc" || item.Source != "windows-update" || item.Current != "not installed" || item.Latest != "KB2267602" || item.Hint != "KB2267602 · 1.5 GB" {
		t.Fatalf("item = %+v", item)
	}
	kb, _ := item.Meta["kb"].([]string)
	if len(kb) != 1 || kb[0] != "2267602" {
		t.Fatalf("meta.kb = %#v", item.Meta["kb"])
	}
}

func TestParsesMultipleUpdatesAndKBs(t *testing.T) {
	lines := defenderLine + "\r\n" + `{"UpdateID":"11111111-2222-3333-4444-555555555555","Title":"Cumulative Update","KB":"5034441,5034442","Severity":"Critical","SizeMB":800}`
	items := ParseWindowsUpdates(lines)
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	second := items[1]
	if second.Latest != "KB5034441" || second.Hint != "KB5034441 · KB5034442 · 800 MB" {
		t.Fatalf("second = %+v", second)
	}
	if second.Meta["severity"] != "Critical" {
		t.Fatalf("severity = %v", second.Meta["severity"])
	}
}

func TestIgnoresNoiseAndEmpty(t *testing.T) {
	if items := ParseWindowsUpdates(""); len(items) != 0 {
		t.Fatalf("got %+v", items)
	}
	if items := ParseWindowsUpdates("WARNING: something noisy\n"); len(items) != 0 {
		t.Fatalf("got %+v", items)
	}
}

func TestMarkerNotMistakenForUpdate(t *testing.T) {
	items := ParseWindowsUpdates(defenderLine + "\n" + markerLine(1) + "\n")
	if len(items) != 1 || !strings.Contains(items[0].ID, "9a788d9c") {
		t.Fatalf("items = %+v", items)
	}
}

func TestParseListMarker(t *testing.T) {
	cases := []struct {
		input string
		want  int
		ok    bool
	}{
		{markerLine(0), 0, true},
		{markerLine(3), 3, true},
		{defenderLine + "\n" + markerLine(1), 1, true},
		{"[" + markerLine(2) + "]", 2, true},
		{"", 0, false},
		{defenderLine, 0, false},
		{"WARNING: noisy\n{not json}\n", 0, false},
		{`{"__list":"windows-update","count":"many"}`, 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseListMarker(tc.input)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ParseListMarker(%q) = %d,%v want %d,%v", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}

func TestOmitsHintWithoutKBOrSize(t *testing.T) {
	items := ParseWindowsUpdates(`{"UpdateID":"abc","Title":"Mystery update","SizeMB":0}`)
	if items[0].Hint != "" || items[0].Latest != "update" {
		t.Fatalf("item = %+v", items[0])
	}
}

func TestParsesJSONArray(t *testing.T) {
	array := `[{"UpdateID":"a","Title":"One","KB":"111","SizeMB":10},{"UpdateID":"b","Title":"Two","KB":"222","SizeMB":20}]`
	items := ParseWindowsUpdates(array)
	if len(items) != 2 || items[0].ID != "windows-update:a" || items[1].ID != "windows-update:b" {
		t.Fatalf("items = %+v", items)
	}
}

func TestFormatSize(t *testing.T) {
	if FormatSize(512) != "512 MB" || FormatSize(2048) != "2.0 GB" || FormatSize(0) != "" || FormatSize(math.NaN()) != "" || FormatSize(0.4) != "1 MB" {
		t.Fatalf("formatSize mismatch: %q %q %q %q %q", FormatSize(512), FormatSize(2048), FormatSize(0), FormatSize(math.NaN()), FormatSize(0.4))
	}
}

func TestParseInstallResults(t *testing.T) {
	array := `[{"UpdateID":"a","ResultCode":2,"RebootRequired":false},{"UpdateID":"b","ResultCode":4,"Message":"boom"}]`
	records := ParseInstallResults(array)
	if len(records) != 2 || records[1].Message != "boom" {
		t.Fatalf("records = %+v", records)
	}
	if got := ParseInstallResults(`{"UpdateID":"a","ResultCode":2}`); len(got) != 1 {
		t.Fatalf("single = %+v", got)
	}
	if got := ParseInstallResults(""); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
	if got := ParseInstallResults("not json"); len(got) != 0 {
		t.Fatalf("junk = %+v", got)
	}
}

func TestBuildInstallScript(t *testing.T) {
	script := BuildInstallScript([]string{"a'b", "plain-id"}, `C:\out.json`)
	for _, want := range []string{
		"$ids = @('a''b', 'plain-id')",
		`$out = 'C:\out.json'`,
		"Microsoft.Update.UpdateColl",
		"WriteAllText",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q", want)
		}
	}
}

func TestDryRunBatch(t *testing.T) {
	item := ParseWindowsUpdates(defenderLine)[0]
	src := NewWithRunner(nil, "pwsh", true)
	results, err := src.UpgradeBatch(context.Background(), []types.UpgradeItem{item}, types.UpgradeOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].OK || !strings.Contains(results[0].Command, "Install 1 Windows update(s) (elevated): KB2267602") {
		t.Fatalf("results = %+v", results)
	}
}
