package browse

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Counting-rule fixtures (rules.go). Invented names only.

func rowsByPlayer(t *testing.T, slice map[string]any) map[any]map[string]any {
	t.Helper()
	out := map[any]map[string]any{}
	for _, r := range slice["players"].([]any) {
		row := r.(map[string]any)
		out[row["player"]] = row
	}
	return out
}

// The friendly-fire decision is ruled: report 3230 lists no damage taken for a
// player whose only damage taken is a self-hit, so friendly fire is in neither
// table. Flipping the decision point must also flip this line.
func TestFriendlyFireDecisionIsRuled(t *testing.T) {
	if friendlyFireTaken {
		t.Fatal("ruled: friendly-source damage is excluded from Damage Taken (matches report 3230)")
	}
}

// Self-hit, own-pet hit, friendly-player hit and hostile creature hit: only
// the hostile target counts as Damage Done; Damage Taken holds hostile-source
// damage, plus the friendly hits exactly once only if friendlyFireTaken.
func TestFriendlyTargetsNeverDamageDone(t *testing.T) {
	alia, bram := mt.Player("Alia-Stone"), mt.Player("Bram-Oak")
	// The pet's own owner field resolves it to Alia in this fight (rules.go
	// friendlySide); the run-wide owner map alone would not make it friendly.
	pet := model.Actor{ID: "Pet-0-0-0-0-7-alia", Name: "Practice Wolf", OwnerID: alia.ID}
	target := mt.Creature("Practice Golem", 43)
	f := model.Fight{ID: strings.Repeat("b", 64), Boss: true, Name: "Practice Golem", EncounterID: 43, GroupSize: 10, StartMs: 10000, EndMs: 20000, DurationMs: model.Some(10000), Success: model.Some(0), Players: []model.Actor{alia, bram}, Owners: map[string]string{pet.ID: alia.ID}}
	f.Events = []model.Event{
		mt.At(11000).Src(alia).Dst(alia).Spell(9001, "Practice Backlash").Damage(62, -1).Build(),
		mt.At(11100).Src(alia).Dst(pet).Spell(9002, "Practice Cleave").Damage(10, -1).Build(),
		mt.At(11200).Src(alia).Dst(bram).Spell(9002, "Practice Cleave").Damage(7, -1).Build(),
		mt.At(11300).Src(bram).Dst(alia).Spell(9003, "Practice Arc").Damage(5, -1).Build(),
		mt.At(11400).Src(alia).Dst(target).Spell(9002, "Practice Cleave").Damage(100, -1).Build(),
		mt.At(11500).Src(pet).Dst(target).Damage(20, -1).Landed().Build(),
		mt.At(11600).Src(bram).Dst(target).Spell(9003, "Practice Arc").Damage(30, -1).Build(),
		mt.At(11700).Src(target).Dst(alia).Damage(50, -1).Landed().Build(),
		mt.At(11800).Src(target).Dst(pet).Damage(4, -1).Landed().Build(),
	}
	in := Input{Config: activityConfig(t), Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Roster: []model.Actor{alia, bram}, Fights: []model.Fight{f}}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
	b, slice := parsedFight(t, in)
	rows := rowsByPlayer(t, slice)
	// Roster order is by name: Alia-Stone = 0, Bram-Oak = 1.
	a, br := rows[float64(0)], rows[float64(1)]
	wantTakenA, wantTakenB := 50+4, 0
	if friendlyFireTaken {
		wantTakenA += 62 + 10 + 5
		wantTakenB += 7
	}
	if a["damage"] != float64(120) || br["damage"] != float64(30) {
		t.Fatalf("damage done must exclude friendly targets: alia=%v bram=%v", a["damage"], br["damage"])
	}
	if a["damageTaken"] != float64(wantTakenA) || br["damageTaken"] != float64(wantTakenB) {
		t.Fatalf("damage taken: alia=%v (want %d) bram=%v (want %d)", a["damageTaken"], wantTakenA, br["damageTaken"], wantTakenB)
	}
	summary := b["fights"].([]any)[0].(map[string]any)
	if summary["damage"] != float64(150) || summary["damageTaken"] != float64(wantTakenA+wantTakenB) {
		t.Fatalf("summary totals: %v / %v", summary["damage"], summary["damageTaken"])
	}
	for _, ab := range a["abilities"].(map[string]any)["damage"].([]any) {
		if ab.(map[string]any)["spellId"] == float64(9001) {
			t.Fatal("self-hit listed as a damage-done ability")
		}
	}
	enemies := slice["enemies"].([]any)
	if len(enemies) != 1 || enemies[0].(map[string]any)["damageTaken"] != float64(150) || enemies[0].(map[string]any)["damageDone"] != float64(54) {
		t.Fatalf("enemies list changed: %v", enemies)
	}
	segs := Segments(f)
	if len(segs) != 1 || segs[0].Damage[alia.ID] != 120 || segs[0].Damage[bram.ID] != 30 || segs[0].Taken[alia.ID] != int64(wantTakenA) || segs[0].Taken[bram.ID] != int64(wantTakenB) {
		t.Fatalf("Segments disagrees with the slice: %+v", segs)
	}
	if !segs[0].First.Present || segs[0].First.PlayerID != alia.ID || segs[0].First.Amount != 100 {
		t.Fatalf("first counted damage event: %+v", segs[0].First)
	}
}

