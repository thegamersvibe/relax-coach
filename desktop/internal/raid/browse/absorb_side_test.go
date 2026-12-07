package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// An absorb caster feeds the side decision (rules.go friendlySide) like any
// other source: same flags evidence, same pet/owner rule, one rule for every
// unit. Each caster below appears only on SPELL_ABSORBED lines, except the
// escort, whose hostile flags on its absorb line make it an enemy for the
// whole fight (one hostile event keeps a unit an enemy).
func TestAbsorbOnlyCasterTakesSideLikeAnySource(t *testing.T) {
	alia, cato := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Cato-Reed"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	lynx := withFlags(mt.Pet("Practice Lynx", cato), 0x1111)
	stray := withFlags(mt.Pet("Practice Stray", mt.Player("Elsewhere-Nobody")), 0x1228)
	stray.OwnerID = ""
	totem := withFlags(mt.Creature("Practice Totem", 48), 0x2111)
	totem.OwnerID = alia.ID
	warden := withFlags(mt.Creature("Practice Warden", 49), 0xa48)
	escort := withFlags(mt.Creature("Practice Escort", 50), 0xa18)
	hostileEscort := withFlags(escort, 0xa48)
	f := sideFight("a", 10000, []model.Actor{alia, cato},
		mt.At(11000).Src(alia).Dst(boss).Damage(100, -1).Build(),
		mt.At(11100).Src(escort).Dst(boss).Damage(7, -1).Build(),
		mt.At(11200).Src(boss).Dst(alia).Absorb(cato, 17, 10).Build(),
		mt.At(11300).Src(boss).Dst(alia).Absorb(lynx, 18, 20).Build(),
		mt.At(11400).Src(boss).Dst(alia).Absorb(stray, 19, 25).Build(),
		mt.At(11500).Src(boss).Dst(alia).Absorb(warden, 20, 40).Build(),
		mt.At(11600).Src(boss).Dst(alia).Absorb(totem, 21, 15).Build(),
		mt.At(11700).Src(boss).Dst(alia).Absorb(hostileEscort, 22, 5).Build(),
	)
	f.Owners = map[string]string{lynx.ID: cato.ID, totem.ID: alia.ID}
	in := sideInput(f)
	in.IncludeAbsorbs = true
	slice := sliceFor(t, in, f.ID)
	a, c := playerRow(t, in, slice, alia.ID), playerRow(t, in, slice, cato.ID)
	// Player: its own row. Pet- with an owner: the owner. Creature guardian
	// owned by a fight player on its own line: the owner.
	if a == nil || a["absorbs"] != float64(15) || c == nil || c["absorbs"] != float64(30) {
		t.Fatalf("alia absorbs (totem 15) %v, cato absorbs (own 10 + lynx 20) %v", a["absorbs"], c["absorbs"])
	}
	// Pet- with no owner anywhere: the unknown-owner row, as heals do.
	if u := rowsByPlayer(t, slice)[nil]; u == nil || u["absorbs"] != float64(25) || u["damage"] != float64(0) {
		t.Fatalf("unknown-owner row (stray 25): %v", u)
	}
	// Hostile-flag creature and the escort made hostile by its absorb line:
	// enemies, credited to nobody.
	if slice["unattributedAbsorbs"] != float64(45) {
		t.Fatalf("unattributed (warden 40 + escort 5) = %v", slice["unattributedAbsorbs"])
	}
	if e := enemyRow(t, slice, escort.Name); e == nil || e["damageDone"] != float64(7) {
		t.Fatalf("escort enemy row (hostile on its absorb line): %v", slice["enemies"])
	}
	if a["damage"] != float64(100) {
		t.Fatalf("alia damage %v", a["damage"])
	}
}

// The owner evidence of an absorb caster counts like any source's: a creature
// seen only as the caster of one SPELL_ABSORBED line, with hostile flags and
// its owner field naming Alia (no run-wide owner), is friendly through her, so
// its 15 is Alia's absorbs and nothing is unattributed.
func TestAbsorbCasterOwnerFieldDecidesSide(t *testing.T) {
	alia := withFlags(mt.Player("Alia-Stone"), 0x511)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	ward := withFlags(mt.Creature("Practice Ward", 51), 0xa48)
	ward.OwnerID = alia.ID
	f := sideFight("a", 10000, []model.Actor{alia},
		mt.At(11000).Src(alia).Dst(boss).Damage(100, -1).Build(),
		mt.At(11200).Src(boss).Dst(alia).Absorb(ward, 23, 15).Build(),
	)
	if friendly, _ := friendlySide(f); !friendly(ward) {
		t.Error("the caster's owner field resolves to a fight player: friendly")
	}
	in := sideInput(f)
	in.IncludeAbsorbs = true
	slice := sliceFor(t, in, f.ID)
	if a := playerRow(t, in, slice, alia.ID); a == nil || a["absorbs"] != float64(15) || slice["unattributedAbsorbs"] != float64(0) {
		t.Fatalf("alia absorbs %v (want 15), unattributed %v (want 0)", a["absorbs"], slice["unattributedAbsorbs"])
	}
}
