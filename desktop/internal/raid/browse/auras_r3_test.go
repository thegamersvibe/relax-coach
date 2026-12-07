package browse

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// r3Config ticks one flask and one raid buff; 13 is a configured but unticked
// candidate that a pull snapshot must not turn into a row.
func r3Config(t *testing.T) Auras {
	t.Helper()
	w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
		{SpellID: 10, Name: "Synthetic Flask", Category: "flask", Evidence: "synthetic", Ticked: true},
		{SpellID: 13, Name: "Synthetic Scroll", Category: "scroll", Evidence: "synthetic", Ticked: false},
	}, RaidBuffs: []AuraSpell{{SpellID: 14, Name: "Synthetic Raid Buff", Category: "class", Evidence: "synthetic", Ticked: true}}})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func r3State(d auraDocTest, category string) string {
	for _, c := range d.Consumables {
		if c.Category == category && c.Player == 0 {
			return c.State
		}
	}
	return "missing"
}

func r3Row(d auraDocTest, id int64) (auraRowTest, bool) {
	for _, r := range d.Players[0].Auras {
		if d.Spells[r.Spell][0] == float64(id) && d.Spells[r.Spell][2] == "BUFF" {
			return r, true
		}
	}
	return auraRowTest{}, false
}

// A configured buff seen only in COMBATANT_INFO at the pull is present: open at
// start, with its stacks, and no invented application.
func TestAurasPullSnapshotCountsConfiguredBuffs(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	outsider := mt.Player("Example Outsider")
	pull := func(id string, auras ...model.Aura) model.Event {
		return model.Event{TimeMs: f.StartMs, Kind: model.CombatantInfo, Info: &model.Combatant{PlayerID: id, Auras: auras}}
	}
	end := model.Event{TimeMs: f.EndMs, Kind: model.CastSuccess, Src: outsider, Dst: outsider, SpellID: 99, SpellName: "Synthetic Cast"}
	for _, tc := range []struct {
		name     string
		later    []model.Event
		interval []int64
	}{
		{"snapshot only", nil, []int64{0, 10000}},
		{"removed later", []model.Event{auraEvent(4000, model.AuraRemoved, p, 10)}, []int64{0, 3000}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.Events = []model.Event{
				pull(p.ID, model.Aura{CasterID: p.ID, SpellID: 10, Stacks: 2}, model.Aura{CasterID: "Player-0-other", SpellID: 14, Stacks: 0}, model.Aura{CasterID: p.ID, SpellID: 13, Stacks: 1}),
				pull(outsider.ID, model.Aura{CasterID: outsider.ID, SpellID: 14, Stacks: 1}),
				end,
			}
			for _, e := range tc.later {
				e.Src = p
				f.Events = append(f.Events, e)
			}
			d, _ := writeAuraTest(t, r3Config(t), n, f)
			flask, ok := r3Row(d, 10)
			if !ok || flask.Applications != 0 || !flask.OpenAtStart || flask.MaxStacks != 2 || !reflect.DeepEqual(flask.Intervals, tc.interval) {
				t.Fatalf("flask row %+v ok=%v; want open-at-start, 0 applications, stacks 2, %v", flask, ok, tc.interval)
			}
			if state := r3State(d, "flask"); state != "active" {
				t.Fatalf("pull flask state=%q; want active", state)
			}
			if len(d.RaidBuffs) != 1 || d.RaidBuffs[0].Have != 1 || d.RaidBuffs[0].Of != 1 || len(d.RaidBuffs[0].Missing) != 0 {
				t.Fatalf("pull raid buff coverage %+v; want 1/1", d.RaidBuffs)
			}
			if _, ok := r3Row(d, 13); ok {
				t.Fatal("unticked snapshot aura produced a row")
			}
		})
	}
}

