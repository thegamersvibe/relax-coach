package cfg_test

import (
	"testing"
)

func carrierRule() map[string]any {
	r := syntheticRule()
	r["mechanics"] = append(r["mechanics"].([]any), map[string]any{"id": "synthetic_carrier", "spell": map[string]any{"name": "Synthetic splash"}, "avoidable": false, "roles": []any{},
		"affected_players": "players near the synthetic carrier", "valid_response": "the carrier leaves the group",
		"evidence_source": map[string]any{"kind": "real_log", "note": "synthetic fixture standing in for validated log evidence"},
		"charge":          "carrier", "carrier_aura": 501, "carrier_spell_ids": []any{502, 503}, "grace_ms": 3000, "linger_ms": 0, "max_charge_per_application": 5})
	r["threat_reset_spell_ids"] = []any{601}
	r["threat_reset_ms"] = 3000
	return r
}

// Carrier mechanics carry every carrier field and are never avoidable per
// spell id; no other mechanic carries one; threat-reset ids come with their
// positive window or not at all.
func TestCarrierAndThreatResetRules(t *testing.T) {
	t.Parallel()
	carrier := func(edit func(map[string]any)) func(map[string]any) {
		return func(r map[string]any) { edit(r["mechanics"].([]any)[1].(map[string]any)) }
	}
	plain := func(edit func(map[string]any)) func(map[string]any) {
		return func(r map[string]any) { edit(r["mechanics"].([]any)[0].(map[string]any)) }
	}
	for _, tc := range []struct {
		name, field string
		edit        func(map[string]any)
	}{
		{"avoidable_carrier", "mechanics[1].avoidable", carrier(func(m map[string]any) { m["avoidable"] = true })},
		{"no_aura", "mechanics[1].carrier_aura", carrier(func(m map[string]any) { delete(m, "carrier_aura") })},
		{"negative_aura", "mechanics[1].carrier_aura", carrier(func(m map[string]any) { m["carrier_aura"] = -1 })},
		{"no_ids", "mechanics[1].carrier_spell_ids", carrier(func(m map[string]any) { m["carrier_spell_ids"] = []any{} })},
		{"zero_id", "mechanics[1].carrier_spell_ids", carrier(func(m map[string]any) { m["carrier_spell_ids"] = []any{502, 0} })},
		{"duplicate_id", "mechanics[1].carrier_spell_ids", carrier(func(m map[string]any) { m["carrier_spell_ids"] = []any{502, 502} })},
		{"no_grace", "mechanics[1].grace_ms", carrier(func(m map[string]any) { delete(m, "grace_ms") })},
		{"negative_grace", "mechanics[1].grace_ms", carrier(func(m map[string]any) { m["grace_ms"] = -1 })},
		{"no_linger", "mechanics[1].linger_ms", carrier(func(m map[string]any) { delete(m, "linger_ms") })},
		{"negative_linger", "mechanics[1].linger_ms", carrier(func(m map[string]any) { m["linger_ms"] = -1 })},
		{"zero_cap", "mechanics[1].max_charge_per_application", carrier(func(m map[string]any) { m["max_charge_per_application"] = 0 })},
		{"unknown_charge", "mechanics[1].charge", carrier(func(m map[string]any) { m["charge"] = "splash" })},
		{"aura_without_charge", "mechanics[0].charge", plain(func(m map[string]any) { m["carrier_aura"] = 501 })},
		{"ids_without_charge", "mechanics[0].charge", plain(func(m map[string]any) { m["carrier_spell_ids"] = []any{502} })},
		{"grace_without_charge", "mechanics[0].charge", plain(func(m map[string]any) { m["grace_ms"] = 0 })},
		{"linger_without_charge", "mechanics[0].charge", plain(func(m map[string]any) { m["linger_ms"] = 0 })},
		{"cap_without_charge", "mechanics[0].charge", plain(func(m map[string]any) { m["max_charge_per_application"] = 1 })},
		{"reset_without_window", "threat_reset_spell_ids", func(r map[string]any) { delete(r, "threat_reset_ms") }},
		{"window_without_reset", "threat_reset_spell_ids", func(r map[string]any) { delete(r, "threat_reset_spell_ids") }},
		{"zero_window", "threat_reset_spell_ids", func(r map[string]any) { r["threat_reset_ms"] = 0 }},
		{"zero_reset_id", "threat_reset_spell_ids", func(r map[string]any) { r["threat_reset_spell_ids"] = []any{0} }},
		{"duplicate_reset_id", "threat_reset_spell_ids", func(r map[string]any) { r["threat_reset_spell_ids"] = []any{601, 601} }},
		{"reaction_on_carrier", "mechanics[1].reaction_ms", carrier(func(m map[string]any) { m["reaction_ms"] = 2000 })},
		{"zero_reaction", "mechanics[0].reaction_ms", plain(func(m map[string]any) { m["reaction_ms"] = 0 })},
		{"reaction_not_avoidable", "mechanics[0].reaction_ms", plain(func(m map[string]any) { m["reaction_ms"] = 2000; m["avoidable"] = false })},
		{"exempt_on_carrier", "mechanics[1].exempt_aura", carrier(func(m map[string]any) { m["exempt_aura"] = 701; m["exempt_after_ms"] = 1500 })},
		{"exempt_aura_without_window", "mechanics[0].exempt_aura", plain(func(m map[string]any) { m["exempt_aura"] = 701 })},
		{"exempt_window_without_aura", "mechanics[0].exempt_aura", plain(func(m map[string]any) { m["exempt_after_ms"] = 1500 })},
		{"negative_exempt_aura", "mechanics[0].exempt_aura", plain(func(m map[string]any) { m["exempt_aura"] = -1; m["exempt_after_ms"] = 1500 })},
		{"negative_exempt_window", "mechanics[0].exempt_after_ms", plain(func(m map[string]any) { m["exempt_aura"] = 701; m["exempt_after_ms"] = -1 })},
		{"valid_admission", "", plain(func(m map[string]any) { m["reaction_ms"] = 2000; m["exempt_aura"] = 701; m["exempt_after_ms"] = 0 })},
		{"min_reaction_without_reaction", "mechanics[0].min_reaction_ms", plain(func(m map[string]any) { m["min_reaction_ms"] = 500 })},
		{"zero_min_reaction", "mechanics[0].min_reaction_ms", plain(func(m map[string]any) { m["reaction_ms"] = 2000; m["min_reaction_ms"] = 0 })},
		{"min_reaction_above_reaction", "mechanics[0].min_reaction_ms", plain(func(m map[string]any) { m["reaction_ms"] = 2000; m["min_reaction_ms"] = 2001 })},
		{"lock_without_window", "mechanics[0].lock_auras", plain(func(m map[string]any) { m["lock_auras"] = []any{777} })},
		{"lock_window_without_auras", "mechanics[0].lock_auras", plain(func(m map[string]any) { m["lock_after_ms"] = 1500 })},
		{"lock_duplicate_ids", "mechanics[0].lock_auras", plain(func(m map[string]any) { m["lock_auras"] = []any{777, 777}; m["lock_after_ms"] = 1500 })},
		{"lock_not_avoidable", "mechanics[0].lock_auras", plain(func(m map[string]any) {
			m["avoidable"] = false
			m["lock_auras"] = []any{777}
			m["lock_after_ms"] = 1500
		})},
		{"negative_lock_window", "mechanics[0].lock_after_ms", plain(func(m map[string]any) { m["lock_auras"] = []any{777}; m["lock_after_ms"] = -1 })},
		{"valid_locks", "", plain(func(m map[string]any) {
			m["reaction_ms"] = 2000
			m["min_reaction_ms"] = 2000
			m["lock_auras"] = []any{777}
			m["lock_after_ms"] = 0
		})},
		{"valid_carrier_locks", "", carrier(func(m map[string]any) { m["lock_auras"] = []any{777}; m["lock_after_ms"] = 1500 })},
		{"valid_no_cap", "", carrier(func(m map[string]any) { m["max_charge_per_application"] = nil })},
		{"valid_no_reset", "", func(r map[string]any) { delete(r, "threat_reset_spell_ids"); delete(r, "threat_reset_ms") }},
		{"valid_zero_grace", "", carrier(func(m map[string]any) { m["grace_ms"] = 0 })},
		{"valid", "", func(map[string]any) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "encounters-enabled.json", func(d map[string]any) { r := carrierRule(); tc.edit(r); d["encounters"] = []any{r} })
			if tc.field == "" {
				c := load(t, dir)
				e, ok := c.Encounter(77)
				if !ok || len(e.Mechanics) != 2 || e.Mechanics[1].Charge != "carrier" {
					t.Fatalf("loaded %+v", e)
				}
				return
			}
			refusedField(t, dir, "encounters-enabled.json", "encounters[0]."+tc.field)
		})
	}
}

