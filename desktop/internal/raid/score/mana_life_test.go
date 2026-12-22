package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D10 (second opinion #9): need-aware Activity and wasted mana read the
// player views' life and range rules: effective revival or proven life,
// harm only in range, no SwingSource or corpse hits, and forced idle only
// from qualifying dry episodes.

// wastedFight: a dry episode from 120 s to the end with a same-spec peer, so
// wasted mana is measured only when harm lands inside the episode.
func wastedFight() (model.Fight, model.Actor, model.Actor) {
	f, a, b, dps := manaFight()
	f.Specs = map[string]string{a.ID: "PRIEST.holy", b.ID: "PRIEST.holy"}
	f.Events = append(f.Events, mt.At(102000).Src(a).Dst(dps).Heal(1000, 1000).Build(), mt.At(102000).Src(b).Dst(dps).Heal(1000, 100).Build(),
		manaAt(101000, b, 60), manaAt(101000, a, 50), manaAt(120000, a, 5), castBy(121000, a, majorManaPotion))
	return f, a, dps
}

func wastedMeasured(t *testing.T, f model.Fight, a model.Actor) int64 {
	t.Helper()
	return manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a).Evidence.Counts["measured.wasted_mana"]
}

func TestManaHarmFollowsLifeAndRange(t *testing.T) {
	// A positive health sample after a death proves life: need resumes.
	f, a, _, dps := manaFight()
	f.Events = append(f.Events, mt.At(110000).Src(dps).Dst(dps).Died(0).Build(), hurt(115000, f, dps, 5000))
	if n := part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a), "activity").Evidence.Counts["need_ms"]; n != 54000 {
		t.Errorf("need after proven life: %d ms, want 54000", n)
	}

	// A raw RESURRECT contradicted by a 0 HP sample is no revival: a hit on
	// the corpse is no harm.
	w, wa, wd := wastedFight()
	dead := mt.At(118000).Src(wd).Dst(wd).Died(0).Build()
	res := model.Event{TimeMs: 119000, Kind: model.Resurrect, Src: wa, Dst: wd, SpellID: 2006}
	zero := model.Event{TimeMs: 119500, InfoUnit: wd.ID, HP: model.Some(0), HPMax: model.Some(10000)}
	corpse := mt.At(130000).Src(model.Actor{ID: w.BossUnits[0]}).Dst(wd).Damage(1000, -1).Build()
	w.Events = append(w.Events, dead, res, zero, corpse)
	if got := wastedMeasured(t, w, wa); got != 0 {
		t.Errorf("a corpse hit after a contradicted resurrection counted as harm")
	}

	// A death out of heal range is no harm.
	w, wa, wd = wastedFight()
	far := model.Event{TimeMs: 124000, InfoUnit: wd.ID, X: model.Some(100000), Y: model.Some(100000)}
	near := model.Event{TimeMs: 100500, InfoUnit: wa.ID, X: model.Some(0), Y: model.Some(0)}
	// the other priest, hurt and in range, keeps the need (and the episode) on
	w.Events = append(w.Events, near, far, hurt(101000, w, w.Players[1], 5000), mt.At(125000).Src(wd).Dst(wd).Died(0).Build())
	if got := wastedMeasured(t, w, wa); got != 0 {
		t.Errorf("a death out of range counted as harm")
	}

	// A swing-source duplicate line is no harm.
	w, wa, wd = wastedFight()
	swing := mt.At(130000).Src(model.Actor{ID: w.BossUnits[0]}).Dst(wd).Damage(1000, -1).Build()
	swing.Stream = model.SwingSource
	w.Events = append(w.Events, swing)
	if got := wastedMeasured(t, w, wa); got != 0 {
		t.Errorf("a SwingSource line counted as harm")
	}
}

// A 300 ms dip below the dry line is not a dry episode, so it forces no idle.
func TestManaForcedIdleNeedsQualifyingEpisode(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, castBy(101000, a, majorManaPotion), castBy(101000, a, darkRune), manaAt(101000, a, 50), manaAt(120000, a, 5), manaAt(120300, a, 50))
	act := part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a), "activity")
	if n := act.Evidence.Counts; n["forced_idle_ms"] != 0 {
		t.Fatalf("a sub-threshold dip forced idle: %v", n)
	}
}