// Coverage uses the combat window: a buff applied only in the retained tail is
// not evidence for the fight, but it stays in the timeline; one spanning the
// encounter end counts.
func TestAurasPostFightBuffIsNotCoverage(t *testing.T) {
	n, f := auraFixture() // combat window 0..10000 ms
	p := n.Players[0]
	for _, tc := range []struct {
		name     string
		from, to int64
		state    string
		have     int
	}{
		{"tail only", f.EndMs + 1, f.EndMs + 501, "none", 0},
		{"starts at end", f.EndMs, f.EndMs + 500, "none", 0},
		{"spans end", f.EndMs - 500, f.EndMs + 500, "active", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.Events = []model.Event{
				auraEvent(tc.from, model.AuraApplied, p, 10), auraEvent(tc.to, model.AuraRemoved, p, 10),
				auraEvent(tc.from, model.AuraApplied, p, 14), auraEvent(tc.to, model.AuraRemoved, p, 14),
			}
			d, _ := writeAuraTest(t, r3Config(t), n, f)
			if state := r3State(d, "flask"); state != tc.state {
				t.Fatalf("flask %d..%d state=%q; want %q", tc.from-f.StartMs, tc.to-f.StartMs, state, tc.state)
			}
			if len(d.RaidBuffs) != 1 || d.RaidBuffs[0].Have != tc.have {
				t.Fatalf("raid buff coverage %+v; want have=%d", d.RaidBuffs, tc.have)
			}
			row, ok := r3Row(d, 10)
			if !ok || !reflect.DeepEqual(row.Intervals, []int64{tc.from - f.StartMs, tc.to - f.StartMs}) {
				t.Fatalf("timeline lost the tail interval: %+v", row)
			}
		})
	}
}

