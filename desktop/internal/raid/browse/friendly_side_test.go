package browse

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Side fixtures (rules.go friendlySide). Invented names only. Flag values:
// 0x2a48 hostile NPC guardian, 0xa48 hostile NPC, 0x1111 a player's pet,
// 0xa18 friendly NPC (escort).

func sideInput(fights ...model.Fight) Input {
	roster := map[string]model.Actor{}
	for _, f := range fights {
		for _, p := range f.Players {
			roster[p.ID] = p
		}
	}
	in := Input{Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Fights: fights}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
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
	if row := rowsByPlayer(t, slice)[float64(0)]; row["damage"] != float64(111) || row["healing"] != float64(30) || row["damageTaken"] != float64(60) {
		t.Fatalf("totals must stop at the first death: %v %v %v", row["damage"], row["healing"], row["damageTaken"])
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

// The unknown-owner pet credit reads friendlySide's per-unit decision. A
// side-switching creature logs its friendly events with TYPE_PET (0x1118),
// so fights.Build lists it in Unowned; with hostile NPC evidence (0xa48:
// TYPE_NPC, no pet or guardian type bits, no 0x10) in the fight it is an
// enemy and never an unknown-owner pet, whichever flag comes first. Controls
// keep the existing rule: an unowned unit with pet or guardian type bits (or
// a Pet- GUID) and no hostile NPC evidence is credited to the unknown-owner
// row, a friendly one (0x10 and group affiliation on every event) also takes
// its enemy hits there, and a hostile guardian (0x2a48) stays an enemy for
// Done and Taken. Damage Taken is the same as before the rule in every case.
// Built through fights.Build.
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
		{"pet-type with zero-flag events: no NPC evidence", creature, switcher(creature, 0x1118, 0, true), totals{p.ID: 110, "": 40}, totals{p.ID: 30}, true},
		{"Pet- GUID is never an NPC", stray, switcher(stray, 0x1118, 0xa48, true), totals{p.ID: 110, "": 40}, totals{p.ID: 30}, false},
		{"unowned friendly pet with group flags", creature, control(0x1114, 0x1114), totals{p.ID: 10, "": 40}, totals{p.ID: 30, "": 12}, false},
		{"unowned friendly guardian with group flags", creature, control(0x2114, 0x2114), totals{p.ID: 10, "": 40}, totals{p.ID: 30, "": 12}, false},
		{"unowned hostile pet-type beside the NPC bit", creature, control(0x1a48, 0x1a48), totals{p.ID: 10, "": 40}, totals{p.ID: 30}, true},
		{"hostile pet-type and a friendly NPC event", creature, control(0x1248, 0xa18), totals{p.ID: 10, "": 40}, totals{p.ID: 30}, true},
		{"hostile guardian stays an enemy", creature, hostileGuardian, totals{p.ID: 110, "": 5}, totals{p.ID: 30}, true},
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
