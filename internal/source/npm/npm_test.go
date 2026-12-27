package npm

import (
	"context"
	"strings"
	"testing"

	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

func runnerReturning(result proc.Result) Runner {
	return func(context.Context, []string, proc.Options) (proc.Result, error) {
		return result, nil
	}
}

func TestMapsOutdatedOutput(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{
		Code:   1,
		Stdout: `{"is-odd":{"current":"3.0.0","wanted":"3.0.1","latest":"3.0.1","location":"C:\\globals\\node_modules\\is-odd"}}`,
	}), "npm")
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	got := items[0]
	if got.ID != "npm:is-odd" || got.Source != "npm" || got.Name != "is-odd" || got.Current != "3.0.0" || got.Latest != "3.0.1" {
		t.Fatalf("item = %+v", got)
	}
	if got.Meta["location"] != `C:\globals\node_modules\is-odd` {
		t.Fatalf("meta = %+v", got.Meta)
	}
}

func TestEmptyStdoutReturnsNothing(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{Code: 0}), "npm")
	items, err := src.List(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}

func TestFallsBackToWanted(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{Code: 1, Stdout: `{"pkg":{"current":"1.0.0","wanted":"1.2.0"}}`}), "npm")
	items, err := src.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if items[0].Latest != "1.2.0" {
		t.Fatalf("latest = %q", items[0].Latest)
	}
}

func TestSurfacesRealError(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{Code: 2, Stderr: "network down"}), "npm")
	_, err := src.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "network down") {
		t.Fatalf("err = %v", err)
	}
}

func TestSurfacesJSONErrorObject(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{
		Code:   1,
		Stdout: `{"error":{"code":"ECONNREFUSED","summary":"FetchError: connect ECONNREFUSED"}}`,
	}), "npm")
	_, err := src.List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "FetchError: connect ECONNREFUSED") {
		t.Fatalf("err = %v", err)
	}
}

func TestSkipsEmptyEntries(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{Code: 1, Stdout: `{"mystery":{}}`}), "npm")
	items, err := src.List(context.Background())
	if err != nil || len(items) != 0 {
		t.Fatalf("items=%v err=%v", items, err)
	}
}

func TestDryRunReportsCommand(t *testing.T) {
	src := NewWithRunner(nil, "npm")
	result, err := src.Upgrade(context.Background(), types.UpgradeItem{
		ID: "npm:is-odd", Source: "npm", Name: "is-odd", Current: "3.0.0", Latest: "3.0.1",
	}, types.UpgradeOptions{DryRun: true})
	if err != nil || !result.OK || result.Command != "npm install -g is-odd@latest" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestUpgradeSuccessAndFailure(t *testing.T) {
	src := NewWithRunner(runnerReturning(proc.Result{Code: 0, Stdout: "changed 1 package"}), "npm")
	result, err := src.Upgrade(context.Background(), types.UpgradeItem{ID: "npm:x", Name: "x"}, types.UpgradeOptions{})
	if err != nil || !result.OK || result.Error != "" || result.Output != "changed 1 package" {
		t.Fatalf("result=%+v err=%v", result, err)
	}

	failing := NewWithRunner(runnerReturning(proc.Result{Code: 1, Stderr: "EACCES"}), "npm")
	result, _ = failing.Upgrade(context.Background(), types.UpgradeItem{ID: "npm:x", Name: "x"}, types.UpgradeOptions{})
	if result.OK || result.Error != "EACCES" {
		t.Fatalf("result=%+v", result)
	}
}
