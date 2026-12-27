package version

import (
	"strconv"
	"strings"
)

// Version is the user-visible version printed by --version. Release builds
// override it with -X updater-charm/internal/version.Version=<VERSION> so the
// same VERSION file also drives the exe's Windows file version.
var Version = "dev"

func WindowsVersion(v string) string {
	release := v
	if index := strings.IndexAny(release, "-+"); index >= 0 {
		release = release[:index]
	}
	parts := strings.Split(release, ".")
	if len(parts) > 4 {
		parts = parts[:4]
	}
	numbers := make([]string, 0, 4)
	for _, part := range parts {
		value, err := strconv.Atoi(part)
		if err != nil || value <= 0 {
			numbers = append(numbers, "0")
			continue
		}
		if value > 0xffff {
			value = 0xffff
		}
		numbers = append(numbers, strconv.Itoa(value))
	}
	for len(numbers) < 4 {
		numbers = append(numbers, "0")
	}
	return strings.Join(numbers, ".")
}
