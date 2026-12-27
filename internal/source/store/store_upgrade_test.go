package store

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"updater-charm/internal/proc"
	"updater-charm/internal/types"
)

const appliedOutput = "✅ 'Microsoft Store' is already up to date\r\n"
const pendingOutput = "🔄 Update available for 'Microsoft Store'\r\n\r\nWould you like to apply the update? [y/n] (y): \r\nFailed to read input in non-interactive mode.\r\n"

const notAProductOutput = "Looking up product…\r\n" +
	"Checking updates…\r\n" +
	"Checking updates for Store Experience Host…\r\n" +
	"\r\n" +
	"\x1b[38;5;196mError: Update check failed: net_http_message_not_success_statuscode_reason, 404,\x1b[0m\r\n" +
	"\x1b[38;5;196mNot Found\x1b[0m\r\n"

const startedOutput = "Checking for updates…\r\n\r\n── Updates started (1) ────────────────\r\n\r\n🔄 Started installation of 1 Store update(s)…\r\n"

const managedListing = "Checking for updates…\r\n\r\n" +
	"── Updates available (1 found) ─────────────────────────────────────────────────\r\n\r\n" +
	"Store-managed update available\r\nThis Store app update can be installed immediately.\r\n" +
	"┌───────────────────────┬───────────────────────┬────────────────┬────────────┐\r\n" +
	"│ Name                  │ Publisher             │ Version        │ Date       │\r\n" +
	"├───────────────────────┼───────────────────────┼────────────────┼────────────┤\r\n" +
	"│ Store Experience Host │ Microsoft Corporation │ 22608.1401.1.0 │ 2026-09-22 │\r\n" +
	"└───────────────────────┴───────────────────────┴────────────────┴────────────┘\r\n"

const noUpdatesOutput = "Checking for updates…\r\n\r\nNo updates found.\r\n"

const installedAfterWT = "Loading installed applications…\r\n\r\n" +
	"── Installed apps (1 found) ────────────────────────────────────────────────────\r\n\r\n" +
	"┌──────────────────┬───────────────────────┬─────────────┬────────────┐\r\n" +
	"│ Name             │ Publisher             │ Version     │ Date       │\r\n" +
	"├──────────────────┼───────────────────────┼─────────────┼────────────┤\r\n" +
	"│ Windows Terminal │ Microsoft Corporation │ 1.25.2733.0 │ 2026-10-03 │\r\n" +
	"└──────────────────┴───────────────────────┴─────────────┴────────────┘\r\n"

const noInstalledOutput = "Loading installed applications…\r\n\r\nNo applications found.\r\n"

const selfUpdateOutput = "Looking up product…\r\n" +
	"Checking updates…\r\n" +
	"Checking updates for Microsoft Store…\r\n" +
	"\r\n" +
	"\x1b[38;5;12mDownloading\x1b[0m: 5%\r\n" +
	"\x1b[38;5;12mDownloading\x1b[0m: 32%\r\n" +
	"\x1b[38;5;12mInstalling\x1b[0m: 95%\r\n"

type respondFunc func(ctx context.Context, cmd []string) (proc.Result, error)

type harness struct {
	mu      sync.Mutex
	calls   [][]string
	respond respondFunc
}

func newHarness(respond respondFunc) (*harness, *Source) {
	h := &harness{respond: respond}
	src := NewWithRunner(h.run, "store.exe", true)
	return h, src
}

func (h *harness) run(ctx context.Context, cmd []string, _ proc.Options) (proc.Result, error) {
	h.mu.Lock()
	h.calls = append(h.calls, append([]string(nil), cmd[1:]...))
	respond := h.respond
	h.mu.Unlock()
	return respond(ctx, cmd)
}

func (h *harness) callArgs() [][]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([][]string, len(h.calls))
	copy(out, h.calls)
	return out
}

func (h *harness) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.calls)
}

func hasArg(cmd []string, token string) bool {
	for _, arg := range cmd {
		if arg == token {
			return true
		}
	}
	return false
}

func neverSettles(ctx context.Context, _ []string) (proc.Result, error) {
	<-ctx.Done()
	return proc.Result{}, ctx.Err()
}

func argsString(calls [][]string) string {
	parts := make([]string, len(calls))
	for i, call := range calls {
		parts[i] = strings.Join(call, " ")
	}
	return strings.Join(parts, " | ")
}

var storeItem = types.UpgradeItem{ID: "store:Microsoft Store", Source: "store", Name: "Microsoft Store", Current: "22608.1401.7.0", Latest: "update"}
var wtItem = types.UpgradeItem{ID: "store:Windows Terminal", Source: "store", Name: "Windows Terminal", Current: "1.24.11321.0", Latest: "update"}
var managedItem = types.UpgradeItem{ID: "store:Store Experience Host", Source: "store", Name: "Store Experience Host", Current: "22608.1401.1.0", Latest: "update"}

