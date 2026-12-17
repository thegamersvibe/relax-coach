package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// corpseTicks turns player p's own lines into periodic ticks (a DoT or HoT
// still running), which prove no life (scoring 1.10.4): fixtures where p is
// dead from the pull keep him observed with no life after the death. A cast
// becomes a periodic heal on himself with no amount.
func corpseTicks(events []model.Event, p model.Actor) []model.Event {
	out := make([]model.Event, 0, len(events))
	for _, e := range events {
		if e.Src.ID == p.ID {
			switch e.Kind {
			case model.Damage, model.Heal:
				e.Periodic = true
			default:
				e = model.Event{TimeMs: e.TimeMs, Kind: model.Heal, Src: p, Dst: p, Periodic: true}
			}
		}
		out = append(out, e)
	}
	return out
}

// Scoring 1.10.4: after a death the player is alive again from the first
// line whose advanced block shows him above 0 HP (his own cast or swing, or a
// hit or heal he takes), with or without a RESURRECT line; activity and
// alive_ms read that life. A line of his without his own sample proves
// nothing: a dead player's procs and bleeds still log him as the source (a
// heal, or a hit that is not marked periodic, describing its target). Nor do
// a periodic tick or a sample at 0 HP. The pull runs 100000 to 160000;
// player 0 casts at 110000 (fixture, 1500 ms) and dies at 130000.
func TestActivityReopensAtProofOfLife(t *testing.T) {
	cast := func(at int64, a model.Actor) model.Event {
		return model.Event{TimeMs: at, Kind: model.CastSuccess, Src: a}
	}
	alive := func(e model.Event, hp int64) model.Event {
		e.InfoUnit, e.HP = e.Src.ID, model.Some(hp)
		return e
	}
	for _, tc := range []struct {
		name          string
		after         func(a, b model.Actor) []model.Event
		active, alive int64
	}{
		{"own cast above 0 HP, no rez line", func(a, b model.Actor) []model.Event {
			return []model.Event{alive(cast(140000, a), 1632), cast(150000, a)}
		}, 1500 + 3000, 30000 + 20000},
		{"own melee swing above 0 HP", func(a, b model.Actor) []model.Event {
			return []model.Event{alive(model.Event{TimeMs: 145000, Kind: model.Damage, Src: a, Dst: b, Stream: model.SwingLanded}, 900)}
		}, 1500 + 1500, 30000 + 15000},
		{"own cast with no sample", func(a, b model.Actor) []model.Event {
			return []model.Event{cast(140000, a), cast(150000, a)}
		}, 1500, 30000},
		{"own cast at 0 HP", func(a, b model.Actor) []model.Event {
			return []model.Event{alive(cast(140000, a), 0)}
		}, 1500, 30000},
		{"own heal describing its target (a death proc)", func(a, b model.Actor) []model.Event {
			h := mt.At(130002).Src(a).Dst(b).Heal(500, 0).Build()
			h.InfoUnit, h.HP = b.ID, model.Some(5778)
			return []model.Event{h}
		}, 1500, 30000},
		{"own hit not marked periodic, describing its target (a bleed)", func(a, b model.Actor) []model.Event {
			return []model.Event{{TimeMs: 140000, Kind: model.Damage, Src: a, Dst: b, InfoUnit: b.ID, HP: model.Some(449274)}}
		}, 1500, 30000},
		{"damage taken with HP above 0", func(a, b model.Actor) []model.Event {
			return []model.Event{{TimeMs: 140000, Kind: model.Damage, Src: b, Dst: a, InfoUnit: a.ID, HP: model.Some(2000)}, cast(150000, a)}
		}, 1500 + 1500, 30000 + 20000},
		{"periodic tick only", func(a, b model.Actor) []model.Event {
			return []model.Event{{TimeMs: 140000, Kind: model.Heal, Src: a, Dst: b, Periodic: true}}
		}, 1500, 30000},
		{"sample at 0 HP only", func(a, b model.Actor) []model.Event {
			return []model.Event{{TimeMs: 140000, Kind: model.Damage, Src: b, Dst: a, InfoUnit: a.ID, HP: model.Some(0)}}
		}, 1500, 30000},
		{"another unit's sample above 0", func(a, b model.Actor) []model.Event {
			return []model.Event{{TimeMs: 140000, Kind: model.Damage, Src: b, Dst: a, InfoUnit: b.ID, HP: model.Some(2000)}}
		}, 1500, 30000},
		{"another player's action", func(a, b model.Actor) []model.Event {
			return []model.Event{cast(140000, b)}
		}, 1500, 30000},
		{"dies again", func(a, b model.Actor) []model.Event {
			return []model.Event{alive(cast(140000, a), 1632), mt.At(141000).Dst(a).Died(0).Build(), cast(150000, a)}
		}, 1500 + 1000, 30000 + 1000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fixture("dps", "dps")
			a, b := f.Players[0], f.Players[1]
			f.Events = append(f.Events, mt.At(130000).Dst(a).Died(0).Build())
			f.Events = append(f.Events, tc.after(a, b)...)
			p := part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, config(t)), a), "activity")
			if p.Evidence.Counts["active_ms"] != tc.active || p.Evidence.Counts["alive_ms"] != tc.alive {
				t.Fatalf("active_ms=%d alive_ms=%d, want %d/%d", p.Evidence.Counts["active_ms"], p.Evidence.Counts["alive_ms"], tc.active, tc.alive)
			}
		})
	}
}
