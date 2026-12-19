package raidrules

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkA05App(t *testing.T, file, key string, edit func(map[string]any)) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, embedded); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "raid_rules", file)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err = json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	edit(d)
	b, err = json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	hosted := filepath.Join(t.TempDir(), hostedRulesName)
	writeFile(t, hosted, rulesGolden(t))
	for _, rules := range []func() (string, error){nil, rulesAt(hosted)} {
		_, err := cachedWithRules(os.DirFS(dir), nil, rules)()
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("hosted=%v: want %s refusal, got %v", rules != nil, key, err)
		}
	}
}

func TestA05AppUtility(t *testing.T) {
	for _, role := range []string{"healer", "tank", "dps"} {
		t.Run(role, func(t *testing.T) {
			checkA05App(t, "scoring.json", "core_parts."+role, func(d map[string]any) {
				parts := d["core_parts"].(map[string]any)
				parts[role] = append(parts[role].([]any), "utility")
			})
		})
	}
	t.Run("generic", func(t *testing.T) {
		checkA05App(t, "scoring.json", "measure_weights.utility", func(d map[string]any) {
			d["measure_weights"].(map[string]any)["utility"] = map[string]int{"dispels": 100}
		})
	})
}
