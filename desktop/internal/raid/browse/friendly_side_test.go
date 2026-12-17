package browse

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Side fixtures (rules.go friendlySide). Invented names only. Flag values:
// 0x2a48 hostile NPC guardian, 0xa48 hostile NPC, 0x1111 a player's pet,
// 0xa18 friendly NPC (escort).

func sideInput(fights ...model.Fight) Input {
	// The pack writer needs the shipped activity timing.
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		panic(err)
	}
	roster := map[string]model.Actor{}
	for _, f := range fights {
		for _, p := range f.Players {
			roster[p.ID] = p
		}
	}
	in := Input{Config: c.Snapshot(), Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Fights: fights}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
	for _, p := range roster {
		in.Result.Roster = append(in.Result.Roster, p)
	}
	return in
}

func sideFight(id string, start int64, players []model.Actor, events ...model.Event) model.Fight {
	return model.Fight{ID: strings.Repeat(id, 64), Boss: true, Name: "Practice Golem", EncounterID: 43, GroupSize: 10, StartMs: start, EndMs: start + 10000, DurationMs: model.Some(10000), Success: model.Some(0), Players: players, Events: events}
}

func withFlags(a model.Actor, flags uint32) model.Actor {
	a.Flags = flags
	return a
}

// sliceFor returns the encoded slice of one fight.
func sliceFor(t *testing.T, in Input, fightID string) map[string]any {
	t.Helper()
	rebind(t, &in)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range p.Parts[1:] {
		if s := obj(t, part.JSON); s["fightId"] == fightID {
			return s
		}
	}
	t.Fatalf("no slice for %s", fightID)
	return nil
}

func enemyRow(t *testing.T, slice map[string]any, name string) map[string]any {
	t.Helper()
	for _, r := range slice["enemies"].([]any) {
		if row := r.(map[string]any); row["name"] == name {
			return row
		}
	}
	return nil
}

// A hostile NPC guardian with no player owner is an enemy, whatever its type
// bits: player hits on it are Damage Done and its hits on players are Damage
// Taken. Before the side rule it counted as a friendly target (100 / 0).
func TestHostileGuardianStaysEnemy(t *testing.T) {
	p := mt.Player("Alia-Stone")
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	guard := withFlags(mt.Creature("Practice Sentry", 47), 0x2a48)
	f := sideFight("a", 10000, []model.Actor{p},
		mt.At(11000).Src(p).Dst(boss).Damage(100, -1).Build(),
		mt.At(11100).Src(p).Dst(guard).Damage(40, -1).Build(),
		mt.At(11200).Src(guard).Dst(p).Damage(30, -1).Landed().Build(),
	)
	f.Unowned = []string{guard.ID} // type bits alone list it as an unowned pet
	in := sideInput(f)
	b, slice := parsedFight(t, in)
	row := rowsByPlayer(t, slice)[float64(0)]
	if row["damage"] != float64(140) || row["damageTaken"] != float64(30) {
		t.Fatalf("hostile guardian must stay an enemy: damage %v (want 140) taken %v (want 30)", row["damage"], row["damageTaken"])
	}
	summary := b["fights"].([]any)[0].(map[string]any)
	if summary["damage"] != float64(140) || summary["damageTaken"] != float64(30) {
		t.Fatalf("summary %v / %v", summary["damage"], summary["damageTaken"])
	}
	if g := enemyRow(t, slice, guard.Name); g == nil || g["damageTaken"] != float64(40) || g["damageDone"] != float64(30) {
		t.Fatalf("hostile guardian must be an enemy row: %v", slice["enemies"])
	}
	segs := Segments(f)
	if segs[0].Damage[p.ID] != 140 || segs[0].Taken[p.ID] != 30 {
		t.Fatalf("Segments disagrees: %+v", segs[0])
	}
}

