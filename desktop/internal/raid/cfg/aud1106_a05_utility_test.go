package cfg_test

import (
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// A hosted switch may turn Utility off, but may not rescue an unsafe base.
func checkA05Refusal(t *testing.T, dir string, keys ...string) {
	t.Helper()
	doc := healerDocument(t, `{"utility":{"enabled":false}}`)
	for _, hosted := range []bool{false, true} {
		var err error
		if hosted {
			_, err = cfg.LoadHostedFS(os.DirFS(dir), doc)
		} else {
			_, err = cfg.Load(dir)
		}
		for _, key := range keys {
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("hosted=%v: need refusal naming %q, got %v", hosted, key, err)
				break
			}
		}
	}
}

func TestA05UtilityLoader(t *testing.T) {
	t.Parallel()
	load(t, seedDir)
	for _, role := range []string{"healer", "tank", "dps"} {
		t.Run(role, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "scoring.json", func(d map[string]any) {
				parts := d["core_parts"].(map[string]any)
				parts[role] = append(parts[role].([]any), "utility")
			})
			checkA05Refusal(t, dir, "core_parts."+role, "utility")
		})
	}
	t.Run("generic", func(t *testing.T) {
		dir := copyValidationData(t)
		change(t, dir, "scoring.json", func(d map[string]any) {
			d["measure_weights"].(map[string]any)["utility"] = map[string]int{"dispels": 100}
		})
		checkA05Refusal(t, dir, "measure_weights.utility")
	})
}
