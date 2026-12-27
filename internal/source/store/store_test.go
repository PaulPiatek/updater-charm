package store

import (
	"strings"
	"testing"
)

const (
	bAnsi = "\x1b[38;5;238m"
	hAnsi = "\x1b[38;5;189m"
	dAnsi = "\x1b[38;5;8m"
	zAnsi = "\x1b[0m"
)

var realUpdatesSample = "Checking for updates…\r\n" +
	"\r\n" +
	dAnsi + "── " + zAnsi + "\x1b[38;5;69mUpdates available (1 found)" + zAnsi + dAnsi + " ─────────────────────────────────────────────────" + zAnsi + "\r\n" +
	"\r\n" +
	hAnsi + "Store-managed update available" + zAnsi + "\r\n" +
	dAnsi + "This Store app update can be installed immediately." + zAnsi + "\r\n" +
	bAnsi + "┌──────────────────┬───────────────────────┬──────────────┬────────────┐" + zAnsi + "\r\n" +
	bAnsi + "│" + zAnsi + " " + hAnsi + "Name" + zAnsi + "             " + bAnsi + "│" + zAnsi + " " + hAnsi + "Publisher" + zAnsi + "             " + bAnsi + "│" + zAnsi + " " + hAnsi + "Version" + zAnsi + "      " + bAnsi + "│" + zAnsi + " " + hAnsi + "Date" + zAnsi + "       " + bAnsi + "│" + zAnsi + "\r\n" +
	bAnsi + "├──────────────────┼───────────────────────┼──────────────┼────────────┤" + zAnsi + "\r\n" +
	bAnsi + "│" + zAnsi + " Windows Terminal " + bAnsi + "│" + zAnsi + " Microsoft Corporation " + bAnsi + "│" + zAnsi + " 1.24.11321.0 " + bAnsi + "│" + zAnsi + " 2026-10-01 " + bAnsi + "│" + zAnsi + "\r\n" +
	bAnsi + "└──────────────────┴───────────────────────┴──────────────┴────────────┘" + zAnsi + "\r\n" +
	"\r\n" +
	"Would you like to install the 1 Store update(s) now? \x1b[38;5;12m[y/n]" + zAnsi + " \x1b[38;5;2m(y)" + zAnsi + ": \r\n" +
	dAnsi + "Failed to read input in non-interactive mode." + zAnsi + "\r\n"

var installedSample = bAnsi + "┌──────────────────────┬─────────────────────┬────────────────────┬────────────┐" + zAnsi + "\r\n" +
	bAnsi + "│" + zAnsi + " " + hAnsi + "Name" + zAnsi + "                 " + bAnsi + "│" + zAnsi + " " + hAnsi + "Publisher" + zAnsi + "           " + bAnsi + "│" + zAnsi + " " + hAnsi + "Version" + zAnsi + "            " + bAnsi + "│" + zAnsi + " " + hAnsi + "Date" + zAnsi + "       " + bAnsi + "│" + zAnsi + "\r\n" +
	bAnsi + "├──────────────────────┼─────────────────────┼────────────────────┼────────────┤" + zAnsi + "\r\n" +
	bAnsi + "│" + zAnsi + " App Installer        " + bAnsi + "│" + zAnsi + " Microsoft           " + bAnsi + "│" + zAnsi + " 1.29.380.0         " + bAnsi + "│" + zAnsi + " 2026-09-18 " + bAnsi + "│" + zAnsi + "\r\n" +
	bAnsi + "│" + zAnsi + "                      " + bAnsi + "│" + zAnsi + " Corporation         " + bAnsi + "│" + zAnsi + "                    " + bAnsi + "│" + zAnsi + "            " + bAnsi + "│" + zAnsi + "\r\n" +
	bAnsi + "│" + zAnsi + " Spotify              " + bAnsi + "│" + zAnsi + " Spotify AB          " + bAnsi + "│" + zAnsi + " 1.2.3              " + bAnsi + "│" + zAnsi + " 2026-01-01 " + bAnsi + "│" + zAnsi + "\r\n" +
	bAnsi + "└──────────────────────┴─────────────────────┴────────────────────┴────────────┘" + zAnsi

func cells(values ...string) string {
	return bAnsi + "│" + zAnsi + " " + strings.Join(values, " "+bAnsi+"│"+zAnsi+" ") + " " + bAnsi + "│" + zAnsi
}