func TestSelfUpdateExitsOneVerifiedSuccess(t *testing.T) {
	h, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return proc.Result{Code: 1, Stdout: selfUpdateOutput}, nil
		}
		return proc.Result{Code: 0, Stdout: "✅ 'Microsoft Store' is already up to date\r\n"}, nil
	})
	result, err := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Error != "" || !strings.Contains(result.Output, "already up to date") {
		t.Fatalf("result = %+v", result)
	}
	want := "update Microsoft Store --apply | update Microsoft Store | installed --filter Microsoft Store"
	if got := argsString(h.callArgs()); got != want {
		t.Fatalf("calls = %s", got)
	}
}

func TestAmbiguousFailureStillPendingStaysFailure(t *testing.T) {
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return proc.Result{Code: 1, Stdout: selfUpdateOutput}, nil
		}
		return proc.Result{Code: 0, Stdout: pendingOutput}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if result.OK || result.Error == "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestUnreadableConfirmKeepsFailure(t *testing.T) {
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return proc.Result{Code: 1, Stdout: selfUpdateOutput}, nil
		}
		return proc.Result{}, errors.New("spawn failed")
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if result.OK {
		t.Fatalf("result = %+v", result)
	}
}

func TestSpawnFailureRetriedUntilAliasReturns(t *testing.T) {
	t.Setenv("UPDATER_STORE_PROBE_RETRY_MS", "1")
	var mu sync.Mutex
	probes := 0
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return proc.Result{Code: 58, Stdout: selfUpdateOutput}, nil
		}
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: noInstalledOutput}, nil
		}
		mu.Lock()
		probes++
		current := probes
		mu.Unlock()
		if current == 1 {
			return proc.Result{}, errors.New("EUNKNOWN: unknown error, uv_spawn")
		}
		return proc.Result{Code: 0, Stdout: appliedOutput}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if probes != 2 || !result.OK || result.Error != "" {
		t.Fatalf("probes=%d result=%+v", probes, result)
	}
}

func TestSpawnFailureBounded(t *testing.T) {
	t.Setenv("UPDATER_STORE_PROBE_RETRY_MS", "1")
	var mu sync.Mutex
	probes := 0
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return proc.Result{Code: 58, Stdout: selfUpdateOutput}, nil
		}
		mu.Lock()
		probes++
		mu.Unlock()
		return proc.Result{}, errors.New("EUNKNOWN: unknown error, uv_spawn")
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if probes != 4 || result.OK {
		t.Fatalf("probes=%d result=%+v", probes, result)
	}
}

func TestNonSpawnFailureNotRetried(t *testing.T) {
	t.Setenv("UPDATER_STORE_PROBE_RETRY_MS", "1")
	var mu sync.Mutex
	probes := 0
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return proc.Result{Code: 58, Stdout: selfUpdateOutput}, nil
		}
		mu.Lock()
		probes++
		mu.Unlock()
		return proc.Result{}, errors.New("spawn failed")
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if probes != 1 || result.OK {
		t.Fatalf("probes=%d result=%+v", probes, result)
	}
}

