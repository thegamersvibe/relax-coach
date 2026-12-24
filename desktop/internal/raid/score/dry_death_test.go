package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// killingHit is the line the log writes at a death: health 0 and, whatever he
// had left, mana 0.
func killingHit(at int64, f model.Fight, p model.Actor) model.Event {
	e := hurt(at, f, p, 0)
	e.PowerType, e.Power, e.PowerMax = model.Some(0), model.Some(0), model.Some(10000)
	return e
}

// A healer who was dry before he died missed the potion, however soon the
// death came: the part and the pull are never better than with the healer alive.
func TestDeathNeverRemovesMissedPotion(t *testing.T) {
	c := manaConfig(t)
	alive, a, b, _ := manaFight()
	alive.Events = append(alive.Events, manaAt(101000, a, 50), manaAt(101000, b, 60), manaAt(120000, a, 5))
	ns := score.Score([]model.Fight{alive}, nil, nil, c)
	was, whole := manaPart(t, ns, a), playerScore(t, ns, a)
	if was.Tenths != model.Some(0) || was.Evidence.Counts["dry_opportunities"] != 1 {
		t.Fatalf("control: %+v", was)
	}
	for _, after := range []int64{100, 1800, 2499, 2500, 9000} {
		f := alive
		f.Events = append(append([]model.Event{}, alive.Events...), killingHit(120000+after-20, f, a), died(120000+after, a))
		ns := score.Score([]model.Fight{f}, nil, nil, c)
		m := manaPart(t, ns, a)
		if n := m.Evidence.Counts; m.Tenths != was.Tenths || n["dry_episodes"] != 1 || n["dry_opportunities"] != 1 || n["dry_ready_ms"] != after {
			t.Errorf("dead %d ms after going dry: %+v", after, m)
		}
		if got := playerScore(t, ns, a).Tenths; got.V > whole.Tenths.V {
			t.Errorf("dead %d ms after going dry: pull %v, alive %v", after, got, whole.Tenths)
		}
		// Drunk in that short time, it is credited.
		f.Events = append(f.Events, castBy(120050, a, majorManaPotion))
		if m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, c), a); m.Evidence.Counts["dry_credited"] != 1 {
			t.Errorf("drunk before the death at %d ms: %+v", after, m)
		}
	}
}

// Mana read at 0 health is the death, not a dry healer.
func TestManaAtZeroHealthIsNotDry(t *testing.T) {
	f, a, b, _ := manaFight()
	// The death line may come long after the killing hit.
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(101000, b, 60), killingHit(120000, f, a), died(135000, a))
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
	if n := m.Evidence.Counts; n["dry_episodes"] != 0 || n["dry_opportunities"] != 0 || n["mana_min_pct"] != 50 || n["mana_last_pct"] != 50 {
		t.Fatalf("charged for the moment of death: %+v", m)
	}
}

// A dry stretch gives one episode for its short part before a death, none
// when it only began while he was dead, and none when it was short anyway.
func TestShortDryPieces(t *testing.T) {
	for _, tc := range []struct {
		name string
		add  func(f model.Fight, a, dps model.Actor) []model.Event
		want int64
	}{
		{"dead, back and still dry", func(f model.Fight, a, _ model.Actor) []model.Event {
			return []model.Event{manaAt(120000, a, 5), died(121000, a), hurt(125000, f, a, 5000)}
		}, 1},
		{"dead, back for a moment", func(f model.Fight, a, _ model.Actor) []model.Event {
			return []model.Event{manaAt(120000, a, 5), died(121000, a), hurt(125000, f, a, 5000), manaAt(126000, a, 50)}
		}, 1},
		{"need began while he was dead", func(f model.Fight, a, dps model.Actor) []model.Event {
			return []model.Event{hurt(119000, f, dps, 10000), manaAt(120000, a, 5), died(121000, a), hurt(122000, f, dps, 5000), hurt(125000, f, a, 5000), manaAt(126000, a, 50)}
		}, 0},
		{"short and alive", func(f model.Fight, a, _ model.Actor) []model.Event {
			return []model.Event{manaAt(120000, a, 5), manaAt(122000, a, 50)}
		}, 0},
	} {
		f, a, b, dps := manaFight()
		f.Events = append(append(f.Events, manaAt(101000, a, 50), manaAt(101000, b, 60)), tc.add(f, a, dps)...)
		m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
		if got := m.Evidence.Counts["dry_episodes"]; got != tc.want {
			t.Errorf("%s: %d episodes, want %d", tc.name, got, tc.want)
		}
	}
}