// Ownership is fight-local: a creature a player mind-controlled in an earlier
// fight (still in the run-wide owner map) is an enemy in a later fight where
// no ownership evidence of its own exists.
func TestMindControlledEarlierFightIsEnemyLater(t *testing.T) {
	alia, bram := mt.Player("Alia-Stone"), mt.Player("Bram-Oak")
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	ogre := mt.Creature("Practice Ogre", 48)
	charmed, free := withFlags(ogre, 0x1148), withFlags(ogre, 0xa48)
	runWide := map[string]string{ogre.ID: alia.ID}
	first := sideFight("e", 10000, []model.Actor{alia, bram},
		mt.At(11000).Src(free).Dst(alia).Damage(9, -1).Landed().Build(), // before the charm
		mt.At(12000).Src(charmed).Dst(boss).Damage(25, -1).Landed().Owner(alia.ID).Build(),
		mt.At(12100).Src(bram).Dst(charmed).Damage(15, -1).Build(), // a hit on a friendly unit
	)
	first.Events[1].InfoUnit = ogre.ID // the advanced-log owner block names the charmed unit
	first.Owners = runWide
	later := sideFight("f", 30000, []model.Actor{alia, bram},
		mt.At(31000).Src(bram).Dst(free).Damage(50, -1).Build(),
		mt.At(31100).Src(free).Dst(bram).Damage(20, -1).Landed().Build(),
		mt.At(31200).Src(alia).Dst(boss).Damage(70, -1).Build(),
	)
	later.EncounterID, later.Owners = 44, runWide
	if s := Segments(first)[0]; s.Damage[alia.ID] != 25 || s.Damage[bram.ID] != 0 || s.Taken[alia.ID] != 0 {
		t.Fatalf("charm fight: the charmed creature is friendly for the whole fight (its owner resolves here): %+v", s)
	}
	s := Segments(later)[0]
	if s.Damage[bram.ID] != 50 || s.Taken[bram.ID] != 20 || s.Damage[alia.ID] != 70 {
		t.Fatalf("later fight: the once-charmed creature is an enemy: %+v", s)
	}
	slice := sliceFor(t, sideInput(first, later), later.ID)
	rows := rowsByPlayer(t, slice) // Alia-Stone = 0, Bram-Oak = 1
	if rows[float64(1)]["damage"] != float64(50) || rows[float64(1)]["damageTaken"] != float64(20) || rows[float64(0)]["damage"] != float64(70) {
		t.Fatalf("later fight slice: alia %v, bram %v / %v", rows[float64(0)]["damage"], rows[float64(1)]["damage"], rows[float64(1)]["damageTaken"])
	}
	if g := enemyRow(t, slice, ogre.Name); g == nil || g["damageTaken"] != float64(50) {
		t.Fatalf("once-charmed creature must be an enemy row later: %v", slice["enemies"])
	}
}

// A player-owned pet stays friendly: by its own owner field, by a summon in
// the fight (also through a pet that summons), or by 0x10 on every event.
// Hits on it are never Damage Done; enemy hits on it are its owner's Damage
// Taken. A pet whose only owner is an outsider, with no friendly flags, is an
// enemy (the owner must be a fight player).
func TestPlayerOwnedPetStaysFriendly(t *testing.T) {
	alia, bram := mt.Player("Alia-Stone"), mt.Player("Bram-Oak")
	outsider := mt.Player("Cato-Reed")
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	wolf := mt.Pet("Practice Wolf", alia)      // owner field, zero flags
	imp := mt.Creature("Practice Imp", 49)     // summoned in the fight, zero flags
	totem := mt.Creature("Practice Totem", 50) // summoned by the imp
	hawk := withFlags(mt.Creature("Practice Hawk", 51), 0x1111)
	stray := mt.Creature("Practice Stray", 52) // an outsider's summon
	f := sideFight("a", 10000, []model.Actor{alia, bram},
		mt.At(10100).Src(alia).Dst(imp).Build(),
		mt.At(10200).Src(imp).Dst(totem).Build(),
		mt.At(10300).Src(outsider).Dst(stray).Build(),
	)
	f.Events[0].Kind, f.Events[1].Kind, f.Events[2].Kind = model.Summon, model.Summon, model.Summon
	for i, pet := range []model.Actor{wolf, imp, totem, hawk} {
		at := int64(11000 + 100*i)
		f.Events = append(f.Events,
			mt.At(at).Src(bram).Dst(pet).Damage(10, -1).Build(),
			mt.At(at+10).Src(boss).Dst(pet).Damage(5, -1).Landed().Build(),
		)
	}
	f.Events = append(f.Events, mt.At(12000).Src(bram).Dst(stray).Damage(13, -1).Build())
	f.Owners = map[string]string{wolf.ID: alia.ID, imp.ID: alia.ID, totem.ID: alia.ID, hawk.ID: alia.ID}
	s := Segments(f)[0]
	if s.Damage[bram.ID] != 13 || s.Taken[alia.ID] != 20 {
		t.Fatalf("owned pets must stay friendly: bram damage %d (want 13), alia taken %d (want 20)", s.Damage[bram.ID], s.Taken[alia.ID])
	}
	_, slice := parsedFight(t, sideInput(f))
	if rows := rowsByPlayer(t, slice); rows[float64(1)]["damage"] != float64(13) || rows[float64(0)]["damageTaken"] != float64(20) {
		t.Fatalf("slice: bram %v, alia taken %v", rows[float64(1)]["damage"], rows[float64(0)]["damageTaken"])
	}
	for _, pet := range []model.Actor{wolf, imp, totem, hawk} {
		if enemyRow(t, slice, pet.Name) != nil {
			t.Fatalf("owned pet %s listed as an enemy", pet.Name)
		}
	}
	if enemyRow(t, slice, stray.Name) == nil {
		t.Fatal("an outsider's unflagged summon is an enemy")
	}
}