func TestExplicitSuccessNeedsNoConfirm(t *testing.T) {
	h, src := newHarness(func(context.Context, []string) (proc.Result, error) {
		return proc.Result{Code: 0, Stdout: "✅ Installed Windows Terminal\r\n"}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if !result.OK {
		t.Fatalf("result = %+v", result)
	}
	updates := 0
	for _, call := range h.callArgs() {
		if len(call) > 0 && call[0] == "update" {
			updates++
		}
	}
	if updates != 1 {
		t.Fatalf("update calls = %d", updates)
	}
}

func TestExplicitErrorNotAmbiguous(t *testing.T) {
	h, src := newHarness(func(context.Context, []string) (proc.Result, error) {
		return proc.Result{Code: 1, Stdout: "❌ Error: something broke\r\n"}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if result.OK || h.count() != 1 {
		t.Fatalf("result=%+v calls=%d", result, h.count())
	}
}

func TestDryRunDoesNotSpawn(t *testing.T) {
	h, src := newHarness(func(context.Context, []string) (proc.Result, error) {
		return proc.Result{}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{DryRun: true})
	if !result.OK || result.Command != `store update "Microsoft Store" --apply` || h.count() != 0 {
		t.Fatalf("result=%+v calls=%d", result, h.count())
	}
}

func TestNeverExitsResolvedByInFlightCheck(t *testing.T) {
	t.Setenv("UPDATER_STORE_PROBE_MS", "10")
	t.Setenv("UPDATER_STORE_PROBE_EVERY_MS", "10")
	h, src := newHarness(func(ctx context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return neverSettles(ctx, cmd)
		}
		return proc.Result{Code: 0, Stdout: appliedOutput}, nil
	})
	started := time.Now()
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if !result.OK || result.Error != "" || !strings.Contains(result.Output, "already up to date") || !strings.Contains(result.Output, "still showing progress") {
		t.Fatalf("result = %+v", result)
	}
	if time.Since(started) > 5*time.Second {
		t.Fatalf("took too long: %v", time.Since(started))
	}
	want := "update Microsoft Store --apply | update Microsoft Store | installed --filter Microsoft Store"
	if got := argsString(h.callArgs()); got != want {
		t.Fatalf("calls = %s", got)
	}
}

func TestNeverExitsPendingTimesOut(t *testing.T) {
	t.Setenv("UPDATER_STORE_PROBE_MS", "5")
	t.Setenv("UPDATER_STORE_PROBE_EVERY_MS", "5")
	t.Setenv("UPDATER_STORE_TIMEOUT_MS", "60")
	_, src := newHarness(func(ctx context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return neverSettles(ctx, cmd)
		}
		return proc.Result{Code: 0, Stdout: pendingOutput}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if result.OK || !strings.Contains(result.Error, "timed out") || !strings.Contains(result.Error, "still pending") {
		t.Fatalf("result = %+v", result)
	}
}

func TestTimeoutBackstopStillReportsSuccess(t *testing.T) {
	t.Setenv("UPDATER_STORE_PROBE_MS", "5")
	t.Setenv("UPDATER_STORE_PROBE_EVERY_MS", "5")
	t.Setenv("UPDATER_STORE_TIMEOUT_MS", "40")
	deadline := time.Now().Add(40 * time.Millisecond)
	_, src := newHarness(func(ctx context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--apply") {
			return neverSettles(ctx, cmd)
		}
		out := pendingOutput
		if !time.Now().Before(deadline) {
			out = appliedOutput
		}
		return proc.Result{Code: 0, Stdout: out}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if !result.OK || !strings.Contains(result.Output, "stopped after") {
		t.Fatalf("result = %+v", result)
	}
}

func TestFastExitNeverProbes(t *testing.T) {
	h, src := newHarness(func(context.Context, []string) (proc.Result, error) {
		return proc.Result{Code: 0, Stdout: "✅ 'Microsoft Store' installed\r\n"}, nil
	})
	result, _ := src.Upgrade(context.Background(), storeItem, types.UpgradeOptions{})
	if !result.OK {
		t.Fatalf("result = %+v", result)
	}
	want := "update Microsoft Store --apply | installed --filter Microsoft Store"
	if got := argsString(h.callArgs()); got != want {
		t.Fatalf("calls = %s", got)
	}
}

func TestSuccessfulUpgradeReportsInstalledVersion(t *testing.T) {
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: installedAfterWT}, nil
		}
		return proc.Result{Code: 0, Stdout: "✅ Installed Windows Terminal\r\n"}, nil
	})
	original := wtItem
	result, _ := src.Upgrade(context.Background(), original, types.UpgradeOptions{})
	if !result.OK || result.Item.Current != "1.24.11321.0" || result.Item.Latest != "1.25.2733.0" {
		t.Fatalf("result = %+v", result)
	}
	if original.Latest != "update" {
		t.Fatal("original item was mutated")
	}
}

func TestUnreadableOrUnchangedInstalledVersion(t *testing.T) {
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: noInstalledOutput}, nil
		}
		return proc.Result{Code: 0, Stdout: "✅ Installed Windows Terminal\r\n"}, nil
	})
	if result, _ := src.Upgrade(context.Background(), wtItem, types.UpgradeOptions{}); result.Item.Latest != "update" {
		t.Fatalf("latest = %q", result.Item.Latest)
	}

	_, src = newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: strings.Replace(installedAfterWT, "1.25.2733.0", "1.24.11321.0", 1)}, nil
		}
		return proc.Result{Code: 0, Stdout: "✅ Installed Windows Terminal\r\n"}, nil
	})
	if result, _ := src.Upgrade(context.Background(), wtItem, types.UpgradeOptions{}); result.Item.Latest != "update" {
		t.Fatalf("unchanged version should stay update: %q", result.Item.Latest)
	}

	_, src = newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{}, errors.New("EUNKNOWN: unknown error, uv_spawn")
		}
		return proc.Result{Code: 0, Stdout: "✅ Installed Windows Terminal\r\n"}, nil
	})
	if result, _ := src.Upgrade(context.Background(), wtItem, types.UpgradeOptions{}); result.Item.Latest != "update" {
		t.Fatalf("failed lookup should stay update: %q", result.Item.Latest)
	}
}

