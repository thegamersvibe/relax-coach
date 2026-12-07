package browse

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Boss units and owner evidence (rules.go friendlySide). Invented names only.

// bossOwnerKill is a kill whose boss carries owner evidence that resolves to
// the fight player on one of its own lines (a possession phase): the actor's
// owner field names Alia, and the run-wide owner map names her too. Alia hits
// the boss for 3000, the boss hits her for 300 and an add for 50, then dies.
func bossOwnerKill(boss model.Actor) (model.Fight, model.Actor, model.Actor) {
	alia := withFlags(mt.Player("Alia-Stone"), 0x511)
	add := withFlags(mt.Creature("Practice Imp", 45), 0xa48)
	possessed := boss
	possessed.OwnerID = alia.ID
	f := model.Fight{ID: strings.Repeat("e", 64), Boss: true, Name: boss.Name, EncounterID: 44, GroupSize: 10, StartMs: 10000, EndMs: 20000, DurationMs: model.Some(10000), Success: model.Some(1), Players: []model.Actor{alia}, BossUnits: []string{boss.ID}, Owners: map[string]string{boss.ID: alia.ID}}
	f.Events = []model.Event{
		mt.At(10500).Src(possessed).Dst(add).Damage(50, -1).Build(),
		mt.At(11000).Src(alia).Dst(boss).Damage(3000, -1).Build(),
		mt.At(12000).Src(boss).Dst(alia).Damage(300, -1).Landed().Build(),
		mt.At(13000).Dst(boss).Died(0).Build(),
	}
	return f, alia, add
}

// A boss unit with owner evidence that resolves to a fight player never turns
// friendly through it: Alia's 3000 on it is Damage Done, its 300 on her is
// Damage Taken, its 50 on an add is credited to nobody (not to the "owner"),
// and it keeps its enemy row. Before the rule the whole kill read 0 / 0.
func TestBossUnitOwnerEvidenceStaysEnemy(t *testing.T) {
	boss := withFlags(mt.Creature("Practice Colossus", 44), 0xa48)
	f, alia, add := bossOwnerKill(boss)
	if friendly, _ := friendlySide(f); friendly(boss) {
		t.Error("friendlySide(boss) = true: a boss unit turned friendly through owner evidence")
	}
	s := Segments(f)
	if len(s) != 1 || !equalTotals(s[0].Damage, map[string]int64{alia.ID: 3000}) || !equalTotals(s[0].Taken, map[string]int64{alia.ID: 300}) || len(s[0].Healing) != 0 {
		t.Fatalf("segments: damage %v (want alia 3000) taken %v (want alia 300)", s[0].Damage, s[0].Taken)
	}
	in := sideInput(f)
	slice := sliceFor(t, in, f.ID)
	r := playerRow(t, in, slice, alia.ID)
	if r["damage"] != float64(3000) || r["damageTaken"] != float64(300) {
		t.Fatalf("slice: damage %v (want 3000) taken %v (want 300)", r["damage"], r["damageTaken"])
	}
	if rows := rowsByPlayer(t, slice); len(rows) != 1 {
		t.Fatalf("rows (want alia only, no unknown-owner row): %v", slice["players"])
	}
	if g := enemyRow(t, slice, boss.Name); g == nil || g["damageTaken"] != float64(3000) || g["damageDone"] != float64(350) {
		t.Fatalf("boss enemy row: %v", slice["enemies"])
	}
	if g := enemyRow(t, slice, add.Name); g == nil || g["damageTaken"] != float64(50) {
		t.Fatalf("add enemy row: %v", slice["enemies"])
	}
}

