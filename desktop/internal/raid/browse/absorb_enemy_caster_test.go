package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Absorb credit asks the side decision first, as damage and healing do: a
// shield cast by a unit that is an enemy in this fight is credited to nobody,
// even when a row path exists for it (a creature with a run-wide owner,
// hostile here; a hostile guardian the type bits list as unowned). Both go to
// unattributedAbsorbs and neither opens the unknown-owner row.
func TestAbsorbFromEnemyCasterCreditsNobody(t *testing.T) {
	alia, cato := withFlags(mt.Player("Alia-Stone"), 0x511), withFlags(mt.Player("Cato-Reed"), 0x512)
	boss := withFlags(mt.Creature("Practice Golem", 43), 0xa48)
	thrall := withFlags(mt.Creature("Practice Thrall", 51), 0xa48)
	sentry := withFlags(mt.Creature("Practice Sentry", 47), 0x2a48)
	f := sideFight("a", 10000, []model.Actor{alia, cato},
		mt.At(11000).Src(alia).Dst(boss).Damage(100, -1).Build(),
		mt.At(11100).Src(boss).Dst(alia).Absorb(cato, 17, 10).Build(),
		mt.At(11200).Src(boss).Dst(alia).Absorb(thrall, 18, 60).Build(),
		mt.At(11300).Src(boss).Dst(alia).Absorb(sentry, 19, 35).Build(),
	)
	f.Owners = map[string]string{thrall.ID: alia.ID}
	f.Unowned = []string{sentry.ID}
	in := sideInput(f)
	in.IncludeAbsorbs = true
	slice := sliceFor(t, in, f.ID)
	a, c := playerRow(t, in, slice, alia.ID), playerRow(t, in, slice, cato.ID)
	if a == nil || a["absorbs"] != float64(0) || c == nil || c["absorbs"] != float64(10) {
		t.Fatalf("alia absorbs %v (want 0: the thrall is an enemy here), cato %v (want 10)", a["absorbs"], c["absorbs"])
	}
	if rows := rowsByPlayer(t, slice); rows[nil] != nil || len(rows) != 2 {
		t.Fatalf("rows (no unknown-owner row for the hostile sentry): %v", slice["players"])
	}
	if slice["unattributedAbsorbs"] != float64(95) {
		t.Fatalf("unattributed (thrall 60 + sentry 35) = %v", slice["unattributedAbsorbs"])
	}
}
