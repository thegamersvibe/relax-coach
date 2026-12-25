package cfg_test

import "testing"

func TestA05RecoveryLoader(t *testing.T) {
	t.Parallel()
	dir := copyData(t)
	change(t, dir, "healer-support.json", func(d map[string]any) {
		d["mana_recovery"] = []any{
			map[string]any{"id": "first", "name": "First", "spell_ids": []int{900001, 900002}, "item_ids": []int{}, "cooldown_ms": 1000},
			map[string]any{"id": "second", "name": "Second", "spell_ids": []int{900003, 900002}, "item_ids": []int{}, "cooldown_ms": 2000},
		}
	})
	checkA05Refusal(t, dir, "mana_recovery[1].spell_ids", "900002", "first", "second")
}