// REACTION_FRIENDLY is decided once per unit, as in #87: a unit is friendly
// only when every event targeting or sourced by it carries 0x10. One hostile
// or zero-flag event keeps it an enemy for the whole fight, every event of it
// counted. Environmental damage (no source) stays in Damage Taken.
func TestReactionFriendlyDecidedOncePerUnit(t *testing.T) {
	p := mt.Player("Alia-Stone")
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	escort := withFlags(mt.Creature("Practice Escort", 53), 0xa18)
	flip := mt.Creature("Practice Turncoat", 54)
	blank := mt.Creature("Practice Shade", 55)
	f := sideFight("a", 10000, []model.Actor{p},
		mt.At(11000).Src(p).Dst(escort).Damage(10, -1).Build(),
		mt.At(11100).Src(boss).Dst(escort).Damage(5, -1).Landed().Build(),
		mt.At(11200).Src(escort).Dst(p).Damage(4, -1).Landed().Build(),
		mt.At(12000).Src(p).Dst(withFlags(flip, 0xa18)).Damage(20, -1).Build(),
		mt.At(12100).Src(p).Dst(withFlags(flip, 0xa48)).Damage(30, -1).Build(),
		mt.At(12200).Src(withFlags(flip, 0xa18)).Dst(p).Damage(6, -1).Landed().Build(),
		mt.At(13000).Src(p).Dst(withFlags(blank, 0xa18)).Damage(7, -1).Build(),
		mt.At(13100).Src(withFlags(blank, 0)).Dst(p).Damage(8, -1).Landed().Build(),
		mt.At(14000).Dst(p).Damage(11, -1).Build(), // environmental: no source
	)
	s := Segments(f)[0]
	if s.Damage[p.ID] != 57 || s.Taken[p.ID] != 25 {
		t.Fatalf("damage %d (want 57: turncoat 50 + shade 7), taken %d (want 25: turncoat 6 + shade 8 + environment 11)", s.Damage[p.ID], s.Taken[p.ID])
	}
	_, slice := parsedFight(t, sideInput(f))
	if row := rowsByPlayer(t, slice)[float64(0)]; row["damage"] != float64(57) || row["damageTaken"] != float64(25) {
		t.Fatalf("slice: %v / %v", row["damage"], row["damageTaken"])
	}
	if enemyRow(t, slice, escort.Name) != nil || enemyRow(t, slice, flip.Name) == nil || enemyRow(t, slice, blank.Name) == nil {
		t.Fatalf("enemy rows: %v", slice["enemies"])
	}
}

// A boss unit that dies twice (e.g. resurrected): its FIRST death is the line.
func TestBossUnitDiesTwiceFirstDeathCounts(t *testing.T) {
	in, p := killInput(t, 18000, 1)
	f := &in.Result.Fights[0]
	boss := f.Events[0].Dst
	last := f.Events[len(f.Events)-1]
	f.Events = append(f.Events[:len(f.Events)-1],
		mt.At(19000).Src(p).Dst(boss).Damage(500, -1).Build(),
		mt.At(19500).Dst(boss).Died(0).Build(),
		last)
	if got := FightTimeMs(*f); got == nil || *got != 8000 {
		t.Fatalf("fight time %v, want 8000 (first death)", got)
	}
	_, slice := parsedFight(t, in)
	if row := rowsByPlayer(t, slice)[float64(0)]; row["damage"] != float64(111) || row["healing"] != float64(55) || row["damageTaken"] != float64(60) {
		// Damage stops at the first death line; healing runs to the fight's end (scoring 1.7.0).
		t.Fatalf("damage totals must stop at the first death: %v %v %v", row["damage"], row["healing"], row["damageTaken"])
	}
}

// A feign death (UNIT_DIED flag 1) of the single boss unit is no death line.
func TestFeignDeathSingleBossUnit(t *testing.T) {
	in, _ := killInput(t, 18000, 1)
	f := &in.Result.Fights[0]
	boss := f.Events[0].Dst
	f.Events = append([]model.Event{f.Events[0], mt.At(11500).Dst(boss).Died(1).Build()}, f.Events[1:]...)
	if got := FightTimeMs(*f); got == nil || *got != 8000 {
		t.Fatalf("fight time %v, want 8000 (feign ignored)", got)
	}
	_, slice := parsedFight(t, in)
	if row := rowsByPlayer(t, slice)[float64(0)]; row["damage"] != float64(111) {
		t.Fatalf("a feign death must not cut the kill: damage %v", row["damage"])
	}
}

// Segments reads the landed swing stream only, like the slice: a melee row in
// the source stream is a duplicate and never counted.
func TestSegmentsSkipSwingSourceStream(t *testing.T) {
	in, p := killInput(t, 18000, 0)
	f := &in.Result.Fights[0]
	boss := f.Events[0].Dst
	src := mt.At(11010).Src(p).Dst(boss).Damage(100, -1).Build()
	src.Stream = model.SwingSource
	hit := mt.At(11020).Src(boss).Dst(p).Damage(60, -1).Build()
	hit.Stream = model.SwingSource
	f.Events = append([]model.Event{f.Events[0], src, hit}, f.Events[1:]...)
	s := Segments(*f)[0]
	_, slice := parsedFight(t, in)
	row := rowsByPlayer(t, slice)[float64(0)]
	if s.Damage[p.ID] != 1111 || s.Taken[p.ID] != 100 || row["damage"] != float64(1111) || row["damageTaken"] != float64(100) {
		t.Fatalf("swing source rows counted: segments %d/%d slice %v/%v", s.Damage[p.ID], s.Taken[p.ID], row["damage"], row["damageTaken"])
	}
}