// Encounter returns a detached copy: editing its carrier and threat-reset
// fields never reaches the snapshot.
func TestEncounterCopiesCarrierFields(t *testing.T) {
	t.Parallel()
	dir := copyValidationData(t)
	change(t, dir, "encounters-enabled.json", func(d map[string]any) { d["encounters"] = []any{carrierRule()} })
	c := load(t, dir)
	e, _ := c.Encounter(77)
	m := &e.Mechanics[1]
	m.CarrierSpellIDs[0], *m.GraceMs, *m.LingerMs, *m.MaxChargePerApplication = 9, 9, 9, 9
	e.ThreatResetSpellIDs[0], *e.ThreatResetMs = 9, 9
	again, _ := c.Encounter(77)
	got := again.Mechanics[1]
	if got.CarrierSpellIDs[0] != 502 || *got.GraceMs != 3000 || *got.LingerMs != 0 || *got.MaxChargePerApplication != 5 || again.ThreatResetSpellIDs[0] != 601 || *again.ThreatResetMs != 3000 {
		t.Fatalf("snapshot changed: %+v %+v", got, again)
	}
}

// Encounter returns a detached copy of the per-hit admission fields too.
func TestEncounterCopiesAdmissionFields(t *testing.T) {
	t.Parallel()
	dir := copyValidationData(t)
	change(t, dir, "encounters-enabled.json", func(d map[string]any) {
		r := carrierRule()
		m := r["mechanics"].([]any)[0].(map[string]any)
		m["reaction_ms"], m["exempt_aura"], m["exempt_after_ms"] = 2000, 701, 1500
		d["encounters"] = []any{r}
	})
	c := load(t, dir)
	e, _ := c.Encounter(77)
	if m := e.Mechanics[0]; m.ReactionMs == nil || *m.ReactionMs != 2000 || m.ExemptAura != 701 || m.ExemptAfterMs == nil || *m.ExemptAfterMs != 1500 {
		t.Fatalf("loaded %+v", m)
	}
	*e.Mechanics[0].ReactionMs, *e.Mechanics[0].ExemptAfterMs = 9, 9
	again, _ := c.Encounter(77)
	if m := again.Mechanics[0]; *m.ReactionMs != 2000 || *m.ExemptAfterMs != 1500 {
		t.Fatalf("snapshot changed: %+v", m)
	}
}
