package engine

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"updater-charm/internal/config"
	"updater-charm/internal/types"
)

func item(over types.UpgradeItem, id string) types.UpgradeItem {
	if over.ID == "" {
		over.ID = id
	}
	if over.Source == "" {
		over.Source = "fake"
	}
	if over.Name == "" {
		over.Name = id
	}
	if over.Current == "" {
		over.Current = "1"
	}
	if over.Latest == "" {
		over.Latest = "2"
	}
	return over
}

type fakeSource struct {
	id          string
	title       string
	listFn      func(context.Context) ([]types.UpgradeItem, error)
	upgradeFn   func(context.Context, types.UpgradeItem, types.UpgradeOptions) (types.UpgradeResult, error)
	availableFn func(context.Context) (bool, error)
}

func newFake(id string) *fakeSource {
	return &fakeSource{id: id, title: id}
}

func (f *fakeSource) ID() string    { return f.id }
func (f *fakeSource) Title() string { return f.title }
func (f *fakeSource) Available(ctx context.Context) (bool, error) {
	if f.availableFn != nil {
		return f.availableFn(ctx)
	}
	return true, nil
}
func (f *fakeSource) List(ctx context.Context) ([]types.UpgradeItem, error) {
	if f.listFn != nil {
		return f.listFn(ctx)
	}
	return nil, nil
}
func (f *fakeSource) Upgrade(ctx context.Context, entry types.UpgradeItem, opts types.UpgradeOptions) (types.UpgradeResult, error) {
	if f.upgradeFn != nil {
		return f.upgradeFn(ctx, entry, opts)
	}
	return types.UpgradeResult{Item: entry, OK: true, Command: "noop"}, nil
}

type batchFake struct {
	*fakeSource
	batchFn func(context.Context, []types.UpgradeItem, types.UpgradeOptions) ([]types.UpgradeResult, error)
}

func (b *batchFake) UpgradeBatch(ctx context.Context, items []types.UpgradeItem, opts types.UpgradeOptions) ([]types.UpgradeResult, error) {
	return b.batchFn(ctx, items, opts)
}

func TestApplyGroupUsesBatch(t *testing.T) {
	var calls [][]string
	src := &batchFake{
		fakeSource: &fakeSource{
			id: "batch", title: "batch",
			upgradeFn: func(context.Context, types.UpgradeItem, types.UpgradeOptions) (types.UpgradeResult, error) {
				t.Fatal("per-item upgrade should not run when batch exists")
				return types.UpgradeResult{}, nil
			},
		},
		batchFn: func(_ context.Context, items []types.UpgradeItem, _ types.UpgradeOptions) ([]types.UpgradeResult, error) {
			ids := make([]string, 0, len(items))
			results := make([]types.UpgradeResult, 0, len(items))
			for _, entry := range items {
				ids = append(ids, entry.ID)
				results = append(results, types.UpgradeResult{Item: entry, OK: true, Command: "batch"})
			}
			calls = append(calls, ids)
			return results, nil
		},
	}
	results := ApplyGroup(context.Background(), src, []types.UpgradeItem{
		item(types.UpgradeItem{}, "a"), item(types.UpgradeItem{}, "b"),
	}, true, Events{})
	if len(calls) != 1 || strings.Join(calls[0], ",") != "a,b" {
		t.Fatalf("calls = %v", calls)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d", len(results))
	}
}

func TestApplyGroupPerItemAndReports(t *testing.T) {
	var seen, reported []string
	src := newFake("each")
	src.upgradeFn = func(_ context.Context, entry types.UpgradeItem, _ types.UpgradeOptions) (types.UpgradeResult, error) {
		seen = append(seen, entry.ID)
		if entry.ID == "b" {
			return types.UpgradeResult{Item: entry, OK: false, Command: "run", Error: "boom"}, nil
		}
		return types.UpgradeResult{Item: entry, OK: true, Command: "run"}, nil
	}
	results := ApplyGroup(context.Background(), src, []types.UpgradeItem{
		item(types.UpgradeItem{}, "a"), item(types.UpgradeItem{}, "b"),
	}, false, Events{OnResult: func(result types.UpgradeResult) { reported = append(reported, result.Item.ID) }})
	if strings.Join(seen, ",") != "a,b" || strings.Join(reported, ",") != "a,b" {
		t.Fatalf("seen=%v reported=%v", seen, reported)
	}
	if results[0].OK != true || results[1].OK != false {
		t.Fatalf("results %+v", results)
	}
}

