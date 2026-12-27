package state

import (
	"context"
	"reflect"
	"testing"

	"updater-charm/internal/types"
)

func item(over types.UpgradeItem, id string) types.UpgradeItem {
	base := types.UpgradeItem{ID: id, Source: "npm", Name: id, Current: "1.0.0", Latest: "2.0.0"}
	if over.ID != "" {
		base.ID = over.ID
	}
	if over.Source != "" {
		base.Source = over.Source
	}
	if over.Name != "" {
		base.Name = over.Name
	}
	if over.Current != "" {
		base.Current = over.Current
	}
	if over.Latest != "" {
		base.Latest = over.Latest
	}
	base.Hint = over.Hint
	base.Pinned = over.Pinned
	base.Disabled = over.Disabled
	return base
}

var rows = []SourceRow{
	{ID: "npm", Title: "Global npm packages", Available: true},
	{ID: "winget", Title: "winget", Available: true},
	{ID: "windows-update", Title: "Windows Update", Available: false},
}

type stubSource struct {
	id    string
	title string
}

func (s stubSource) ID() string    { return s.id }
func (s stubSource) Title() string { return s.title }
func (s stubSource) Available(context.Context) (bool, error) {
	return true, nil
}
func (s stubSource) List(context.Context) ([]types.UpgradeItem, error) { return nil, nil }
func (s stubSource) Upgrade(context.Context, types.UpgradeItem, types.UpgradeOptions) (types.UpgradeResult, error) {
	return types.UpgradeResult{}, nil
}

func TestSourceRowsAvailability(t *testing.T) {
	sources := []types.Source{stubSource{id: "npm", title: "npm"}, stubSource{id: "winget", title: "winget"}}
	built := SourceRows(sources, map[string]bool{"npm": true})
	want := []SourceRow{{ID: "npm", Title: "npm", Available: true}, {ID: "winget", Title: "winget", Available: false}}
	if !reflect.DeepEqual(built, want) {
		t.Fatalf("built = %+v", built)
	}
}

func TestInitialFlow(t *testing.T) {
	flow := InitialFlow(rows)
	if !flow.SelectedSources["npm"] || !flow.SelectedSources["winget"] || flow.SelectedSources["windows-update"] {
		t.Fatalf("selected = %+v", flow.SelectedSources)
	}
	if flow.Stage != StageSources || flow.SourceCursor != 0 {
		t.Fatalf("flow = %+v", flow)
	}
}

func TestToggleSourceAndSetAll(t *testing.T) {
	flow := ToggleSource(InitialFlow(rows), "npm")
	if flow.SelectedSources["npm"] {
		t.Fatal("npm should be deselected")
	}
	same := ToggleSource(InitialFlow(rows), "windows-update")
	if same.SelectedSources["windows-update"] || len(same.SelectedSources) != 2 {
		t.Fatalf("unavailable source changed: %+v", same.SelectedSources)
	}
	all := SetAllSources(InitialFlow(rows), true)
	if len(all.SelectedSources) != 2 || !all.SelectedSources["winget"] {
		t.Fatalf("selected = %+v", all.SelectedSources)
	}
	none := SetAllSources(InitialFlow(rows), false)
	if len(none.SelectedSources) != 0 {
		t.Fatalf("selected = %+v", none.SelectedSources)
	}
}

func TestGroupItemsAndDefaults(t *testing.T) {
	upstream := []types.UpgradeItem{
		item(types.UpgradeItem{ID: "npm:a", Source: "npm", Name: "a"}, ""),
		item(types.UpgradeItem{ID: "npm:b", Source: "npm", Name: "b", Pinned: true}, ""),
		item(types.UpgradeItem{ID: "winget:x", Source: "winget", Name: "x"}, ""),
		item(types.UpgradeItem{ID: "windows-update:kb", Source: "windows-update", Name: "kb"}, ""),
	}
	selected := map[string]bool{"npm": true, "winget": true}
	groups := GroupItems(upstream, rows, selected)
	if len(groups) != 2 || groups[0].SourceID != "npm" || groups[1].SourceID != "winget" || len(groups[0].Items) != 2 {
		t.Fatalf("groups = %+v", groups)
	}
	omitted := GroupItems([]types.UpgradeItem{item(types.UpgradeItem{ID: "winget:x", Source: "winget"}, "")}, rows, selected)
	if len(omitted) != 1 || omitted[0].SourceID != "winget" {
		t.Fatalf("omitted = %+v", omitted)
	}

	defaultGroups := GroupItems([]types.UpgradeItem{
		item(types.UpgradeItem{ID: "npm:a"}, ""),
		item(types.UpgradeItem{ID: "npm:b", Pinned: true}, ""),
		item(types.UpgradeItem{ID: "npm:c", Disabled: true}, ""),
	}, rows, map[string]bool{"npm": true})
	defaults := DefaultSelection(defaultGroups)
	if len(defaults) != 1 || !defaults["npm:a"] {
		t.Fatalf("defaults = %+v", defaults)
	}
	if got := Flatten(defaultGroups); !reflect.DeepEqual(got, []string{"npm:a", "npm:b", "npm:c"}) {
		t.Fatalf("flatten = %v", got)
	}
}