// Vehicle- boss GUIDs carry their NPC id like Creature- ones (segments.json).
func TestNpcIDReadsVehicles(t *testing.T) {
	if npcID("Vehicle-0-0-0-0-10339-0000ABCD") != 10339 || npcID("Creature-0-0-0-0-10429-0000ABCD") != 10429 || npcID("Player-0-0000ABCD") != 0 || npcID("Pet-0-0-0-0-10339-0000ABCD") != 0 {
		t.Fatal("npcID")
	}
	f := gythRend(t, true)
	gyth := f.BossUnits[0]
	vehicle := "Vehicle" + strings.TrimPrefix(gyth, "Creature")
	for i := range f.Events {
		if f.Events[i].Dst.ID == gyth {
			f.Events[i].Dst.ID = vehicle
		}
		if f.Events[i].Src.ID == gyth {
			f.Events[i].Src.ID = vehicle
		}
	}
	f.BossUnits = []string{vehicle}
	if segs := Segments(f); len(segs) != 2 || segs[0].ToMs != 17000 {
		t.Fatalf("a Vehicle- Gyth must still split the encounter: %+v", segs)
	}
}

// The credit asks friendlySide first: a unit that is an enemy in this fight
// is credited to nobody (no player row, no unknown-owner row). A
// side-switching creature logs its friendly events with TYPE_PET (0x1118), so
// fights.Build lists it in Unowned; one 0xa48 event makes it an enemy, so its
// 40 on another enemy is credited to nobody, whichever flag comes first. The
// same holds for every unowned pet or guardian with a non-0x10 event (zero
// flags, 0x1a48, 0x1248, a hostile guardian 0x2a48). An unowned friendly pet
// or guardian (0x10 and group affiliation on every event) keeps the
// unknown-owner row for its damage and its Damage Taken. A Pet- GUID is always
// a player's pet: friendly whatever its flags, so an owner-less one keeps the
// unknown-owner row and hits between it and players are friendly fire. Built
// through fights.Build.
func TestUnknownOwnerCreditFollowsSide(t *testing.T) {
	p := mt.Player("Sample-One")
	p.Flags = 0x511
	creature := mt.Creature("Synthetic Switcher", 46)
	vehicle := creature
	vehicle.ID = "Vehicle" + strings.TrimPrefix(creature.ID, "Creature")
	stray := mt.Pet("Synthetic Switcher", p)
	stray.OwnerID = ""
	target := withFlags(mt.Creature("Synthetic Target", 47), 0xa48)
	// switcher: the unit hits the target with its friendly flags; the player
	// hits it and it hits the player with its hostile flags.
	switcher := func(u model.Actor, friendly, hostile uint32, friendlyFirst bool) []model.Event {
		ally := mt.At(11000).Src(withFlags(u, friendly)).Dst(target).Damage(40, -1).Build()
		es := []model.Event{
			mt.At(11200).Src(p).Dst(withFlags(u, hostile)).Damage(100, -1).Build(),
			mt.At(11500).Src(withFlags(u, hostile)).Dst(p).Damage(30, -1).Build(),
		}
		if friendlyFirst {
			es = append([]model.Event{ally}, es...)
		} else {
			ally.TimeMs = 11800
			es = append(es, ally)
		}
		return append(es, mt.At(12000).Src(p).Dst(target).Damage(10, -1).Build())
	}
	// control: the unit hits the target with flags a; the target hits it
	// with flags b.
	control := func(a, b uint32) []model.Event {
		return []model.Event{
			mt.At(11000).Src(withFlags(creature, a)).Dst(target).Damage(40, -1).Build(),
			mt.At(11200).Src(target).Dst(withFlags(creature, b)).Damage(12, -1).Build(),
			mt.At(11500).Src(target).Dst(p).Damage(30, -1).Build(),
			mt.At(12000).Src(p).Dst(target).Damage(10, -1).Build(),
		}
	}
	hostileGuardian := []model.Event{
		mt.At(11000).Src(p).Dst(withFlags(creature, 0x2a48)).Damage(100, -1).Build(),
		mt.At(11200).Src(withFlags(creature, 0x2a48)).Dst(p).Damage(30, -1).Build(),
		mt.At(11500).Src(withFlags(creature, 0x2a48)).Dst(target).Damage(5, -1).Build(),
		mt.At(12000).Src(p).Dst(target).Damage(10, -1).Build(),
	}
	type totals = map[string]int64
	for _, tc := range []struct {
		name          string
		unit          model.Actor
		events        []model.Event
		damage, taken totals
		enemy         bool // the unit has an enemy row
	}{
		{"friendly pet-type first, then hostile NPC", creature, switcher(creature, 0x1118, 0xa48, true), totals{p.ID: 110}, totals{p.ID: 30}, true},
		{"hostile NPC first, then friendly pet-type", creature, switcher(creature, 0x1118, 0xa48, false), totals{p.ID: 110}, totals{p.ID: 30}, true},
		{"Vehicle- switcher", vehicle, switcher(vehicle, 0x1118, 0xa48, true), totals{p.ID: 110}, totals{p.ID: 30}, true},
		{"pet-type with zero-flag events", creature, switcher(creature, 0x1118, 0, true), totals{p.ID: 110}, totals{p.ID: 30}, true},
		{"owner-less Pet- GUID is friendly whatever its flags", stray, switcher(stray, 0x1118, 0xa48, true), totals{p.ID: 10, "": 40}, totals{}, false},
		{"unowned friendly pet with group flags", creature, control(0x1114, 0x1114), totals{p.ID: 10, "": 40}, totals{p.ID: 30, "": 12}, false},
		{"unowned friendly guardian with group flags", creature, control(0x2114, 0x2114), totals{p.ID: 10, "": 40}, totals{p.ID: 30, "": 12}, false},
		{"unowned hostile pet-type beside the NPC bit", creature, control(0x1a48, 0x1a48), totals{p.ID: 10}, totals{p.ID: 30}, true},
		{"hostile pet-type and a friendly NPC event", creature, control(0x1248, 0xa18), totals{p.ID: 10}, totals{p.ID: 30}, true},
		{"hostile guardian stays an enemy, credited to nobody", creature, hostileGuardian, totals{p.ID: 110}, totals{p.ID: 30}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, _ := summonInput(t, tc.events)
			f := in.Result.Fights[0]
			if len(f.Unowned) != 1 || f.Unowned[0] != tc.unit.ID || f.Owners[tc.unit.ID] != "" {
				t.Fatalf("premise: fights.Build lists the unit as an unowned pet: Unowned=%v Owners=%v", f.Unowned, f.Owners)
			}
			s := Segments(f)[0]
			if !equalTotals(s.Damage, tc.damage) || !equalTotals(s.Taken, tc.taken) {
				t.Fatalf("Segments damage %v (want %v) taken %v (want %v)", s.Damage, tc.damage, s.Taken, tc.taken)
			}
			b, slice := parsedFight(t, in)
			rows := rowsByPlayer(t, slice)
			if row := rows[float64(0)]; row["damage"] != float64(tc.damage[p.ID]) || row["damageTaken"] != float64(tc.taken[p.ID]) {
				t.Fatalf("slice player row: %v / %v", row["damage"], row["damageTaken"])
			}
			unknown, want := rows[nil], tc.damage[""] != 0 || tc.taken[""] != 0
			if (unknown != nil) != want {
				t.Fatalf("unknown-owner row present=%v, want %v: %v", unknown != nil, want, slice["players"])
			}
			if unknown != nil && (unknown["damage"] != float64(tc.damage[""]) || unknown["damageTaken"] != float64(tc.taken[""])) {
				t.Fatalf("unknown-owner row: %v / %v", unknown["damage"], unknown["damageTaken"])
			}
			summary := b["fights"].([]any)[0].(map[string]any)
			if summary["damage"] != float64(tc.damage[p.ID]+tc.damage[""]) || summary["damageTaken"] != float64(tc.taken[p.ID]+tc.taken[""]) {
				t.Fatalf("summary %v / %v", summary["damage"], summary["damageTaken"])
			}
			if got := enemyRow(t, slice, tc.unit.Name) != nil; got != tc.enemy {
				t.Fatalf("enemy row for the unit present=%v, want %v: %v", got, tc.enemy, slice["enemies"])
			}
		})
	}
}

