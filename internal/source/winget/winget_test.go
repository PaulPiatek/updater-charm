package winget

import (
	"strings"
	"testing"
)

const sample = "Name                    Id                     Version         Available     Source\r\n" +
	"-----------------------------------------------------------------------------------\r\n" +
	"Rockstar Games Launcher RockstarGames.Launcher 1.0.108.2970    1.0.109.3031  winget\r\n" +
	"Ubisoft Connect         Ubisoft.Connect        < 173.1.0.13333 173.1.0.13333 winget\r\n" +
	"2 upgrades available.\r\n" +
	"3 package(s) have version numbers that cannot be determined. Use --include-unknown to see all results.\r\n"

func TestParsesFixedWidthTable(t *testing.T) {
	items := ParseWingetUpgrade(sample)
	if len(items) != 2 {
		t.Fatalf("items = %d: %+v", len(items), items)
	}
	first := items[0]
	if first.ID != "winget:RockstarGames.Launcher" || first.Source != "winget" || first.Name != "Rockstar Games Launcher" || first.Current != "1.0.108.2970" || first.Latest != "1.0.109.3031" {
		t.Fatalf("first = %+v", first)
	}
	if first.Meta["packageSource"] != "winget" || first.Meta["wingetId"] != "RockstarGames.Launcher" {
		t.Fatalf("first meta = %+v", first.Meta)
	}
	second := items[1]
	if second.ID != "winget:Ubisoft.Connect" || second.Name != "Ubisoft Connect" || second.Current != "< 173.1.0.13333" || second.Latest != "173.1.0.13333" {
		t.Fatalf("second = %+v", second)
	}
}

func TestIgnoresFooterLines(t *testing.T) {
	items := ParseWingetUpgrade(sample)
	for _, item := range items {
		if strings.Contains(item.Name, "available") || strings.Contains(item.Name, "package(s)") {
			t.Fatalf("footer parsed as item: %+v", item)
		}
	}
}

func TestNoTableReturnsEmpty(t *testing.T) {
	if items := ParseWingetUpgrade("No installed package found matching input criteria."); len(items) != 0 {
		t.Fatalf("got %+v", items)
	}
	if items := ParseWingetUpgrade(""); len(items) != 0 {
		t.Fatalf("got %+v", items)
	}
}