func TestToggleItemAndSetAllItems(t *testing.T) {
	flow := InitialFlow(rows)
	flow.Groups = GroupItems([]types.UpgradeItem{
		item(types.UpgradeItem{ID: "npm:a"}, ""),
		item(types.UpgradeItem{ID: "npm:b", Pinned: true}, ""),
	}, rows, map[string]bool{"npm": true})
	after := ToggleItem(flow, "npm:a")
	if !after.SelectedItems["npm:a"] {
		t.Fatal("npm:a should be selected")
	}
	if ToggleItem(after, "npm:a").SelectedItems["npm:a"] {
		t.Fatal("npm:a should be deselected again")
	}
	if ToggleItem(flow, "npm:b").SelectedItems["npm:b"] {
		t.Fatal("locked item should never be selected")
	}
	if ToggleItem(flow, "nope").SelectedItems["nope"] {
		t.Fatal("unknown id should be ignored")
	}
	allOn := SetAllItems(flow, true)
	if len(allOn.SelectedItems) != 1 || !allOn.SelectedItems["npm:a"] {
		t.Fatalf("selected = %+v", allOn.SelectedItems)
	}
	allOff := SetAllItems(flow, false)
	if len(allOff.SelectedItems) != 0 {
		t.Fatalf("selected = %+v", allOff.SelectedItems)
	}
}

func TestClampIndex(t *testing.T) {
	if ClampIndex(0, -1, 3) != 0 || ClampIndex(2, 1, 3) != 2 || ClampIndex(1, 1, 3) != 2 {
		t.Fatal("clamp mismatch")
	}
	if ClampIndex(0, 1, 0) != 0 || ClampIndex(5, -1, 0) != 0 {
		t.Fatal("empty clamp mismatch")
	}
}

func TestScanTransitions(t *testing.T) {
	flow := BeginScan(InitialFlow(rows))
	if flow.Stage != StageScanning || !flow.Scanning {
		t.Fatalf("flow = %+v", flow)
	}
	done := ApplyScanResults(flow, []types.UpgradeItem{
		item(types.UpgradeItem{ID: "npm:a"}, ""),
		item(types.UpgradeItem{ID: "npm:b", Pinned: true}, ""),
	}, []string{"winget: boom"})
	if done.Stage != StagePackages || done.Scanning {
		t.Fatalf("done = %+v", done)
	}
	if !reflect.DeepEqual(done.ItemOrder, []string{"npm:a", "npm:b"}) {
		t.Fatalf("order = %v", done.ItemOrder)
	}
	if len(done.SelectedItems) != 1 || !done.SelectedItems["npm:a"] {
		t.Fatalf("selected = %+v", done.SelectedItems)
	}
	if !reflect.DeepEqual(done.ScanErrors, []string{"winget: boom"}) || done.ItemCursor != 0 {
		t.Fatalf("done = %+v", done)
	}
	scanningAgain := BeginScan(done)
	if len(scanningAgain.Groups) != 0 || len(scanningAgain.ItemOrder) != 0 || len(scanningAgain.SelectedItems) != 0 {
		t.Fatalf("stale state kept: %+v", scanningAgain)
	}
	empty := ApplyScanResults(BeginScan(InitialFlow(rows)), nil, nil)
	if empty.Stage != StagePackages || len(empty.Groups) != 0 {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestLabelsAndLocking(t *testing.T) {
	if got := LockedHint(item(types.UpgradeItem{ID: "x", Hint: "KB1 · 2 GB"}, "")); got != "KB1 · 2 GB" {
		t.Fatalf("hint = %q", got)
	}
	if got := LockedHint(item(types.UpgradeItem{ID: "x", Current: "1.0.0", Latest: "2.0.0"}, "")); got != "1.0.0 → 2.0.0" {
		t.Fatalf("version = %q", got)
	}
	if !contains(LockedHint(item(types.UpgradeItem{ID: "x", Pinned: true}, "")), "pinned") {
		t.Fatal("missing pinned")
	}
	if !contains(LockedHint(item(types.UpgradeItem{ID: "x", Disabled: true}, "")), "not found") {
		t.Fatal("missing not found")
	}
	if !IsLocked(item(types.UpgradeItem{ID: "x", Pinned: true}, "")) || !IsLocked(item(types.UpgradeItem{ID: "x", Disabled: true}, "")) || IsLocked(item(types.UpgradeItem{ID: "x"}, "")) {
		t.Fatal("isLocked mismatch")
	}
}

func contains(text, part string) bool {
	for i := 0; i+len(part) <= len(text); i++ {
		if text[i:i+len(part)] == part {
			return true
		}
	}
	return false
}