func equalTotals(got, want map[string]int64) bool {
	for k, v := range got {
		if v != want[k] {
			return false
		}
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

// runInput segments boss encounters i = 0, 1, ... (ids 42+i) through
// fights.Build, one run; each list's event times are offset by i*100000.
func runInput(t *testing.T, encounters ...[]model.Event) Input {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	es := []model.Event{}
	for i, events := range encounters {
		off := int64(i) * 100000
		start, end := mt.Encounter(model.Encounter{ID: int64(42 + i), Name: "Practice Sentinel", InstanceID: model.Some(99), Difficulty: 1, GroupSize: 10, Success: model.Some(1), FightMs: model.Some(60000)}, 10000+off, 70000+off)
		es = append(es, start)
		for _, e := range events {
			e.TimeMs += off
			es = append(es, e)
		}
		es = append(es, end)
	}
	p := c.Scoring.Fights
	r, err := fights.Build(es, fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, ReentryGapMs: p.ReentryGapMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, ClassSpell: c.ClassSpellLookup(), DetailsFor: func(model.Fight) bool { return true }})
	if err != nil || len(r.Runs) != 1 || len(r.Runs[0].Fights) != len(encounters) {
		t.Fatalf("synthetic segmentation: %v", err)
	}
	run := r.Runs[0]
	return Input{Config: c.Snapshot(), Result: result.Input{Kind: run.Kind, ConfigVersion: c.Scoring.Version, InstanceID: model.Some(run.InstanceID), Fights: run.Fights, Roster: run.Roster}, Engine: "test-engine", DeathWindowMs: c.Scoring.Death.WindowMs}
}

// playerRow returns the slice row of the fight player with the given id. The
// pack indexes players by the night roster sorted by name (encode.go), so the
// lookup sorts the same way; sideInput builds its roster from a map.
func playerRow(t *testing.T, in Input, slice map[string]any, id string) map[string]any {
	t.Helper()
	roster := in.Result.NightRoster()
	sort.Slice(roster, func(i, j int) bool { return roster[i].Name < roster[j].Name })
	for i, a := range roster {
		if a.ID == id {
			return rowsByPlayer(t, slice)[float64(i)]
		}
	}
	t.Fatalf("no roster index for %s", id)
	return nil
}

// A hostile type-bit guardian (0x2a48), listed unowned by fights.Build, that
// heals the boss and hits it is an enemy: its heal and damage are credited to
// nobody (no unknown-owner row) and it keeps its own enemy row.
func TestHostileGuardianHealAndDamageCreditNobody(t *testing.T) {
	p := mt.Player("Alia-Stone")
	p.Flags = 0x511
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	guard := withFlags(mt.Creature("Practice Sentry", 47), 0x2a48)
	in, _ := summonInput(t, []model.Event{
		mt.At(11000).Src(p).Dst(boss).Damage(100, -1).Build(),
		mt.At(11100).Src(guard).Dst(boss).Heal(40, 0).Build(),
		mt.At(11200).Src(guard).Dst(boss).Damage(30, -1).Build(),
	})
	f := in.Result.Fights[0]
	if len(f.Unowned) != 1 || f.Unowned[0] != guard.ID {
		t.Fatalf("premise: Unowned=%v", f.Unowned)
	}
	s := Segments(f)[0]
	if !equalTotals(s.Damage, map[string]int64{p.ID: 100}) || len(s.Healing) != 0 {
		t.Fatalf("Segments damage %v healing %v", s.Damage, s.Healing)
	}
	_, slice := parsedFight(t, in)
	rows := rowsByPlayer(t, slice)
	if rows[nil] != nil || rows[float64(0)]["damage"] != float64(100) || rows[float64(0)]["healing"] != float64(0) {
		t.Fatalf("rows: %v", slice["players"])
	}
	if g := enemyRow(t, slice, guard.Name); g == nil || g["damageDone"] != float64(30) {
		t.Fatalf("enemy row: %v", slice["enemies"])
	}
}

// A Creature- guardian owned run-wide (summoned in an earlier fight) with no
// ownership evidence in this fight and one hostile event is an enemy here: its
// 200 on the boss is not its owner's Damage Done (100, not 300), its 8 on a
// player is Damage Taken, and its enemy row keeps its own figures.
func TestRunWideGuardianDecidedPerFight(t *testing.T) {
	alia, bram := mt.Player("Alia-Stone"), mt.Player("Bram-Oak")
	alia.Flags, bram.Flags = 0x511, 0x512
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	elem := mt.Creature("Practice Elemental", 78)
	in := runInput(t, []model.Event{
		summon(10500, alia, withFlags(elem, 0x2114)),
		mt.At(11000).Src(withFlags(elem, 0x2114)).Dst(boss).Damage(10, -1).Build(),
		mt.At(11100).Src(bram).Dst(boss).Damage(5, -1).Build(),
	}, []model.Event{
		mt.At(11000).Src(alia).Dst(boss).Damage(100, -1).Build(),
		mt.At(12000).Src(withFlags(elem, 0x2114)).Dst(boss).Damage(200, -1).Build(),
		mt.At(12100).Src(boss).Dst(withFlags(elem, 0x2114)).Damage(60, -1).Build(),
		mt.At(12200).Src(withFlags(elem, 0x2148)).Dst(bram).Damage(8, -1).Build(),
	})
	first, later := in.Result.Fights[0], in.Result.Fights[1]
	if later.Owners[elem.ID] != alia.ID {
		t.Fatalf("premise: run-wide owner %v", later.Owners)
	}
	if s := Segments(first)[0]; s.Damage[alia.ID] != 10 {
		t.Fatalf("summon fight: the guardian is the owner's: %+v", s)
	}
	s := Segments(later)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 100}) || !equalTotals(s.Taken, map[string]int64{bram.ID: 8}) {
		t.Fatalf("later fight: damage %v (want alia 100) taken %v (want bram 8)", s.Damage, s.Taken)
	}
	slice := sliceFor(t, in, later.ID)
	if r := playerRow(t, in, slice, alia.ID); r["damage"] != float64(100) {
		t.Fatalf("slice owner damage %v, want 100", r["damage"])
	}
	if g := enemyRow(t, slice, elem.Name); g == nil || g["damageDone"] != float64(208) || g["damageTaken"] != float64(60) {
		t.Fatalf("enemy row: %v", slice["enemies"])
	}
}

