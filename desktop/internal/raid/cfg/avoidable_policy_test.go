package cfg_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestHostedAvoidableLoadedPolicy(t *testing.T) {
	t.Parallel()
	section := `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5},{"encounterId":3337,"spellId":1250494,"enabled":false,"weight":0.75}],"progressBosses":[3337]}`
	c := hostedConfig(t, avoidableDocument(t, section))
	for _, tc := range []struct {
		enc, spell int64
		weight     float64
		note       string
	}{
		{3345, 1328846, 0.5, "weight 0.5 set by officers"},
		{3337, 1250494, 0, "turned off by officers (progress boss)"},
		{3337, 1250396, 0, "turned off by officers (progress boss)"},
		{3345, 1298630, 1, ""},
		{3345, 1250494, 1, ""}, // exact pair, not a spell-only lookup
	} {
		for _, view := range []*cfg.Config{c, func() *cfg.Config { s := c.Snapshot(); return &s }()} {
			w, note := view.AvoidableAdjustment(tc.enc, tc.spell)
			if w != tc.weight || note != tc.note {
				t.Fatalf("policy %d/%d: %v %q", tc.enc, tc.spell, w, note)
			}
		}
	}
	global := hostedConfig(t, avoidableDocument(t, strings.Replace(section, `"enabled":true`, `"enabled":false`, 1)))
	if w, n := global.AvoidableAdjustment(3337, 1250494); w != 0 || n != "turned off by officers (global)" {
		t.Fatalf("global precedence: %v %q", w, n)
	}
	base := hostedConfig(t, hostedFixture(t, "raid-prep-rules-v1.json"))
	if !reflect.DeepEqual(c.Encounters, base.Encounters) || !reflect.DeepEqual(c.Scoring, base.Scoring) || c.ConfigVersion() != base.ConfigVersion() {
		t.Fatal("policy changed original mechanics, scoring settings, or revision")
	}
}