// The same kill through the real builder (fights.Build): the boss's own line
// carries the advanced-log owner Alia, so the run-wide owner map names her
// and the boss-unit heuristic still picks it. The totals are 3000 / 300.
func TestBossUnitAdvancedOwnerThroughBuildStaysEnemy(t *testing.T) {
	alia := withFlags(mt.Player("Alia-Stone"), 0x511)
	boss := withFlags(mt.Creature("Practice Colossus", 44), 0xa48)
	possessed := mt.At(10500).Src(boss).Dst(alia).Damage(1, -1).Landed().Owner(alia.ID).Build()
	possessed.InfoUnit, possessed.HPMax = boss.ID, model.Some(500000)
	in := runInput(t, []model.Event{
		possessed,
		mt.At(11000).Src(alia).Dst(boss).Damage(3000, -1).Build(),
		mt.At(12000).Src(boss).Dst(alia).Damage(300, -1).Landed().Build(),
		mt.At(13000).Dst(boss).Died(0).Build(),
	})
	f := in.Result.Fights[0]
	if len(f.BossUnits) != 1 || f.BossUnits[0] != boss.ID || f.Owners[boss.ID] != alia.ID {
		t.Fatalf("premise: boss units %v owners %v", f.BossUnits, f.Owners)
	}
	s := Segments(f)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 3000}) || !equalTotals(s.Taken, map[string]int64{alia.ID: 301}) {
		t.Fatalf("segments: damage %v (want alia 3000) taken %v (want alia 301)", s.Damage, s.Taken)
	}
	slice := sliceFor(t, in, f.ID)
	if r := playerRow(t, in, slice, alia.ID); r["damage"] != float64(3000) || r["damageTaken"] != float64(301) {
		t.Fatalf("slice: damage %v taken %v", r["damage"], r["damageTaken"])
	}
	if g := enemyRow(t, slice, boss.Name); g == nil || g["damageTaken"] != float64(3000) {
		t.Fatalf("boss enemy row: %v", slice["enemies"])
	}
}

// Control: the exemption is for Pet- GUIDs, which are always a player's pet.
// fights.Build never selects one as a boss unit (it picks Creature-/Vehicle-
// units only), so only a hand-built fight can list one; it stays friendly.
func TestPetGUIDBossUnitStaysFriendly(t *testing.T) {
	alia := withFlags(mt.Player("Alia-Stone"), 0x511)
	pet := withFlags(mt.Pet("Practice Hound", alia), 0xa48)
	f, _, _ := bossOwnerKill(pet)
	if friendly, _ := friendlySide(f); !friendly(pet) {
		t.Fatal("a Pet- boss unit is a player's pet: friendly")
	}
	s := Segments(f)[0]
	if !equalTotals(s.Damage, map[string]int64{alia.ID: 50}) || len(s.Taken) != 0 {
		t.Fatalf("Pet- boss unit: damage %v (want alia 50, the pet's hit on the add) taken %v (want none)", s.Damage, s.Taken)
	}
}

// An owner chain stops at a boss unit: an add whose owner field names the
// possessed boss (add -> boss -> Alia) is not friendly through the boss.
// Alia's 200 on the add is Damage Done, its 70 on her is Damage Taken, its
// 20 on another add is credited to nobody, and it keeps its enemy row.
func TestOwnerChainStopsAtBossUnit(t *testing.T) {
	boss := withFlags(mt.Creature("Practice Colossus", 44), 0xa48)
	f, alia, imp := bossOwnerKill(boss)
	spawn := withFlags(mt.Creature("Practice Spawn", 46), 0xa48)
	spawn.OwnerID = boss.ID
	died := f.Events[len(f.Events)-1]
	f.Events = append(f.Events[:len(f.Events)-1:len(f.Events)-1],
		mt.At(12100).Src(alia).Dst(spawn).Damage(200, -1).Build(),
		mt.At(12200).Src(spawn).Dst(alia).Damage(70, -1).Landed().Build(),
		mt.At(12300).Src(spawn).Dst(imp).Damage(20, -1).Build(),
		died,
	)
	friendly, owner := friendlySide(f)
	if friendly(spawn) || owner(spawn.ID) != "" {
		t.Errorf("friendlySide(spawn) = %v, owner %q: an add turned friendly through a boss unit's owner", friendly(spawn), owner(spawn.ID))
	}
	s := Segments(f)
	if len(s) != 1 || !equalTotals(s[0].Damage, map[string]int64{alia.ID: 3200}) || !equalTotals(s[0].Taken, map[string]int64{alia.ID: 370}) || len(s[0].Healing) != 0 {
		t.Fatalf("segments: damage %v (want alia 3200) taken %v (want alia 370)", s[0].Damage, s[0].Taken)
	}
	in := sideInput(f)
	slice := sliceFor(t, in, f.ID)
	if rows := rowsByPlayer(t, slice); len(rows) != 1 {
		t.Fatalf("rows (want alia only, no unknown-owner row): %v", slice["players"])
	}
	if g := enemyRow(t, slice, spawn.Name); g == nil || g["damageTaken"] != float64(200) || g["damageDone"] != float64(90) {
		t.Fatalf("spawn enemy row: %v", slice["enemies"])
	}
}