// A creature charmed in an earlier fight (advanced-log owner) and hostile in
// this one: its 40 heal on the boss is not the charmer's Healing and its 30 on
// the boss not her Damage Done; the charmer's own hit on it is.
func TestOnceCharmedCreatureHealNotCredited(t *testing.T) {
	alia := mt.Player("Alia-Stone")
	alia.Flags = 0x511
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	ogre := mt.Creature("Practice Ogre", 48)
	charm := mt.At(11000).Src(withFlags(ogre, 0x1148)).Dst(boss).Damage(25, -1).Owner(alia.ID).Build()
	charm.InfoUnit = ogre.ID
	in := runInput(t, []model.Event{charm}, []model.Event{
		mt.At(11000).Src(withFlags(ogre, 0xa48)).Dst(boss).Heal(40, 0).Build(),
		mt.At(11100).Src(withFlags(ogre, 0xa48)).Dst(boss).Damage(30, -1).Build(),
		mt.At(11200).Src(alia).Dst(withFlags(ogre, 0xa48)).Damage(10, -1).Build(),
		mt.At(11300).Src(alia).Dst(boss).Damage(70, -1).Build(),
	})
	first, later := in.Result.Fights[0], in.Result.Fights[1]
	if later.Owners[ogre.ID] != alia.ID {
		t.Fatalf("premise: run-wide owner %v", later.Owners)
	}
	if s := Segments(first)[0]; s.Damage[alia.ID] != 25 {
		t.Fatalf("charm fight: %+v", s)
	}
	s := Segments(later)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 80}) || len(s.Healing) != 0 {
		t.Fatalf("later fight: damage %v (want 80) healing %v (want none)", s.Damage, s.Healing)
	}
	slice := sliceFor(t, in, later.ID)
	if r := playerRow(t, in, slice, alia.ID); r["damage"] != float64(80) || r["healing"] != float64(0) {
		t.Fatalf("slice: %v / %v", r["damage"], r["healing"])
	}
	if g := enemyRow(t, slice, ogre.Name); g == nil || g["damageDone"] != float64(30) {
		t.Fatalf("enemy row: %v", slice["enemies"])
	}
}

