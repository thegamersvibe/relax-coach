package raidrules

import "testing"

func TestA05AppRecovery(t *testing.T) {
	checkA05App(t, "healer-support.json", "mana_recovery[1].spell_ids", func(d map[string]any) {
		groups := d["mana_recovery"].([]any)
		second := groups[1].(map[string]any)
		second["spell_ids"] = groups[0].(map[string]any)["spell_ids"]
	})
}
