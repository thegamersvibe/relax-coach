package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Forever raids have no world buffs: the raid-buff list holds class buffs only.
func TestRaidBuffSeedHasNoWorldBuffs(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join(seedDir, "raid-buffs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Entries []struct {
			Category string `json:"category"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Entries) == 0 {
		t.Fatal("no raid buffs")
	}
	for i, e := range doc.Entries {
		if e.Category != "class" {
			t.Errorf("entries[%d]: category %q, want class", i, e.Category)
		}
	}
}