// A Pet- GUID is always a player's pet: its owner is the run-wide one. With no
// ownership evidence in this fight and one neutral sighting (0x1228) it stays
// friendly: its damage (101) is its owner's Damage Done and the boss's hit on
// it is the owner's Damage Taken.
func TestPetGUIDKeepsRunWideOwner(t *testing.T) {
	alia := mt.Player("Alia-Stone")
	alia.Flags = 0x511
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	owned := mt.Pet("Practice Hound", alia)
	bare := owned
	bare.OwnerID = ""
	in := runInput(t, []model.Event{
		mt.At(11000).Src(withFlags(owned, 0x1111)).Dst(boss).Damage(10, -1).Build(),
		mt.At(11100).Src(alia).Dst(boss).Damage(5, -1).Build(),
	}, []model.Event{
		mt.At(10900).Src(alia).Dst(boss).Damage(5, -1).Build(),
		mt.At(11000).Src(withFlags(bare, 0x1114)).Dst(boss).Damage(100, -1).Build(),
		mt.At(11050).Src(withFlags(bare, 0x1228)).Dst(boss).Damage(1, -1).Build(),
		mt.At(11100).Src(boss).Dst(withFlags(bare, 0x1114)).Damage(50, -1).Landed().Build(),
	})
	later := in.Result.Fights[1]
	if later.Owners[owned.ID] != alia.ID {
		t.Fatalf("premise: run-wide owner %v", later.Owners)
	}
	s := Segments(later)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 106}) || !equalTotals(s.Taken, map[string]int64{alia.ID: 50}) {
		t.Fatalf("damage %v (want 5 + 101) taken %v (want 50)", s.Damage, s.Taken)
	}
	slice := sliceFor(t, in, later.ID)
	if r := playerRow(t, in, slice, alia.ID); r["damage"] != float64(106) || r["damageTaken"] != float64(50) {
		t.Fatalf("slice: %v / %v", r["damage"], r["damageTaken"])
	}
}

// Through the real builder (fights.Build): a Pet- unit acts in a fight where
// its run-wide owner has no other line (Cato fights encounter 1 with his pet;
// in encounter 2 only the pet acts, with no owner field). The owner's row
// carries exactly the pet's damage (40), healing (30) and damage taken (20),
// and there is no unknown-owner row. A non-roster owner stays rowless
// (TestPackExcludesPetOfNonparticipant) and a roster owner absent from the
// fight is refused (TestPackRefusesRosterPetOwnerAbsentFromFight).
func TestPetUnitWhoseOwnerHasNoLineCreditsOwnerRow(t *testing.T) {
	alia, cato := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Cato-Reed"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	owned := withFlags(mt.Pet("Practice Lynx", cato), 0x1111)
	bare := owned
	bare.OwnerID, bare.Flags = "", 0x1228
	in := runInput(t, []model.Event{
		mt.At(11000).Src(cato).Dst(boss).Damage(5, -1).Build(),
		mt.At(11100).Src(alia).Dst(boss).Damage(5, -1).Build(),
		mt.At(11200).Src(owned).Dst(boss).Damage(3, -1).Build(),
	}, []model.Event{
		mt.At(11000).Src(bare).Dst(boss).Damage(40, -1).Build(),
		mt.At(11100).Src(boss).Dst(bare).Damage(20, -1).Landed().Build(),
		mt.At(11300).Src(alia).Dst(boss).Damage(70, -1).Build(),
		mt.At(11400).Src(bare).Dst(alia).Heal(30, 0).Build(),
	})
	later := in.Result.Fights[1]
	for _, e := range later.Events {
		if e.Src.ID == cato.ID || e.Dst.ID == cato.ID {
			t.Fatalf("premise: the owner has a line of his own in encounter 2: %+v", e)
		}
	}
	slice := sliceFor(t, in, later.ID)
	rows := rowsByPlayer(t, slice)
	a, c := playerRow(t, in, slice, alia.ID), playerRow(t, in, slice, cato.ID)
	if a == nil || a["damage"] != float64(70) || a["healing"] != float64(0) || a["damageTaken"] != float64(0) {
		t.Fatalf("alia row: %v", a)
	}
	if c == nil || c["damage"] != float64(40) || c["healing"] != float64(30) || c["damageTaken"] != float64(20) {
		t.Fatalf("owner row must carry exactly the pet's totals: %v", c)
	}
	if rows[nil] != nil || len(rows) != 2 {
		t.Fatalf("rows (want alia and cato, no unknown-owner row): %v", slice["players"])
	}
	s := Segments(later)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 70, cato.ID: 40}) || !equalTotals(s.Healing, map[string]int64{cato.ID: 30}) || !equalTotals(s.Taken, map[string]int64{cato.ID: 20}) {
		t.Fatalf("segments damage %v healing %v taken %v", s.Damage, s.Healing, s.Taken)
	}
}

