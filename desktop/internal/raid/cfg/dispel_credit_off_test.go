package cfg_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestDispelCreditOffValidation(t *testing.T) {
	t.Parallel()
	entry := func(edit func(map[string]any)) []any {
		d := map[string]any{"aura": 801, "removers": []any{802, 803}, "source": map[string]any{"kind": "real_log", "note": "invented"}}
		if edit != nil {
			edit(d)
		}
		return []any{d}
	}
	source := func(k string, v any) func(map[string]any) {
		return func(d map[string]any) { d["source"].(map[string]any)[k] = v }
	}
	for _, tc := range []struct {
		name, field string
		off         []any
	}{
		{"valid", "", entry(nil)},
		{"zero_aura", "[0].aura", entry(func(d map[string]any) { d["aura"] = 0 })},
		{"duplicate_aura", "[1].aura", append(entry(nil), entry(nil)...)},
		{"no_removers", "[0].removers", entry(func(d map[string]any) { d["removers"] = []any{} })},
		{"zero_remover", "[0].removers", entry(func(d map[string]any) { d["removers"] = []any{802, 0} })},
		{"duplicate_remover", "[0].removers", entry(func(d map[string]any) { d["removers"] = []any{802, 802} })},
		{"wrong_kind", "[0].source.kind", entry(source("kind", "forever_source"))},
		{"blank_note", "[0].source.note", entry(source("note", " "))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "encounters-enabled.json", func(d map[string]any) {
				r := carrierRule()
				r["dispel_credit_off"] = tc.off
				d["encounters"] = []any{r}
			})
			if tc.field != "" {
				refusedField(t, dir, "encounters-enabled.json", "encounters[0].dispel_credit_off"+tc.field)
				return
			}
			want := []cfg.DispelCreditOff{{Aura: 801, Removers: []int64{802, 803}, Source: cfg.SpellSource{Kind: "real_log", Note: "invented"}}}
			c := load(t, dir)
			e, _ := c.Encounter(77)
			if !reflect.DeepEqual(e.DispelCreditOff, want) {
				t.Fatalf("loaded %+v", e.DispelCreditOff)
			}
			// A caller's edit never reaches the config.
			e.DispelCreditOff[0].Aura, e.DispelCreditOff[0].Removers[0] = 1, 1
			if again, _ := c.Encounter(77); !reflect.DeepEqual(again.DispelCreditOff, want) {
				t.Fatalf("shared with the caller: %+v", again.DispelCreditOff)
			}
		})
	}
}

// Shipped: Abolish Disease on Mycosis at Ancient of Decay, and nothing else.
func TestShippedDispelCreditOff(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Encounters.Encounters {
		if e.ID != 3344 {
			if len(e.DispelCreditOff) != 0 {
				t.Errorf("%d: %+v", e.ID, e.DispelCreditOff)
			}
			continue
		}
		if len(e.DispelCreditOff) != 1 || e.DispelCreditOff[0].Aura != 1258971 || !reflect.DeepEqual(e.DispelCreditOff[0].Removers, []int64{552}) {
			t.Errorf("3344: %+v", e.DispelCreditOff)
		}
	}
}
