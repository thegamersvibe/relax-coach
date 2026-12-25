package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Ruling (hermes, 14 Dec): a carrier splash hit with no damage amount still
// counts toward carrier splash. Splash counts whether the carrier stood on
// people; avoidable damage is amount-based, so only a no-amount avoidable hit
// leaves that part unmeasured.
func TestCarrierSplashWithoutAmountStillCounts(t *testing.T) {
	// The carrier is the retired 3345 entry's.
	c := gharalisOfficerConfig(t, retiredGharalis, "")
	f := officerCarrierFight(t, c)
	a := f.Players[0]
	want := avoidableCounts(t, f, c, a)
	if want.Evidence.Counts["carrier_splash_hits"] != 1 || want.Evidence.Counts["measured.avoidable"] != 1 {
		t.Fatalf("control: one charged splash hit, measured: %+v", want.Evidence.Counts)
	}
	bare := f
	bare.Events = append([]model.Event(nil), f.Events...)
	n := 0
	for i, e := range bare.Events {
		if e.Src.ID == a.ID && e.Dst.ID == f.Players[1].ID && e.SpellID > 0 && e.Amount.Present {
			bare.Events[i].Amount, bare.Events[i].Overkill = model.Opt{}, model.Opt{}
			n++
		}
	}
	if n != 1 {
		t.Fatalf("fixture: %d splash lines, want 1", n)
	}
	got := avoidableCounts(t, bare, c, a)
	for _, k := range []string{"carrier_splash_hits", "measured.avoidable", "points_tenths.avoidable"} {
		if got.Evidence.Counts[k] != want.Evidence.Counts[k] {
			t.Errorf("%s = %d without the amount, want %d (as with it)", k, got.Evidence.Counts[k], want.Evidence.Counts[k])
		}
	}
}

// F1 (Astra): the officer carrier count is written exactly when the built-in
// carrier count is. A part that returns unmeasured before the carrier stage
// (an avoidable hit with no amount, no max health of his in the log) writes
// neither carrier_splash_hits nor officer_carrier_hits.<id>; nothing else
// changes.
func TestOfficerCarrierCountOnlyWithBuiltInCarrierCount(t *testing.T) {
	t.Parallel()
	// The carrier is the retired Reeking Miasma rule on the listed spell
	// 1328846 (Boiling Water moved to 1298630), so the officer entry names it.
	section := `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"weight":0.5}],"progressBosses":[]}`
	c := gharalisOfficerConfig(t, gharalisCarrierOnListed, section)
	f := officerCarrierFight(t, c)
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	if p := avoidableCounts(t, f, c, a); p.Evidence.Counts["officer_carrier_hits.1328846"] != 1 || p.Evidence.Counts["carrier_splash_hits"] != 1 {
		t.Fatalf("control: both carrier counts written: %+v", p.Evidence.Counts)
	}
	noAmount := mt.At(104000).Src(boss).Dst(a).Spell(gharalisWaterSpell(t, c), "Boiling Water").Damage(30000, 0).Build()
	noAmount.Amount, noAmount.Overkill = model.Opt{}, model.Opt{}
	missing := f
	missing.Events = append(append([]model.Event(nil), f.Events...), noAmount)
	noMaxHP := f
	noMaxHP.Events = nil
	for _, e := range f.Events {
		if e.InfoUnit != a.ID {
			noMaxHP.Events = append(noMaxHP.Events, e)
		}
	}
	for name, g := range map[string]model.Fight{"missing amount": missing, "no max health": noMaxHP} {
		p := avoidableCounts(t, g, c, a)
		if p.Evidence.Counts["measured.avoidable"] != 0 {
			t.Fatalf("%s: control: unmeasured: %+v", name, p.Evidence.Counts)
		}
		if _, ok := p.Evidence.Counts["carrier_splash_hits"]; ok {
			t.Fatalf("%s: control: no built-in carrier count: %+v", name, p.Evidence.Counts)
		}
		if got, ok := p.Evidence.Counts["officer_carrier_hits.1328846"]; ok {
			t.Errorf("%s: officer_carrier_hits.1328846 = %d on a part with no built-in carrier count", name, got)
		}
	}
}