// killInput is a one-boss kill (ENCOUNTER_END at 20,000) whose boss dies at
// death; rows logged after the death line are in the retained tail.
func killInput(t *testing.T, death int64, success int64) (Input, model.Actor) {
	t.Helper()
	p := mt.Player("Cato-Reed")
	boss, add := mt.Creature("Practice Colossus", 44), mt.Creature("Practice Imp", 45)
	f := model.Fight{ID: strings.Repeat("c", 64), Boss: true, Name: boss.Name, EncounterID: 44, GroupSize: 10, StartMs: 10000, EndMs: 20000, DurationMs: model.Some(10000), Success: model.Some(success), Players: []model.Actor{p}, BossUnits: []string{boss.ID}}
	f.Events = []model.Event{
		mt.At(11000).Src(p).Dst(boss).Damage(100, -1).Build(),
		mt.At(12000).Src(p).Dst(add).Damage(8, 0).Build(),
		mt.At(12001).Dst(add).Died(0).Build(), // a non-boss death never ends the fight
		mt.At(death-500).Src(boss).Dst(p).Damage(60, -1).Landed().Build(),
		mt.At(death-400).Src(p).Dst(p).Heal(30, 0).Build(),
		mt.At(death).Src(p).Dst(boss).Damage(3, 0).Build(), // killing blow, same ms, logged first
		mt.At(death).Dst(boss).Died(0).Build(),
		mt.At(death).Src(p).Dst(boss).Damage(1000, -1).Build(), // same ms, logged after the death line
		mt.At(death+5).Src(p).Dst(p).Heal(25, 0).Build(),
		mt.At(death+6).Src(boss).Dst(p).Damage(40, -1).Landed().Build(),
		mt.At(21500).Dst(p).Died(0).Build(),
	}
	in := Input{Config: activityConfig(t), Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Roster: []model.Actor{p}, Fights: []model.Fight{f}}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
	in.Result.Deaths = []model.Death{{Player: p, FightID: f.ID, TimeMs: 21500, Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"}}
	return in, p
}

// A kill's fight time and its damage totals end at the boss death line,
// whether the boss dies 30 ms after ENCOUNTER_END or 2 s before it. Healing
// ends when combat ends (the fight end, 20000; scoring 1.7.0): the heal 5 ms
// after the death line counts only when it is not past that end. The retained
// tail keeps its deaths; the wire durationMs stays the encounter's (the site
// binds packs to the night file by it).
func TestKillEndsAtBossDeathLine(t *testing.T) {
	for _, death := range []int64{20030, 18000} {
		healing := float64(30)
		if death+5 <= 20000 {
			healing = 55
		}
		in, _ := killInput(t, death, 1)
		f := in.Result.Fights[0]
		if got := FightTimeMs(f); got == nil || *got != death-10000 {
			t.Fatalf("death %d: fight time %v, want %d", death, got, death-10000)
		}
		b, slice := parsedFight(t, in)
		row := rowsByPlayer(t, slice)[float64(0)]
		if row["damage"] != float64(111) || row["healing"] != healing || row["damageTaken"] != float64(60) {
			t.Fatalf("death %d: totals past the death line counted: %v %v %v", death, row["damage"], row["healing"], row["damageTaken"])
		}
		summary := b["fights"].([]any)[0].(map[string]any)
		if summary["damage"] != float64(111) || summary["healing"] != healing || summary["damageTaken"] != float64(60) || summary["durationMs"] != float64(10000) {
			t.Fatalf("death %d: summary %v", death, summary)
		}
		if summary["deaths"] != float64(1) || len(slice["deaths"].([]any)) != 1 || slice["spanMs"] != float64(11500) {
			t.Fatalf("death %d: tail death must stay listed: %v", death, slice["deaths"])
		}
		if enemies := slice["enemies"].([]any); enemies[0].(map[string]any)["damageTaken"] != float64(103) {
			t.Fatalf("death %d: enemy rows past the death line: %v", death, enemies)
		}
		segs := Segments(f)
		if len(segs) != 1 || segs[0].ToMs != death-10000 || segs[0].Damage[f.Players[0].ID] != 111 {
			t.Fatalf("death %d: segments %+v", death, segs)
		}
	}
}

// A wipe has no death line: the whole retained fight counts and the fight time
// is the logged duration, as before.
func TestWipeKeepsWholeFight(t *testing.T) {
	in, _ := killInput(t, 18000, 0)
	f := in.Result.Fights[0]
	if got := FightTimeMs(f); got == nil || *got != 10000 {
		t.Fatalf("wipe fight time %v", got)
	}
	_, slice := parsedFight(t, in)
	row := rowsByPlayer(t, slice)[float64(0)]
	if row["damage"] != float64(1111) || row["healing"] != float64(55) || row["damageTaken"] != float64(100) {
		t.Fatalf("wipe totals: %v %v %v", row["damage"], row["healing"], row["damageTaken"])
	}
}

// Two boss units without a segment config: the later death line ends the kill.
func TestTwoBossUnitsEndAtLastDeath(t *testing.T) {
	in, p := killInput(t, 18000, 1)
	f := &in.Result.Fights[0]
	twin := mt.Creature("Practice Twin", 46)
	f.BossUnits = append(f.BossUnits, twin.ID)
	f.Events = append(f.Events[:len(f.Events)-1],
		mt.At(19000).Src(p).Dst(twin).Damage(70, -1).Build(),
		mt.At(19100).Dst(twin).Died(0).Build(),
		mt.At(19200).Src(p).Dst(twin).Damage(900, -1).Build(),
		f.Events[len(f.Events)-1])
	if got := FightTimeMs(*f); got == nil || *got != 9100 {
		t.Fatalf("two-unit fight time %v, want 9100", got)
	}
	_, slice := parsedFight(t, in)
	// The first boss's same-ms row after its death line is inside the window now.
	if row := rowsByPlayer(t, slice)[float64(0)]; row["damage"] != float64(1181) {
		t.Fatalf("two-unit damage %v", row["damage"])
	}
}

// The same with the later-dying unit listed first (fights.Build sorts
// BossUnits by id, so either order occurs): the kill still ends at the later
// death line, 9100, never at the last-listed unit's earlier one.
func TestTwoBossUnitsLaterDeathListedFirst(t *testing.T) {
	in, p := killInput(t, 18000, 1)
	f := &in.Result.Fights[0]
	twin := mt.Creature("Practice Twin", 46)
	f.BossUnits = append([]string{twin.ID}, f.BossUnits...)
	f.Events = append(f.Events[:len(f.Events)-1],
		mt.At(19000).Src(p).Dst(twin).Damage(70, -1).Build(),
		mt.At(19100).Dst(twin).Died(0).Build(),
		f.Events[len(f.Events)-1])
	got := FightTimeMs(*f)
	if got == nil {
		t.Fatal("two-unit fight time missing, want 9100")
	}
	if *got != 9100 {
		t.Fatalf("two-unit fight time %d, want 9100 (death lines %v)", *got, deathLines(*f))
	}
}

// gythRend is a synthetic encounter 3063: Gyth (NPC 10339) dies first, then
// Rend (NPC 10429). The boss-unit heuristic picked only the first boss.
func gythRend(t *testing.T, rendDies bool) model.Fight {
	t.Helper()
	p := mt.Player("Dara-Fen")
	pet := model.Actor{ID: "Pet-0-0-0-0-8-dara", Name: "Practice Hawk"}
	gyth, rend := mt.Creature("Practice Drake", 10339), mt.Creature("Practice Warchief", 10429)
	f := model.Fight{ID: strings.Repeat("d", 64), Boss: true, Name: "Practice Warchief", EncounterID: 3063, GroupSize: 10, StartMs: 10000, EndMs: 40000, DurationMs: model.Some(30000), Success: model.Some(1), Players: []model.Actor{p}, Owners: map[string]string{pet.ID: p.ID}, BossUnits: []string{gyth.ID}}
	f.Events = []model.Event{
		mt.At(10400).Src(p).Dst(p).Heal(9, 0).Build(), // a heal is never the opening damage event
		mt.At(10500).Src(pet).Dst(gyth).Damage(11, -1).Landed().Build(),
		mt.At(11000).Src(p).Dst(rend).Damage(100, -1).Build(), // Rend before Gyth's death: Gyth view
		mt.At(12000).Dst(gyth).Died(1).Build(),                // not a death (flag 1)
		mt.At(13000).Src(p).Dst(gyth).Damage(50, -1).Build(),
		mt.At(27000).Src(p).Dst(gyth).Damage(5, 0).Build(),
		mt.At(27000).Dst(gyth).Died(0).Build(),
		mt.At(27000).Src(p).Dst(rend).Damage(7, -1).Build(), // same ms, after the line: Rend view
		mt.At(30000).Src(p).Dst(p).Damage(62, -1).Build(),   // self-hit: in neither view's damage
		mt.At(31000).Src(p).Dst(rend).Damage(200, -1).Build(),
	}
	if rendDies {
		f.Events = append(f.Events, mt.At(40020).Dst(rend).Died(0).Build())
	}
	f.Events = append(f.Events, mt.At(40030).Src(p).Dst(rend).Damage(400, -1).Build())
	return f
}

func TestSegmentConfig(t *testing.T) {
	gyth, rend := npcID(mt.Creature("x", 10339).ID), npcID(mt.Creature("y", 10429).ID)
	if got := encounterSegments[3063]; len(encounterSegments) != 1 || len(got) != 2 || got[0] != gyth || got[1] != rend {
		t.Fatalf("segments.json: %v", encounterSegments)
	}
}

func TestGythRendSplitAtGythDeathLine(t *testing.T) {
	f := gythRend(t, true)
	id := f.Players[0].ID
	segs := Segments(f)
	if len(segs) != 2 {
		t.Fatalf("want Gyth and Rend views, got %+v", segs)
	}
	g, r := segs[0], segs[1]
	if g.NPC != 10339 || g.FromMs != 0 || g.ToMs != 17000 || g.Damage[id] != 166 {
		t.Fatalf("Gyth view %+v", g)
	}
	if r.NPC != 10429 || r.FromMs != 17000 || r.ToMs != 30020 || r.Damage[id] != 207 {
		t.Fatalf("Rend view %+v", r)
	}
	if !g.First.Present || g.First.Amount != 11 || g.First.PlayerID != id || !r.First.Present || r.First.Amount != 7 {
		t.Fatalf("first counted events: %+v %+v", g.First, r.First)
	}
	if got := FightTimeMs(f); got == nil || *got != 30020 {
		t.Fatalf("fight time must end at the last configured boss's death line, got %v", got)
	}
	in := Input{Config: activityConfig(t), Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Roster: f.Players, Fights: []model.Fight{f}}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
	_, slice := parsedFight(t, in)
	if row := rowsByPlayer(t, slice)[float64(0)]; row["damage"] != float64(373) {
		t.Fatalf("fight slice must equal the two views: %v", row["damage"])
	}
}

// A death line counts only after the previous configured boss's: with Rend's
// death logged before Gyth's there is no Rend death line after Gyth's, so the
// encounter is neither split nor cut (no backwards cut [3 1]).
func TestGythRendOutOfOrderDeathsStayWhole(t *testing.T) {
	p := mt.Player("Dara-Fen")
	gyth, rend := mt.Creature("Practice Drake", 10339), mt.Creature("Practice Warchief", 10429)
	f := model.Fight{ID: strings.Repeat("d", 64), Boss: true, Name: "Practice Warchief", EncounterID: 3063, GroupSize: 10, StartMs: 10000, EndMs: 40000, DurationMs: model.Some(30000), Success: model.Some(1), Players: []model.Actor{p}, BossUnits: []string{gyth.ID}}
	f.Events = []model.Event{
		mt.At(11000).Src(p).Dst(rend).Damage(100, -1).Build(),
		mt.At(12000).Dst(rend).Died(0).Build(),
		mt.At(13000).Src(p).Dst(gyth).Damage(50, -1).Build(),
		mt.At(27000).Dst(gyth).Died(0).Build(),
		mt.At(31000).Src(p).Dst(gyth).Damage(7, -1).Build(),
	}
	if cuts := deathLines(f); cuts != nil {
		t.Fatalf("death lines %v, want none", cuts)
	}
	segs := Segments(f)
	if len(segs) != 1 || segs[0].NPC != 0 || segs[0].Damage[p.ID] != 157 {
		t.Fatalf("whole fight expected: %+v", segs)
	}
	if got := FightTimeMs(f); got == nil || *got != 30000 {
		t.Fatalf("fight time %v, want 30000", got)
	}
}

// Without the last boss's death line the encounter is neither split nor cut.
func TestGythRendWithoutRendDeathStaysWhole(t *testing.T) {
	f := gythRend(t, false)
	segs := Segments(f)
	if len(segs) != 1 || segs[0].NPC != 0 || segs[0].Damage[f.Players[0].ID] != 773 {
		t.Fatalf("whole fight expected: %+v", segs)
	}
	if got := FightTimeMs(f); got == nil || *got != 30000 {
		t.Fatalf("fight time %v", got)
	}
}
