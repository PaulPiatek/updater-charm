package state

import (
	"slices"

	"updater-charm/internal/types"
)

type Stage string

const (
	StageSources  Stage = "sources"
	StageScanning Stage = "scanning"
	StagePackages Stage = "packages"
	StageApplying Stage = "applying"
	StageDone     Stage = "done"
)

type SourceRow struct {
	ID        string
	Title     string
	Available bool
}

type PackageGroup struct {
	SourceID    string
	SourceTitle string
	Items       []types.UpgradeItem
}

type FlowState struct {
	Stage           Stage
	Sources         []SourceRow
	SelectedSources map[string]bool
	SourceCursor    int
	Groups          []PackageGroup
	SelectedItems   map[string]bool
	ItemOrder       []string
	ItemCursor      int
	Scanning        bool
	ScanErrors      []string
}

func IsLocked(item types.UpgradeItem) bool {
	return item.Pinned || item.Disabled
}

func VersionLabel(item types.UpgradeItem) string {
	if item.Hint != "" {
		return item.Hint
	}
	if item.Current == item.Latest {
		return item.Current
	}
	return item.Current + " → " + item.Latest
}

func LockedHint(item types.UpgradeItem) string {
	base := VersionLabel(item)
	if item.Pinned {
		return base + " · pinned"
	}
	if item.Disabled {
		return base + " · not found"
	}
	return base
}

func SourceRows(sources []types.Source, availability map[string]bool) []SourceRow {
	rows := make([]SourceRow, 0, len(sources))
	for _, source := range sources {
		rows = append(rows, SourceRow{
			ID:        source.ID(),
			Title:     source.Title(),
			Available: availability[source.ID()],
		})
	}
	return rows
}

func InitialFlow(sources []SourceRow) FlowState {
	selected := make(map[string]bool)
	for _, source := range sources {
		if source.Available {
			selected[source.ID] = true
		}
	}
	return FlowState{
		Stage:           StageSources,
		Sources:         slices.Clone(sources),
		SelectedSources: selected,
	}
}

func GroupItems(items []types.UpgradeItem, sources []SourceRow, selectedSources map[string]bool) []PackageGroup {
	groups := make([]PackageGroup, 0)
	for _, source := range sources {
		if !selectedSources[source.ID] {
			continue
		}
		var groupItems []types.UpgradeItem
		for _, item := range items {
			if item.Source == source.ID {
				groupItems = append(groupItems, item)
			}
		}
		if len(groupItems) == 0 {
			continue
		}
		groups = append(groups, PackageGroup{
			SourceID:    source.ID,
			SourceTitle: source.Title,
			Items:       groupItems,
		})
	}
	return groups
}

func Flatten(groups []PackageGroup) []string {
	order := make([]string, 0)
	for _, group := range groups {
		for _, item := range group.Items {
			order = append(order, item.ID)
		}
	}
	return order
}

func DefaultSelection(groups []PackageGroup) map[string]bool {
	ids := make(map[string]bool)
	for _, group := range groups {
		for _, item := range group.Items {
			if !IsLocked(item) {
				ids[item.ID] = true
			}
		}
	}
	return ids
}

func FindItem(groups []PackageGroup, id string) (types.UpgradeItem, bool) {
	for _, group := range groups {
		for _, item := range group.Items {
			if item.ID == id {
				return item, true
			}
		}
	}
	return types.UpgradeItem{}, false
}

func ClampIndex(index, delta, length int) int {
	if length == 0 {
		return 0
	}
	return max(0, min(length-1, index+delta))
}

func ToggleItem(state FlowState, id string) FlowState {
	item, ok := FindItem(state.Groups, id)
	if !ok || IsLocked(item) {
		return state
	}
	selected := cloneSet(state.SelectedItems)
	if selected[id] {
		delete(selected, id)
	} else {
		selected[id] = true
	}
	state.SelectedItems = selected
	return state
}

func SetAllItems(state FlowState, selected bool) FlowState {
	if selected {
		state.SelectedItems = DefaultSelection(state.Groups)
	} else {
		state.SelectedItems = make(map[string]bool)
	}
	return state
}

func ToggleSource(state FlowState, id string) FlowState {
	found := false
	for _, source := range state.Sources {
		if source.ID == id {
			found = true
			if !source.Available {
				return state
			}
			break
		}
	}
	if !found {
		return state
	}
	selected := cloneSet(state.SelectedSources)
	if selected[id] {
		delete(selected, id)
	} else {
		selected[id] = true
	}
	state.SelectedSources = selected
	return state
}

func SetAllSources(state FlowState, selected bool) FlowState {
	result := make(map[string]bool)
	if selected {
		for _, source := range state.Sources {
			if source.Available {
				result[source.ID] = true
			}
		}
	}
	state.SelectedSources = result
	return state
}

func BeginScan(state FlowState) FlowState {
	state.Stage = StageScanning
	state.Scanning = true
	state.Groups = nil
	state.SelectedItems = make(map[string]bool)
	state.ItemOrder = nil
	state.ItemCursor = 0
	return state
}

func ApplyScanResults(state FlowState, items []types.UpgradeItem, errors []string) FlowState {
	groups := GroupItems(items, state.Sources, state.SelectedSources)
	state.Stage = StagePackages
	state.Scanning = false
	state.Groups = groups
	state.ItemOrder = Flatten(groups)
	state.SelectedItems = DefaultSelection(groups)
	state.ItemCursor = 0
	state.ScanErrors = slices.Clone(errors)
	return state
}

func SelectedUpgradableIDs(state FlowState) []string {
	ids := make([]string, 0, len(state.SelectedItems))
	for _, id := range state.ItemOrder {
		if state.SelectedItems[id] {
			ids = append(ids, id)
		}
	}
	return ids
}

func AllSelectedSourcesAvailable(state FlowState) int {
	count := 0
	for _, source := range state.Sources {
		if source.Available {
			count++
		}
	}
	return count
}

func cloneSet(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}