func TestApplyGroupContainsThrowingUpgrade(t *testing.T) {
	src := newFake("boom")
	src.upgradeFn = func(context.Context, types.UpgradeItem, types.UpgradeOptions) (types.UpgradeResult, error) {
		return types.UpgradeResult{}, errorString("spawn failed")
	}
	var seen []types.UpgradeResult
	results := ApplyGroup(context.Background(), src, []types.UpgradeItem{
		item(types.UpgradeItem{}, "a"), item(types.UpgradeItem{}, "b"),
	}, false, Events{OnResult: func(result types.UpgradeResult) { seen = append(seen, result) }})
	if results[0].OK || results[1].OK {
		t.Fatalf("expected failures: %+v", results)
	}
	if results[0].Error != "spawn failed" || results[0].Command != "boom" {
		t.Fatalf("first result = %+v", results[0])
	}
	if len(seen) != 2 {
		t.Fatalf("seen = %d", len(seen))
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestApplyGroupContainsThrowingBatch(t *testing.T) {
	src := &batchFake{
		fakeSource: &fakeSource{id: "boombatch", title: "boombatch"},
		batchFn: func(context.Context, []types.UpgradeItem, types.UpgradeOptions) ([]types.UpgradeResult, error) {
			return nil, errorString("batch exploded")
		},
	}
	results := ApplyGroup(context.Background(), src, []types.UpgradeItem{item(types.UpgradeItem{}, "a")}, false, Events{})
	if len(results) != 1 || results[0].OK || results[0].Command != "boombatch" || results[0].Error != "batch exploded" {
		t.Fatalf("results = %+v", results)
	}
}

func TestGroupBySourceOrder(t *testing.T) {
	eng := &Engine{Sources: []AvailableSource{
		{Source: newFake("a"), Available: true},
		{Source: newFake("b"), Available: true},
	}}
	groups := GroupBySource(eng, []types.UpgradeItem{
		{ID: "b:1", Source: "b"}, {ID: "a:1", Source: "a"}, {ID: "a:2", Source: "a"},
	})
	if len(groups) != 2 || groups[0].Source.ID() != "a" || groups[1].Source.ID() != "b" {
		t.Fatalf("groups = %+v", groups)
	}
	if groups[0].Items[0].ID != "a:1" || groups[0].Items[1].ID != "a:2" {
		t.Fatalf("group items = %+v", groups[0].Items)
	}
}

func TestDiscoverRejectsUnknownFilter(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", home)
	_, err := Discover(context.Background(), DiscoverOptions{Cwd: t.TempDir(), SourceFilter: []string{"does-not-exist"}})
	if err == nil || !strings.Contains(err.Error(), "Unknown source") {
		t.Fatalf("err = %v", err)
	}
}

func TestScanAppliesConfigAndReportsErrors(t *testing.T) {
	good := newFake("good")
	good.listFn = func(context.Context) ([]types.UpgradeItem, error) {
		return []types.UpgradeItem{
			{ID: "good:keep", Source: "good", Name: "keep"},
			{ID: "good:hide", Source: "good", Name: "hide-me"},
		}, nil
	}
	bad := newFake("bad")
	bad.listFn = func(context.Context) ([]types.UpgradeItem, error) {
		return nil, errorString("exploded")
	}
	eng := &Engine{
		Config: config.LoadedConfig{Ignore: []string{"hide-me"}},
		Sources: []AvailableSource{
			{Source: good, Available: true},
			{Source: bad, Available: true},
		},
	}
	var errors []string
	result := Scan(context.Background(), eng, []string{"good", "bad"}, Events{
		OnScanError: func(_ types.Source, detail string) { errors = append(errors, detail) },
	})
	if len(result.Items) != 1 || result.Items[0].ID != "good:keep" {
		t.Fatalf("items = %+v", result.Items)
	}
	if result.Ignored != 1 || len(result.Errors) != 1 || result.Errors[0] != "bad: exploded" {
		t.Fatalf("result = %+v", result)
	}
	if len(errors) != 1 || errors[0] != "exploded" {
		t.Fatalf("errors = %v", errors)
	}
}

func TestScanMarksPinned(t *testing.T) {
	src := newFake("s")
	src.listFn = func(context.Context) ([]types.UpgradeItem, error) {
		return []types.UpgradeItem{
			{ID: "s:a", Source: "s", Name: "a"},
			{ID: "s:b", Source: "s", Name: "locked"},
		}, nil
	}
	eng := &Engine{
		Config:  config.LoadedConfig{Pin: []string{"locked"}},
		Sources: []AvailableSource{{Source: src, Available: true}},
	}
	result := Scan(context.Background(), eng, []string{"s"}, Events{})
	if result.Pinned != 1 {
		t.Fatalf("pinned = %d", result.Pinned)
	}
	for _, entry := range result.Items {
		if entry.ID == "s:b" && !entry.Pinned {
			t.Fatal("s:b should be pinned")
		}
	}
}

func TestScanOnScanDoneFiltered(t *testing.T) {
	src := newFake("winget")
	src.listFn = func(context.Context) ([]types.UpgradeItem, error) {
		return []types.UpgradeItem{
			{ID: "winget:Nadeo.ManiaPlanet", Source: "winget", Name: "ManiaPlanet"},
			{ID: "winget:Blizzard.BattleNet", Source: "winget", Name: "Battle.net"},
			{ID: "winget:Keep.Me", Source: "winget", Name: "Keep"},
		}, nil
	}
	eng := &Engine{
		Config:  config.LoadedConfig{Ignore: []string{"winget:Nadeo.ManiaPlanet", "winget:Blizzard.BattleNet"}},
		Sources: []AvailableSource{{Source: src, Available: true}},
	}
	var reported []string
	result := Scan(context.Background(), eng, []string{"winget"}, Events{
		OnScanDone: func(_ types.Source, items []types.UpgradeItem) {
			for _, entry := range items {
				reported = append(reported, entry.ID)
			}
		},
	})
	if strings.Join(reported, ",") != "winget:Keep.Me" {
		t.Fatalf("reported = %v", reported)
	}
	if len(result.Items) != 1 || result.Ignored != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestScanOnlyRequestedAvailable(t *testing.T) {
	var mu sync.Mutex
	var listed []string
	makeSource := func(id string) *fakeSource {
		src := newFake(id)
		src.listFn = func(context.Context) ([]types.UpgradeItem, error) {
			mu.Lock()
			listed = append(listed, id)
			mu.Unlock()
			return nil, nil
		}
		return src
	}
	eng := &Engine{Sources: []AvailableSource{
		{Source: makeSource("wanted"), Available: true},
		{Source: makeSource("skipped"), Available: true},
		{Source: makeSource("unavailable"), Available: false},
	}}
	Scan(context.Background(), eng, []string{"wanted", "unavailable"}, Events{})
	if strings.Join(listed, ",") != "wanted" {
		t.Fatalf("listed = %v", listed)
	}
}

func TestScanReportsEachAsItSettles(t *testing.T) {
	var mu sync.Mutex
	var done []string
	releaseSlow := make(chan struct{})
	fast := newFake("fast")
	fast.listFn = func(context.Context) ([]types.UpgradeItem, error) {
		return []types.UpgradeItem{{ID: "fast:1", Source: "fast"}}, nil
	}
	slow := newFake("slow")
	slow.listFn = func(context.Context) ([]types.UpgradeItem, error) {
		<-releaseSlow
		return nil, nil
	}
	eng := &Engine{Sources: []AvailableSource{
		{Source: fast, Available: true},
		{Source: slow, Available: true},
	}}
	scanning := make(chan ScanResult, 1)
	go func() {
		scanning <- Scan(context.Background(), eng, []string{"fast", "slow"}, Events{
			OnScanDone: func(src types.Source, _ []types.UpgradeItem) {
				mu.Lock()
				done = append(done, src.ID())
				mu.Unlock()
			},
		})
	}()
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	current := append([]string(nil), done...)
	mu.Unlock()
	if strings.Join(current, ",") != "fast" {
		t.Fatalf("done before slow released = %v", current)
	}
	close(releaseSlow)
	<-scanning
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(done, ",") != "fast,slow" {
		t.Fatalf("done = %v", done)
	}
}
