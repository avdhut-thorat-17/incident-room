package freshness

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type fixtureFile struct {
	Evaluate []struct {
		Name     string `json:"name"`
		Source   Source `json:"source"`
		AgeMs    *int64 `json:"ageMs"`
		LinkLost bool   `json:"linkLost"`
		Want     State  `json:"want"`
	} `json:"evaluate"`
	Effective []struct {
		Source     State `json:"source"`
		ViewerLink State `json:"viewerLink"`
		Want       State `json:"want"`
	} `json:"effective"`
}

func TestSharedFixtures(t *testing.T) {
	path := filepath.Join("..", "..", "..", "testdata", "freshness.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read shared fixture: %v", err)
	}
	var fx fixtureFile
	if err := json.Unmarshal(raw, &fx); err != nil {
		t.Fatalf("parse shared fixture: %v", err)
	}

	for _, tc := range fx.Evaluate {
		t.Run(tc.Name, func(t *testing.T) {
			if got := Evaluate(tc.Source, tc.AgeMs, tc.LinkLost); got != tc.Want {
				t.Fatalf("Evaluate(%q, %v, %v) = %q, want %q", tc.Source, tc.AgeMs, tc.LinkLost, got, tc.Want)
			}
		})
	}
	for _, tc := range fx.Effective {
		if got := Effective(tc.Source, tc.ViewerLink); got != tc.Want {
			t.Fatalf("Effective(%q, %q) = %q, want %q", tc.Source, tc.ViewerLink, got, tc.Want)
		}
	}
}
