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
// line proving life (his own action, or an HP sample of his above 0), with or
// without a RESURRECT line; activity and alive_ms read that life. A periodic
// tick of his, or a sample at 0 HP, proves nothing. The pull runs 100000 to
// 160000; player 0 casts at 110000 (fixture, 1500 ms) and dies at 130000.
func TestActivityReopensAtProofOfLife(t *testing.T) {
	cast := func(at int64, a model.Actor) model.Event {
		return model.Event{TimeMs: at, Kind: model.CastSuccess, Src: a}
	}
	for _, tc := range []struct {
		name          string
		after         func(a, b model.Actor) []model.Event
		active, alive int64
	}{
		{"own cast, no rez line", func(a, b model.Actor) []model.Event {
			return []model.Event{cast(140000, a), cast(150000, a)}
		}, 1500 + 3000, 30000 + 20000},
		{"own direct heal", func(a, b model.Actor) []model.Event {
			return []model.Event{mt.At(145000).Src(a).Dst(b).Heal(500, 0).Build(), cast(150000, a)}
		}, 1500 + 1500, 30000 + 15000},
		{"own melee swing", func(a, b model.Actor) []model.Event {
			return []model.Event{{TimeMs: 145000, Kind: model.Damage, Src: a, Stream: model.SwingLanded}}
		}, 1500 + 1500, 30000 + 15000},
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
			return []model.Event{cast(140000, a), mt.At(141000).Dst(a).Died(0).Build(), cast(150000, b)}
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