func headerRow(names ...string) string {
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = bAnsi + "│" + zAnsi + " " + hAnsi + name + zAnsi
	}
	return bAnsi + "┌────┐" + zAnsi + "\r\n" + strings.Join(parts, " ") + "\r\n" + bAnsi + "├────┤" + zAnsi
}

func TestStripAnsi(t *testing.T) {
	if got := StripAnsi("\x1b[38;5;8mNo updates found.\x1b[0m"); got != "No updates found." {
		t.Fatalf("got %q", got)
	}
}

func TestResultHeuristics(t *testing.T) {
	if !LooksSucceeded("✅ Installed Windows Terminal") || !LooksSucceeded("App updated") {
		t.Fatal("expected success")
	}
	for _, text := range []string{"❌ Cancelled", "Unknown parameter(s): --nope", "The app was not found"} {
		if !LooksFailed(text) {
			t.Fatalf("expected failure for %q", text)
		}
	}
	if LooksFailed("✅ Installed") {
		t.Fatal("plain success read as failure")
	}
}

func TestParseRealUpdatesSample(t *testing.T) {
	items := ParseStoreUpdates(realUpdatesSample, nil)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	item := items[0]
	if item.ID != "store:Windows Terminal" || item.Source != "store" || item.Name != "Windows Terminal" || item.Current != "1.24.11321.0" || item.Latest != "update" {
		t.Fatalf("item = %+v", item)
	}
}

func TestParseInstalledSampleWrappedPublisher(t *testing.T) {
	items := ParseStoreUpdates(installedSample, nil)
	if len(items) != 2 || items[0].Name != "App Installer" || items[1].Name != "Spotify" {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Current != "1.29.380.0" || items[0].Latest != "update" {
		t.Fatalf("first = %+v", items[0])
	}
}

func TestJoinsWrappedName(t *testing.T) {
	sample := headerRow("Name", "Publisher", "Version") + "\r\n" +
		cells("English (United", "Microsoft", "10.0.1") + "\r\n" +
		cells("Kingdom) Pack", "Corporation", "") + "\r\n"
	items := ParseStoreUpdates(sample, nil)
	if len(items) != 1 || items[0].Name != "English (United Kingdom) Pack" || items[0].Current != "10.0.1" {
		t.Fatalf("items = %+v", items)
	}
}

func TestHandlesMultipleTables(t *testing.T) {
	sample := headerRow("Name", "Version") + "\r\n" +
		cells("One", "1.0") + "\r\n" +
		headerRow("Name", "Version") + "\r\n" +
		cells("Two", "2.0") + "\r\n"
	items := ParseStoreUpdates(sample, nil)
	if len(items) != 2 || items[0].Name != "One" || items[1].Name != "Two" {
		t.Fatalf("items = %+v", items)
	}
}

func TestAvailableColumnAndUpToDateAndID(t *testing.T) {
	sample := headerRow("Name", "Version", "Available") + "\r\n" + cells("Spotify", "1.2.3", "1.2.4") + "\r\n"
	items := ParseStoreUpdates(sample, nil)
	if len(items) != 1 || items[0].Current != "1.2.3" || items[0].Latest != "1.2.4" {
		t.Fatalf("items = %+v", items)
	}

	skipSample := headerRow("Name", "State") + "\r\n" +
		cells("Calculator", "Up to date") + "\r\n" +
		cells("Photos", "Update available") + "\r\n"
	skipped := ParseStoreUpdates(skipSample, nil)
	if len(skipped) != 1 || skipped[0].Name != "Photos" {
		t.Fatalf("skipped = %+v", skipped)
	}

	idSample := headerRow("Name", "Id", "Available") + "\r\n" + cells("Visual Studio Code", "9NCBCSZSJRSB", "1.2.4") + "\r\n"
	withID := ParseStoreUpdates(idSample, nil)
	if len(withID) != 1 || withID[0].Meta["storeId"] != "9NCBCSZSJRSB" {
		t.Fatalf("withID = %+v", withID)
	}
}

func TestEmptyOrNoTable(t *testing.T) {
	if items := ParseStoreUpdates("Checking for updates…\r\n\r\nNo updates found.", nil); len(items) != 0 {
		t.Fatalf("items = %+v", items)
	}
	if items := ParseStoreUpdates("", nil); len(items) != 0 {
		t.Fatalf("items = %+v", items)
	}
}
