package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.12 bear lookup, review r2 (مانع on 4ff3f9e1) and the N3 ruling (hermes).

// F1: an AuraRemoved of a form he is NOT in must not clear the form he is in.
// Same-ms reversed order, as the combat log writes a shift: cat 0-60%, then
// at 60% "Applied bear" logged BEFORE "Removed cat", bear to the end. Bear
// 40% of the form time is unclear: never the feral (cat) cell.
func TestDruidForm_RemovedOtherFormKeepsCurrent(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred),
			applied(s+n*6/10, d, formDireBearAura), removed(s+n*6/10, d, formCatAura), cast(s+n*8/10, d, abilityMaul)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	n := f.DurationMs.V
	wantFormCounts(t, druid, n-n*6/10, n*6/10, 0, "removed other form")
	wantNotApplicable(t, druid, "removed other form")
}

// F1 (the back-fill stays): a Removed while the state is unknown still says
// he was in that form from the pull, then no form.
func TestDruidForm_RemovedWhileUnknownStillBackfills(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{removed(s+n*9/10, d, formDireBearAura)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	n := f.DurationMs.V
	wantFormCounts(t, druid, n*9/10, 0, n-n*9/10, "removed while unknown")
	wantCell(t, druid, bearMedian, "removed while unknown")
}

// F2: events come in log order, never sorted by time. An event stamped past
// the pull's end must not stop the walk: the in-window Maul after it, while
// he is in cat, is a conflict, so the pull is unclear.
func TestDruidForm_EventPastEndDoesNotStopTheWalk(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred),
			cast(s+n+5000, d, abilityShred), cast(s+n/2, d, abilityMaul)}
	})
	druid, _ := druidOutput(t, f, druidConfig(t, ""), false)
	wantNotApplicable(t, druid, "event past the end")
}

// N3 (hermes ruling): on an unclear pull a DRUID.feral player's output part is
// not applicable. It leaves the denominator the way a not-built part does: no
// peer fallback, no cat cell, no bear cell; the card label is exact.
// Activity, mechanics, utility and preparation score as usual, and the pull
// stays in the night (the core rule does not drop it).
func TestDruidForm_UnclearOutputNotApplicable(t *testing.T) {
	// 13 Dec 3483 shape: bear 52 / cat 46 / none 2.
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{cast(s+1000, d, abilityMaul), removed(s+n*52/100, d, formDireBearAura), applied(s+n*54/100, d, formCatAura), cast(s+n*60/100, d, abilityShred)}
	})
	c := druidConfig(t, "")
	got := druidNight(t, f, c)
	fs := got.Fights[0]
	wantNotApplicable(t, part(t, got, "output"), "unclear")
	if fs.UnrankedReason != "" {
		t.Fatalf("an unclear pull's N/A output dropped the pull: reason %q", fs.UnrankedReason)
	}

	// The other parts are exactly what they are without the snapshot.
	none := c
	none.Forever = nil
	plain := druidNight(t, f, none)
	for _, name := range []string{"activity", "mechanics", "utility", "preparation"} {
		if g, w := part(t, got, name), part(t, plain, name); !reflect.DeepEqual(g, w) {
			t.Fatalf("%s moved on an unclear pull:\n got %+v\nwant %+v", name, g, w)
		}
	}

	// Denominator: the fight's score and coverage are those of the same pull
	// with output weighing nothing (output out of the role total).
	zero := none
	zero.Scoring.Weights.DPS.Output = 0
	want := druidNight(t, f, zero).Fights[0]
	if !fs.Tenths.Present || fs.Tenths != want.Tenths || fs.Coverage != want.Coverage {
		t.Fatalf("unclear pull fight score %v coverage %d, want %v coverage %d (output out of the denominator)", fs.Tenths, fs.Coverage, want.Tenths, want.Coverage)
	}
	if peer := druidNight(t, f, none).Fights[0]; peer.Tenths == fs.Tenths && peer.Coverage == fs.Coverage {
		t.Fatalf("fixture cannot tell N/A from the peer path: %v/%d", peer.Tenths, peer.Coverage)
	}

	// A night whose only pull is N/A for output has no output to rank on: the
	// core rule still blocks the rank (never a rank from activity alone).
	if got.Rank.Present || got.UnrankedReason != model.CorePartReason("output") {
		t.Fatalf("night rank %v reason %q, want unranked %q", got.Rank, got.UnrankedReason, model.CorePartReason("output"))
	}
}

// A decided pull and a non-druid are untouched by N3: their output is scored.
func TestDruidForm_DecidedOutputStillScored(t *testing.T) {
	f := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formDireBearAura), cast(s+1000, d, abilityMaul)}
	})
	druid, control := druidOutput(t, f, druidConfig(t, ""), false)
	for what, p := range map[string]model.Part{"bear pull": druid, "control": control} {
		if !p.Tenths.Present || p.Evidence.Text == "Output not scored: form changed during this pull" {
			t.Fatalf("%s: output not scored: %+v", what, p)
		}
	}
}

// druidNight scores f alone and returns the druid's night.
func druidNight(t *testing.T, f model.Fight, c cfg.Config) model.NightScore {
	t.Helper()
	n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, c)
	n.Fight(f, nil)
	for _, s := range n.Result() {
		if s.PlayerID == f.Players[0].ID {
			return s
		}
	}
	t.Fatal("druid has no night")
	return model.NightScore{}
}

// wantNotApplicable fails unless p is the N3 not-applicable output part: no
// points, no coverage, no baseline (no cell, no peer path), the exact card
// label, and only the druid_form_* evidence with druid_form_unclear=1.
func wantNotApplicable(t *testing.T, p model.Part, what string) {
	t.Helper()
	if p.Name != "output" || p.Tenths.Present || p.Coverage != 0 || p.Provisional || p.Baseline != "" || p.BaselineEntries.Present || p.NotBuilt {
		t.Fatalf("%s: output scored on an unclear pull: %+v", what, p)
	}
	if p.Evidence.Text != "Output not scored: form changed during this pull" {
		t.Fatalf("%s: label %q", what, p.Evidence.Text)
	}
	if p.Evidence.Counts["druid_form_unclear"] != 1 {
		t.Fatalf("%s: unclear pull not marked druid_form_unclear: %v", what, p.Evidence.Counts)
	}
	if rest := withoutFormCounts(p.Evidence.Counts); len(rest) != 0 {
		t.Fatalf("%s: an N/A output carries peer or cell evidence: %v", what, rest)
	}
}
