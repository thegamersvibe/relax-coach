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
