package raidworker

import "testing"

func TestA05WorkerRecovery(t *testing.T) {
	checkA05Worker(t, "healer-support.json", func(d map[string]any) {
		groups := d["mana_recovery"].([]any)
		second := groups[1].(map[string]any)
		second["spell_ids"] = groups[0].(map[string]any)["spell_ids"]
	})
}
