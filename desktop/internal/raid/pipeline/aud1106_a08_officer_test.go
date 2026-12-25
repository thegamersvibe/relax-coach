package pipeline

import (
	"math/big"
	"testing"
)

// The carrier weight is read through the carrier mechanic holding the aura:
// the retired Gharalis entry with Reeking Miasma on the listed pair
// {3345,1328846} (miasmaOnWater), carrier aura 1298627 as before.
func TestA08ExplanationWeights(t *testing.T) {
	const spell = "avoidable_spell_1291088_hits"
	in := gharalisInput(t, gharalisHosted(t, `{"enabled":true,"abilities":[{"encounterId":3339,"spellId":1291088,"enabled":true,"weight":0.25},{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[3344]}`, miasmaOnWater))
	out := map[string]*big.Rat{}
	weighAvoidable(in, 3339, map[string]int64{spell: 3}, out)
	weighAvoidable(in, 3345, map[string]int64{"carrier_aura_1298627_hits": 3}, out)
	weighAvoidable(in, 3344, map[string]int64{"avoidable_spell_1315458_hits": 3}, out)
	for k, want := range map[string]string{spell: "3/4", "carrier_splash_hits": "3/2", "avoidable_spell_1315458_hits": "0"} {
		if out[k] == nil || out[k].RatString() != want {
			t.Errorf("driver %s = %v want %s", k, out[k], want)
		}
	}
}
