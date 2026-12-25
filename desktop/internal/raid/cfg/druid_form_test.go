package cfg_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// 1.9.12 bear lookup: the druid form auras and form-only abilities live in
// specs.json "druid_forms", the decision numbers in scoring.json
// "druid_form". Both load, and a bad value fails closed.

// druidRules returns the shipped rules as raw JSON objects, keyed by file name.
func druidRules(t *testing.T) map[string]map[string]any {
	t.Helper()
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]any{}
	for _, name := range names {
		if filepath.Base(name) == "baseline-forever.json" {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var v map[string]any
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(name)] = v
	}
	return out
}

// sampleRules is the class sample in the same form.
func sampleRules(t *testing.T) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for name, f := range sampleConfig(t) {
		var v map[string]any
		if err := json.Unmarshal(f.Data, &v); err != nil {
			t.Fatal(err)
		}
		out[name] = v
	}
	return out
}

func loadDruidRules(t *testing.T, rules map[string]map[string]any) error {
	t.Helper()
	files := fstest.MapFS{}
	for name, v := range rules {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: b}
	}
	_, err := cfg.LoadFS(files)
	return err
}

func ids(v any) []int64 {
	var out []int64
	for _, x := range v.([]any) {
		out = append(out, int64(x.(float64)))
	}
	return out
}

func TestDruidForm_RulesValidate(t *testing.T) {
	t.Parallel()
	rules := druidRules(t)
	forms, ok := rules["specs.json"]["druid_forms"].(map[string]any)
	if !ok {
		t.Fatal("specs.json: no druid_forms")
	}
	policy, ok := rules["scoring.json"]["druid_form"].(map[string]any)
	if !ok {
		t.Fatal("scoring.json: no druid_form")
	}
	// The spec's lists, observed against the aura state on both real nights.
	want := map[string]map[string][]int64{
		"bear": {"auras": {5487, 9634}, "abilities": {9881, 9908, 1235827, 1238070, 6795, 9898, 22842, 8983, 5209}},
		"cat":  {"auras": {768}, "abilities": {9850, 9830, 9904, 1322605, 9896, 22829, 9913, 9821, 1850, 9867, 9827}},
	}
	if len(forms) != len(want) {
		t.Fatalf("druid_forms keys %v", forms)
	}
	for form, lists := range want {
		got, ok := forms[form].(map[string]any)
		if !ok || len(got) != len(lists) {
			t.Fatalf("druid_forms.%s: %v", form, forms[form])
		}
		for key, w := range lists {
			if g := ids(got[key]); !reflect.DeepEqual(g, w) {
				t.Fatalf("druid_forms.%s.%s = %v, want %v", form, key, g, w)
			}
		}
	}
	if policy["min_form_share"] != 0.5 || policy["dominant_share"] != 0.8 || len(policy) != 2 {
		t.Fatalf("druid_form = %v", policy)
	}
	if err := loadDruidRules(t, rules); err != nil {
		t.Fatalf("shipped rules refused: %v", err)
	}

	for _, tc := range []struct {
		name   string
		mutate func(r map[string]map[string]any)
		err    string
	}{
		{"empty bear abilities", func(r map[string]map[string]any) {
			r["specs.json"]["druid_forms"].(map[string]any)["bear"].(map[string]any)["abilities"] = []any{}
		}, "druid_forms"},
		{"empty cat auras", func(r map[string]map[string]any) {
			r["specs.json"]["druid_forms"].(map[string]any)["cat"].(map[string]any)["auras"] = []any{}
		}, "druid_forms"},
		{"id in both forms", func(r map[string]map[string]any) {
			cat := r["specs.json"]["druid_forms"].(map[string]any)["cat"].(map[string]any)
			cat["abilities"] = append(cat["abilities"].([]any), float64(9881))
		}, "druid_forms"},
		{"aura of one form is the other's ability", func(r map[string]map[string]any) {
			cat := r["specs.json"]["druid_forms"].(map[string]any)["cat"].(map[string]any)
			cat["abilities"] = append(cat["abilities"].([]any), float64(9634))
		}, "druid_forms"},
		{"duplicate id", func(r map[string]map[string]any) {
			bear := r["specs.json"]["druid_forms"].(map[string]any)["bear"].(map[string]any)
			bear["auras"] = append(bear["auras"].([]any), float64(5487))
		}, "druid_forms"},
		{"non-positive id", func(r map[string]map[string]any) {
			bear := r["specs.json"]["druid_forms"].(map[string]any)["bear"].(map[string]any)
			bear["abilities"] = append(bear["abilities"].([]any), float64(0))
		}, "druid_forms"},
		{"missing cat", func(r map[string]map[string]any) {
			delete(r["specs.json"]["druid_forms"].(map[string]any), "cat")
		}, "cat"},
		{"min_form_share 0", func(r map[string]map[string]any) {
			r["scoring.json"]["druid_form"].(map[string]any)["min_form_share"] = 0
		}, "druid_form"},
		{"min_form_share above 1", func(r map[string]map[string]any) {
			r["scoring.json"]["druid_form"].(map[string]any)["min_form_share"] = 1.01
		}, "druid_form"},
		{"dominant_share 0.5", func(r map[string]map[string]any) {
			r["scoring.json"]["druid_form"].(map[string]any)["dominant_share"] = 0.5
		}, "druid_form"},
		{"dominant_share above 1", func(r map[string]map[string]any) {
			r["scoring.json"]["druid_form"].(map[string]any)["dominant_share"] = 1.01
		}, "druid_form"},
	} {
		r := sampleRules(t)
		tc.mutate(r)
		err := loadDruidRules(t, r)
		if err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Fatalf("%s: want a load error naming %q, got %v", tc.name, tc.err, err)
		}
	}

	// The edges themselves load: min_form_share 1, dominant_share 1.
	r := sampleRules(t)
	r["scoring.json"]["druid_form"] = map[string]any{"min_form_share": 1, "dominant_share": 1}
	if err := loadDruidRules(t, r); err != nil {
		t.Fatalf("edge values refused: %v", err)
	}
}