// An ownership cycle (A owned by B, B by A) terminates: both are enemies.
// Run under a deadline so a missing cycle guard fails instead of hanging.
func TestOwnerCycleTerminates(t *testing.T) {
	alia := mt.Player("Alia-Stone")
	a := withFlags(mt.Creature("Practice A", 60), 0xa48)
	b := withFlags(mt.Creature("Practice B", 61), 0xa48)
	a.OwnerID, b.OwnerID = b.ID, a.ID
	f := sideFight("a", 10000, []model.Actor{alia},
		mt.At(11000).Src(alia).Dst(a).Damage(10, -1).Build(),
		mt.At(11100).Src(b).Dst(alia).Damage(5, -1).Landed().Build(),
	)
	done := make(chan Segment, 1)
	go func() { done <- Segments(f)[0] }()
	select {
	case s := <-done:
		if s.Damage[alia.ID] != 10 || s.Taken[alia.ID] != 5 {
			t.Fatalf("cycle members are enemies: %+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("owner cycle did not terminate")
	}
}

// Ownership evidence ranks: advanced-log owner (3) > the actor's owner field
// (2) > a summon (1), whatever the order. The unit carries a hostile event, so
// only ownership can make it friendly; Alia's 10 on it is Damage Done exactly
// when it is an enemy. When it is friendly through Alia, its own 1-damage hits
// on the boss are hers instead (credit pays the owner friendlySide resolved).
func TestOwnerEvidencePrecedence(t *testing.T) {
	alia := mt.Player("Alia-Stone")
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	g := mt.Creature("Practice Spirit", 62)
	summonBy := func(at int64, owner model.Actor) model.Event { return summon(at, owner, withFlags(g, 0xa28)) }
	advanced := func(at int64, owner string) model.Event {
		e := mt.At(at).Src(withFlags(g, 0xa48)).Dst(boss).Damage(1, -1).Owner(owner).Build()
		e.InfoUnit = g.ID
		return e
	}
	field := func(at int64, owner string) model.Event {
		a := withFlags(g, 0xa48)
		a.OwnerID = owner
		return mt.At(at).Src(a).Dst(boss).Damage(1, -1).Build()
	}
	for _, tc := range []struct {
		name     string
		evidence []model.Event
		friendly bool
	}{
		{"advanced NPC beats summon by player", []model.Event{summonBy(10100, alia), advanced(10200, boss.ID)}, false},
		{"advanced NPC beats later summon by player", []model.Event{advanced(10100, boss.ID), summonBy(10200, alia)}, false},
		{"advanced player beats summon by NPC", []model.Event{advanced(10100, alia.ID), summonBy(10200, boss)}, true},
		{"owner field NPC beats summon by player", []model.Event{field(10100, boss.ID), summonBy(10200, alia)}, false},
		{"owner field player beats summon by NPC", []model.Event{summonBy(10100, boss), field(10200, alia.ID)}, true},
		{"advanced player beats owner field NPC", []model.Event{advanced(10100, alia.ID), field(10200, boss.ID)}, true},
		{"advanced NPC beats owner field player", []model.Event{field(10100, alia.ID), advanced(10200, boss.ID)}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := append(append([]model.Event{}, tc.evidence...), mt.At(11000).Src(alia).Dst(withFlags(g, 0xa48)).Damage(10, -1).Build())
			s := Segments(sideFight("a", 10000, []model.Actor{alia}, events...))[0]
			want := int64(10)
			if tc.friendly {
				want = 0
				for _, e := range tc.evidence {
					if e.Kind == model.Damage {
						want += e.Amount.V
					}
				}
			}
			if s.Damage[alia.ID] != want {
				t.Fatalf("Alia's hit on the unit: %d, want %d (friendly=%v)", s.Damage[alia.ID], want, tc.friendly)
			}
		})
	}
}
