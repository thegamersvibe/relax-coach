package cfg_test

import "testing"

// A list of adds without a value for them is refused: a silent 1 or 0 would
// change scores without anyone noticing.
func TestAddDamageWeight(t *testing.T) {
	set := func(v any) func(map[string]any) {
		return func(m map[string]any) {
			if v == nil {
				delete(m, "add_damage_weight")
			} else {
				m["add_damage_weight"] = v
			}
		}
	}
	for _, v := range []any{nil, 0, -0.5, 1.1} {
		dir := copyData(t)
		change(t, dir, "scoring.json", set(v))
		refusedField(t, dir, "scoring.json", "add_damage_weight")
	}
	for _, v := range []any{0.01, 0.4, 1} {
		dir := copyData(t)
		change(t, dir, "scoring.json", set(v))
		load(t, dir)
	}
	dir := copyData(t)
	change(t, dir, "scoring.json", set(nil))
	change(t, dir, "encounters-enabled.json", func(m map[string]any) {
		for _, e := range m["encounters"].([]any) {
			delete(e.(map[string]any), "target_rule")
		}
	})
	if c := load(t, dir); c.Scoring.AddDamageWeight != nil {
		t.Error("a value nobody gave")
	}
	c := load(t, copyData(t))
	s := c.Snapshot()
	*s.Scoring.AddDamageWeight = 0.9
	if *c.Scoring.AddDamageWeight != 0.5 {
		t.Error("a snapshot shares the value")
	}
}