// droppedSpellId names only an ID with no retained spell entry. The writer
// count clip and the byte fitter both go through clipAuraSpells.
func TestAurasDroppedIDNotSetWhenIDSurvivesAsDebuff(t *testing.T) {
	n, f := auraBudgetFight([]int{0}, []int{2000}, 1) // DEBUFF ids 1..2000
	w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
		{SpellID: 1, Name: "Synthetic shared-id flask", Category: "flask", Evidence: "Synthetic", Ticked: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(n, []model.Fight{f})
	if err != nil || len(out) != 1 {
		t.Fatal("writer", err)
	}
	v := out[0].Value
	retained := false
	for _, s := range v["spells"].([]any) {
		retained = retained || (s.([]any)[0] == int64(1) && s.([]any)[2] == "DEBUFF")
	}
	if v["truncated"] != true || !retained {
		t.Fatalf("fixture: truncated=%v (1,DEBUFF) retained=%v", v["truncated"], retained)
	}
	for _, raw := range v["consumables"].([]any) {
		cell := raw.(object)
		if cell["droppedSpellId"] != nil {
			t.Fatalf("droppedSpellId=%v while (1,DEBUFF) is retained: %v", cell["droppedSpellId"], cell)
		}
		if cell["category"] == "flask" && (cell["spell"] != nil || cell["state"] != "unknown") {
			t.Fatal("dropped BUFF cell not reset", cell)
		}
	}

	// Byte-fit path: the same function with a smaller cap.
	row := object{"spell": 1, "uptimeMs": int64(5), "applications": 1, "maxStacks": int64(1), "openAtStart": false, "intervals": []any{int64(0), int64(5)}}
	value := object{
		"spells":  []any{[]any{int64(1), "Synthetic Flask", "BUFF"}, []any{int64(1), "Synthetic Sunder", "DEBUFF"}, []any{int64(2), "Synthetic Elixir", "BUFF"}},
		"players": []any{object{"player": 0, "auras": []any{}}},
		"enemies": []any{object{"name": "Synthetic Enemy", "auras": []any{row}}},
		"consumables": []any{
			object{"player": 0, "category": "flask", "spell": 0, "state": "none"},
			object{"player": 0, "category": "elixir", "spell": 2, "state": "none"},
		},
		"raidBuffs": []any{},
	}
	if !clipAuraSpells(value, 1) {
		t.Fatal("spell clip did not run")
	}
	cells := value["consumables"].([]any)
	if got := cells[0].(object)["droppedSpellId"]; got != nil {
		t.Fatalf("byte path: droppedSpellId=%v while (1,DEBUFF) is retained", got)
	}
	if got := cells[1].(object)["droppedSpellId"]; got != int64(2) {
		t.Fatalf("byte path: truly dropped id 2 not marked: %v", cells[1])
	}
}

// Config keys are case-sensitive: a variant-case key is refused, never folded
// into a field where it could flip an officer's explicit tick.
func TestAurasConfigVariantCaseKeysRefused(t *testing.T) {
	base, err := os.ReadFile("../../../../rules/raid/consumable-spells.json")
	if err != nil {
		t.Fatal(err)
	}
	raid, err := os.ReadFile("../../../../rules/raid/raid-buffs.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadAuraConfig(fstest.MapFS{"consumable-spells.json": {Data: base}, "raid-buffs.json": {Data: raid}}); err != nil {
		t.Fatal("shipped config refused:", err)
	}
	for name, b := range map[string]string{
		"conflicting tick": strings.Replace(string(base), `"ticked": false`, `"ticked": false, "TICKED": true`, 1),
		"variant tick":     strings.Replace(string(base), `"ticked": false`, `"Ticked": true`, 1),
		"variant entry":    strings.Replace(string(base), `"spellId"`, `"SpellID"`, 1),
		"variant document": strings.Replace(string(base), `"entries"`, `"Entries"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if b == string(base) {
				t.Fatal("invalid test mutation")
			}
			c, err := LoadAuraConfig(fstest.MapFS{"consumable-spells.json": {Data: []byte(b)}, "raid-buffs.json": {Data: raid}})
			if err == nil {
				ticked := 0
				for _, r := range c.Consumables {
					if r.Ticked {
						ticked++
					}
				}
				t.Fatalf("variant-case key accepted (ticked=%d)", ticked)
			}
		})
	}
}

// An explicitly friendly NPC (REACTION_FRIENDLY 0x10) is never an enemy row;
// hostile and unknown-flag unowned creatures still are.
func TestAurasFriendlyEscortExcludedFromEnemies(t *testing.T) {
	n, f := auraFixture()
	escort := mt.Creature("Synthetic Escort", 1)
	escort.Flags = 0xa18 // NPC, controlled by NPC, friendly reaction
	hostile := mt.Creature("Synthetic Hostile", 2)
	hostile.Flags = 0xa48 // NPC, controlled by NPC, hostile reaction
	unknown := mt.Creature("Synthetic Unknown", 3)
	for i, dst := range []model.Actor{escort, hostile, unknown} {
		apply := auraEvent(f.StartMs+int64(i), model.AuraApplied, dst, 50)
		apply.AuraType = "DEBUFF"
		f.Events = append(f.Events, apply)
	}
	f.Events = append(f.Events, auraEvent(f.EndMs, model.AuraRemoved, n.Players[0], 51))
	d, _ := writeAuraTest(t, Auras{}, n, f)
	names := []string{}
	for _, e := range d.Enemies {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"Synthetic Hostile", "Synthetic Unknown"}) {
		t.Fatalf("enemy rows %q; want hostile and unknown-flag creatures only", names)
	}
}

// The README states the same aura limits as the pinned site schema.
func TestAurasReadmeLimitsMatchSchema(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(string(b), "*", "")), " "))
	n := func(name string) string {
		s := strconv.Itoa(auraCap(name))
		if len(s) > 3 {
			s = s[:len(s)-3] + "," + s[len(s)-3:]
		}
		return s
	}
	for _, phrase := range []string{
		n("spells") + " spells", n("enemies") + " enemies", n("players") + " players",
		n("playerAuras") + " auras per player", n("consumables") + " consumable cells",
		n("raidBuffs") + " raid-buff rows", n("missing") + " missing-player indices",
		"each enemy retains at most " + n("enemyAuras") + " auras",
		"each aura at most " + n("auraIntervals") + " stored intervals",
		n("totalAuras") + " total aura rows across all players and enemies combined",
		n("totalIntervals") + " stored interval pairs across all players and enemies combined",
	} {
		if !strings.Contains(text, phrase) {
			t.Errorf("README auras limits do not state %q", phrase)
		}
	}
}
