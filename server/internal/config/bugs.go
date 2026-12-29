package config

import (
	"os"
	"strings"
)

// ActiveBug returns the neutral planted-bug flag (e.g. "b01"), or "" when healthy.
// The testing harness never reads BUG or /api/v1/client-flags (docs/TESTING_GUIDE.md §0.4).
func ActiveBug() string {
	return strings.TrimSpace(os.Getenv("BUG"))
}

// BugActive reports whether the given planted bug flag is enabled.
func BugActive(id string) bool {
	return id != "" && ActiveBug() == id
}