func TestAmbiguousInstalledListingNotTrusted(t *testing.T) {
	twoApps := "│ Name                  │ Publisher │ Version     │\r\n" +
		"│ Windows Terminal      │ Microsoft │ 1.25.2733.0 │\r\n" +
		"│ Windows Terminal Prev │ Microsoft │ 1.26.1.0    │\r\n"
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: twoApps}, nil
		}
		return proc.Result{Code: 0, Stdout: "✅ Installed Terminal\r\n"}, nil
	})
	item := types.UpgradeItem{ID: "store:Terminal", Source: "store", Name: "Terminal", Current: "1.0.0.0", Latest: "update"}
	result, _ := src.Upgrade(context.Background(), item, types.UpgradeOptions{})
	if !result.OK || result.Item.Latest != "update" {
		t.Fatalf("result = %+v", result)
	}
}

func TestFailedUpgradeNeverLooksUpInstalledVersion(t *testing.T) {
	h, src := newHarness(func(context.Context, []string) (proc.Result, error) {
		return proc.Result{Code: 1, Stdout: "❌ Error: something broke\r\n"}, nil
	})
	result, _ := src.Upgrade(context.Background(), wtItem, types.UpgradeOptions{})
	if result.OK || h.count() != 1 {
		t.Fatalf("result=%+v calls=%d", result, h.count())
	}
}

func TestStoreManagedFallsBackToBulkPipeline(t *testing.T) {
	h, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "--filter") {
			if hasArg(cmd, "--apply") {
				return proc.Result{Code: 0, Stdout: startedOutput}, nil
			}
			return proc.Result{Code: 0, Stdout: noUpdatesOutput}, nil
		}
		return proc.Result{Code: 0, Stdout: notAProductOutput}, nil
	})
	result, err := src.Upgrade(context.Background(), managedItem, types.UpgradeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Error != "" || !strings.Contains(result.Output, "store-managed component") || !strings.Contains(result.Output, "no longer listed") {
		t.Fatalf("result = %+v", result)
	}
	if result.Command != `store updates --filter "Store Experience Host" --apply` {
		t.Fatalf("command = %q", result.Command)
	}
	want := "update Store Experience Host --apply | updates --filter Store Experience Host --apply | updates --filter Store Experience Host | installed --filter Store Experience Host"
	if got := argsString(h.callArgs()); got != want {
		t.Fatalf("calls = %s", got)
	}
}

func TestBulkFallbackWaitsWhileStillListed(t *testing.T) {
	t.Setenv("UPDATER_STORE_MANAGED_POLL_MS", "1")
	t.Setenv("UPDATER_STORE_MANAGED_TIMEOUT_MS", "5000")
	var mu sync.Mutex
	listings := 0
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: noInstalledOutput}, nil
		}
		if hasArg(cmd, "--filter") {
			if hasArg(cmd, "--apply") {
				return proc.Result{Code: 0, Stdout: startedOutput}, nil
			}
			mu.Lock()
			listings++
			current := listings
			mu.Unlock()
			if current == 1 {
				return proc.Result{Code: 0, Stdout: managedListing}, nil
			}
			return proc.Result{Code: 0, Stdout: noUpdatesOutput}, nil
		}
		return proc.Result{Code: 0, Stdout: notAProductOutput}, nil
	})
	result, _ := src.Upgrade(context.Background(), managedItem, types.UpgradeOptions{})
	if listings != 2 || !result.OK {
		t.Fatalf("listings=%d result=%+v", listings, result)
	}
}

func TestStoreManagedNeverDisappearsBoundedFailure(t *testing.T) {
	t.Setenv("UPDATER_STORE_MANAGED_POLL_MS", "1")
	t.Setenv("UPDATER_STORE_MANAGED_TIMEOUT_MS", "40")
	_, src := newHarness(func(_ context.Context, cmd []string) (proc.Result, error) {
		if hasArg(cmd, "installed") {
			return proc.Result{Code: 0, Stdout: noInstalledOutput}, nil
		}
		if hasArg(cmd, "--filter") {
			if hasArg(cmd, "--apply") {
				return proc.Result{Code: 0, Stdout: startedOutput}, nil
			}
			return proc.Result{Code: 0, Stdout: managedListing}, nil
		}
		return proc.Result{Code: 0, Stdout: notAProductOutput}, nil
	})
	result, _ := src.Upgrade(context.Background(), managedItem, types.UpgradeOptions{})
	if result.OK || !strings.Contains(result.Error, "store-managed component") || !strings.Contains(result.Error, "still listed") {
		t.Fatalf("result = %+v", result)
	}
}

func TestUnrelatedFailureSkipsBulkFallback(t *testing.T) {
	h, src := newHarness(func(context.Context, []string) (proc.Result, error) {
		return proc.Result{Code: 1, Stdout: "❌ Error: something broke\r\n"}, nil
	})
	result, _ := src.Upgrade(context.Background(), managedItem, types.UpgradeOptions{})
	if result.OK || h.count() != 1 {
		t.Fatalf("result=%+v calls=%d", result, h.count())
	}
}