// A pair the loaded bundle does not have drops that entry, never the document:
// the officers' other rules and the rest of the policy still apply.
func TestHostedAvoidableStaleBundleDropsEntry(t *testing.T) {
	t.Parallel()
	files := fstest.MapFS{}
	entries, err := fs.ReadDir(shippedRules, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := fs.ReadFile(shippedRules, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name()] = &fstest.MapFile{Data: b}
	}
	var encounters cfg.Encounters
	if err := json.Unmarshal(files["encounters-enabled.json"].Data, &encounters); err != nil {
		t.Fatal(err)
	}
	for i := range encounters.Encounters {
		if encounters.Encounters[i].ID == 3345 {
			encounters.Encounters[i].Mechanics = []cfg.Mechanic{}
		}
	}
	raw, err := json.Marshal(encounters)
	if err != nil {
		t.Fatal(err)
	}
	files["encounters-enabled.json"] = &fstest.MapFile{Data: raw}
	if _, err = cfg.LoadFS(files); err != nil {
		t.Fatalf("stale bundle itself must remain valid: %v", err)
	}
	doc := avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false},{"encounterId":3337,"spellId":1250494,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	c, err := cfg.LoadHostedFS(files, doc)
	if err != nil || !c.RulesSource().Hosted {
		t.Fatalf("document refused over a stale avoidable entry: %v", err)
	}
	if got, want := c.HostedAvoidableDropped(), []cfg.HostedRefusal{{Reason: "unknown_avoidable_spell", Path: "$.avoidable.abilities[0].spellId"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("dropped %+v, want %+v", got, want)
	}
	if w, n := c.AvoidableAdjustment(3337, 1250494); w != 0.5 || n != "weight 0.5 set by officers" {
		t.Fatalf("kept entry not applied: %v %q", w, n)
	}
	if w, n := c.AvoidableAdjustment(3345, 1328846); w != 1 || n != "" {
		t.Fatalf("dropped entry still applied: %v %q", w, n)
	}
	// A progress boss must also exist in the actually loaded bundle.
	encounters.Encounters = encounters.Encounters[:1]
	raw, err = json.Marshal(encounters)
	if err != nil {
		t.Fatal(err)
	}
	files["encounters-enabled.json"] = &fstest.MapFile{Data: raw}
	doc = avoidableDocument(t, `{"enabled":true,"abilities":[],"progressBosses":[3337]}`)
	c, err = cfg.LoadHostedFS(files, doc)
	if err != nil || !c.RulesSource().Hosted {
		t.Fatalf("document refused over a stale progress boss: %v", err)
	}
	if got, want := c.HostedAvoidableDropped(), []cfg.HostedRefusal{{Reason: "unknown_encounter", Path: "$.avoidable.progressBosses[0]"}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("dropped %+v, want %+v", got, want)
	}
	if w, n := c.AvoidableAdjustment(3337, 1250494); w != 1 || n != "" {
		t.Fatalf("dropped progress boss still applied: %v %q", w, n)
	}
}

func TestHostedAvoidableVocabularyMatchesMechanics(t *testing.T) {
	raw, err := fs.ReadFile(fs.FS(shippedRules), "encounters-enabled.json")
	if err != nil {
		t.Fatal(err)
	}
	var enc cfg.Encounters
	if err = json.Unmarshal(raw, &enc); err != nil {
		t.Fatal(err)
	}
	for _, e := range enc.Encounters {
		for _, m := range e.Mechanics {
			if !m.Avoidable && m.Charge != cfg.ChargeCarrier {
				continue
			}
			section, err := json.Marshal(map[string]any{"enabled": true, "progressBosses": []int64{e.ID}, "abilities": []map[string]any{{"encounterId": e.ID, "spellId": m.Spell.ID, "enabled": true}}})
			if err != nil {
				t.Fatal(err)
			}
			doc, err := cfg.ReadHostedRules(avoidableDocument(t, string(section)))
			if err != nil {
				t.Fatal(err)
			}
			if doc.Avoidable.Abilities[0].Weight != 1 {
				t.Fatal("omitted weight must default to 1")
			}
		}
	}
}

// The officer vocabulary is exactly the shipped bundle's avoidable and carrier
// mechanics: a mechanic switched off in the rules (Heaven's Wrath) cannot be
// selected, because the loader would refuse the whole document for it.
func TestHostedAvoidableVocabularyIsExactlyEnabledMechanics(t *testing.T) {
	raw, err := fs.ReadFile(shippedRules, "encounters-enabled.json")
	if err != nil {
		t.Fatal(err)
	}
	var enc cfg.Encounters
	if err = json.Unmarshal(raw, &enc); err != nil {
		t.Fatal(err)
	}
	type pair struct{ EncounterID, SpellID int64 }
	var want []pair
	for _, e := range enc.Encounters {
		for _, m := range e.Mechanics {
			if (m.Avoidable || m.Charge == cfg.ChargeCarrier) && m.Spell.ID > 0 {
				want = append(want, pair{e.ID, m.Spell.ID})
			}
		}
	}
	vocabRaw, err := os.ReadFile("hosted-rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var vocab struct {
		AvoidableAbilities []struct {
			EncounterID int64 `json:"encounterId"`
			SpellID     int64 `json:"spellId"`
		} `json:"avoidableAbilities"`
	}
	if err = json.Unmarshal(vocabRaw, &vocab); err != nil {
		t.Fatal(err)
	}
	var got []pair
	for _, a := range vocab.AvoidableAbilities {
		got = append(got, pair{a.EncounterID, a.SpellID})
	}
	cmp := func(a, b pair) int {
		if a.EncounterID != b.EncounterID {
			return int(a.EncounterID - b.EncounterID)
		}
		return int(a.SpellID - b.SpellID)
	}
	slices.SortFunc(want, cmp)
	slices.SortFunc(got, cmp)
	if !slices.Equal(got, want) {
		t.Fatalf("officer vocabulary %v, enabled mechanics %v", got, want)
	}
	// Not selectable: an entry for it is dropped (recorded), never applied.
	doc, refusals := readHosted(avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3337,"spellId":1250396,"enabled":false}],"progressBosses":[]}`))
	if refusals != nil || len(doc.Avoidable.Abilities) != 0 || len(doc.AvoidableDropped) != 1 || doc.AvoidableDropped[0].Reason != "unknown_avoidable_spell" || doc.AvoidableDropped[0].Path != "$.avoidable.abilities[0].spellId" {
		t.Fatalf("Heaven's Wrath is off in the rules and must not be selectable: %+v %+v", refusals, doc)
	}
}

// The officer section only switches and weights mechanics. The admission
// fields (reaction_ms, min_reaction_ms, exempt_aura, lock_auras,
// lock_after_ms) are not officer-editable and reach the scorer unchanged.
func TestHostedAvoidableKeepsAdmissionFields(t *testing.T) {
	t.Parallel()
	base, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	c := hostedConfig(t, avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3340,"spellId":1272606,"enabled":true,"weight":0.5}],"progressBosses":[]}`))
	for _, view := range []*cfg.Config{c, func() *cfg.Config { s := c.Snapshot(); return &s }()} {
		got, ok := view.Encounter(3340)
		want, _ := base.Encounter(3340)
		if !ok || !reflect.DeepEqual(got.Mechanics, want.Mechanics) {
			t.Fatal("officer policy changed the loaded mechanics")
		}
		i := slices.IndexFunc(got.Mechanics, func(m cfg.Mechanic) bool { return m.Spell.ID == 1272606 })
		if i < 0 {
			t.Fatal("Rain of Arrows missing")
		}
		m := got.Mechanics[i]
		if m.ReactionMs == nil || m.MinReactionMs == nil || len(m.LockAuras) == 0 || m.LockAfterMs == nil {
			t.Fatalf("admission fields lost through the overlay: %+v", m)
		}
	}
}

// The officer document the site keeps after 21 Dec: both retired Gharalis
// pairs stay stored (switched off), next to one live entry. The app drops the
// two retired entries as unknown (one record each), keeps the document and
// applies the live entry.
func TestHostedAvoidableRetiredGharalisPairsDropped(t *testing.T) {
	t.Parallel()
	doc := avoidableDocument(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1263738,"enabled":false},{"encounterId":3345,"spellId":1298630,"enabled":false},{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	c, err := cfg.LoadHostedFS(shippedRules, doc)
	if err != nil || !c.RulesSource().Hosted {
		t.Fatalf("document refused over retired entries: %v", err)
	}
	want := []cfg.HostedRefusal{{Reason: "unknown_avoidable_spell", Path: "$.avoidable.abilities[0].spellId"}, {Reason: "unknown_avoidable_spell", Path: "$.avoidable.abilities[1].spellId"}}
	if got := c.HostedAvoidableDropped(); !reflect.DeepEqual(got, want) {
		t.Fatalf("dropped %+v, want %+v", got, want)
	}
	if w, n := c.AvoidableAdjustment(3345, 1328846); w != 0.5 || n != "weight 0.5 set by officers" {
		t.Fatalf("live entry not applied: %v %q", w, n)
	}
	for _, id := range []int64{1263738, 1298630} {
		if w, n := c.AvoidableAdjustment(3345, id); w != 1 || n != "" {
			t.Fatalf("retired entry %d applied: %v %q", id, w, n)
		}
	}
}
