package version

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestWindowsVersionPadsSemver(t *testing.T) {
	if got := WindowsVersion("1.0.0"); got != "1.0.0.0" {
		t.Fatalf("got %q", got)
	}
	if got := WindowsVersion("1.2.3"); got != "1.2.3.0" {
		t.Fatalf("got %q", got)
	}
	if got := WindowsVersion("1.2.3.4"); got != "1.2.3.4" {
		t.Fatalf("got %q", got)
	}
}

func TestWindowsVersionDropsMetadata(t *testing.T) {
	if got := WindowsVersion("2.1.0-beta.3"); got != "2.1.0.0" {
		t.Fatalf("got %q", got)
	}
	if got := WindowsVersion("2.1.0+build.7"); got != "2.1.0.0" {
		t.Fatalf("got %q", got)
	}
}

func TestWindowsVersionTrimsAndClamps(t *testing.T) {
	if got := WindowsVersion("1.2.3.4.5"); got != "1.2.3.4" {
		t.Fatalf("got %q", got)
	}
	if got := WindowsVersion("70000.2.3"); got != "65535.2.3.0" {
		t.Fatalf("got %q", got)
	}
}

func TestCommittedVersionMapsToPlainString(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	version := strings.TrimSpace(string(raw))
	if !regexp.MustCompile(`^\d+\.\d+\.\d+\.\d+$`).MatchString(WindowsVersion(version)) {
		t.Fatalf("bad windows version for %q: %q", version, WindowsVersion(version))
	}
}
