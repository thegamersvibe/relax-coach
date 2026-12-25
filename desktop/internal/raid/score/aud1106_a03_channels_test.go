package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func a03Hold(src, dst model.Actor, id, start, end int64) []model.Event {
	return []model.Event{
		{TimeMs: start, Kind: model.CastSuccess, Src: src, Dst: dst, SpellID: id},
		{TimeMs: start, Kind: model.AuraApplied, Src: src, Dst: dst, SpellID: id},
		{TimeMs: end, Kind: model.AuraRemoved, Src: src, Dst: dst, SpellID: id},
	}
}

func TestA03ChannelSpans(t *testing.T) {
	f := fixture("dps", "dps")
	p, q := f.Players[0], f.Players[1]
	c := config(t)
	check := func(label string, events []model.Event, want int64) {
		t.Helper()
		f.Events = events
		facts, err := score.ActiveTimes(f, c)
		if err != nil || facts[p.ID] != model.Some(want) {
			t.Errorf("%s: got %v (%v), want %d", label, facts[p.ID], err, want)
		}
	}
	for _, id := range []int64{11675, 11700, 17314, 1316697} {
		hold := a03Hold(p, q, id, 102000, 106250)
		hold[1].TimeMs += 17
		check("target", hold, 4250)
		hold[2].TimeMs = 102350
		check("early cancel: at least one GCD", hold, 1500)
	}
	for _, id := range []int64{9863, 11684, 12051, 14295, 17402, 18610} {
		hold := a03Hold(p, p, id, 102000, 116000)
		hold[0].Dst = model.Actor{}
		hold[1].TimeMs--
		check("self before cast; start cap is not an aura lifetime", hold, 14000)
		hold[1].TimeMs = 102700
		check("delayed self", hold, 14000)
	}
	hold := a03Hold(p, q, 17314, 105000, 110000)
	check("missing removal", hold[:2], 1500)
	check("missing application", []model.Event{hold[0], hold[2]}, 1500)
	hold[2].Dst = p
	check("other target", hold, 1500)
	hold[2].Dst = q
	hold[2].Src = q
	check("other source", hold, 1500)
	hold[2].Src = p
	hold[1].TimeMs += 3000
	check("unrelated later aura", hold, 1500)
	// The pairing window is one GCD, inclusive (COMPILED D24).
	hold[1].TimeMs = hold[0].TimeMs + *c.Scoring.GCDMs
	check("aura one GCD after the cast", hold, 5000)
	hold[1].TimeMs++
	check("aura past one GCD", hold, 1500)
	first := a03Hold(p, p, 11684, 101000, 105000)
	second := a03Hold(p, p, 11684, 105000, 108500)
	second[1].Kind = model.AuraRefresh
	check("refresh before success", append(first[:2], second[1], second[0], second[2]), 7500)
	check("refresh after success", append(first[:2], second...), 7500)
}

func TestA03ChannelRecastStraddlesRemoval(t *testing.T) {
	f := fixture("dps", "dps")
	p, q := f.Players[0], f.Players[1]
	first := a03Hold(p, q, 17314, 101000, 104000)
	second := a03Hold(p, q, 17314, 104000, 107000)
	// The old aura falls off between the new success and application.
	f.Events = []model.Event{first[0], first[1], second[0], first[2], second[1], second[2]}
	got, err := score.ActiveTimes(f, config(t))
	if err != nil || got[p.ID] != model.Some(6000) {
		t.Fatal(got, err)
	}
}

func TestA03ChannelMissingCloseBeforeReapplication(t *testing.T) {
	f := fixture("dps", "dps")
	p, q := f.Players[0], f.Players[1]
	first := a03Hold(p, q, 1316697, 101000, 105000)
	second := a03Hold(p, q, 1316697, 141000, 145000)
	// No closing line for the first aura. An application (not refresh)
	// much later is not evidence that the caster kept holding it.
	f.Events = append(first[:2], second...)
	got, err := score.ActiveTimes(f, config(t))
	if err != nil || got[p.ID] != model.Some(5500) {
		t.Fatal(got, err)
	}
}

func TestA03ChannelUnionAndRevival(t *testing.T) {
	f := fixture("dps", "dps")
	p := f.Players[0]
	// Pre-pull and end tails are clipped. A stale removal after resurrection
	// does not carry the original channel into a second life.
	f.Events = append(a03Hold(p, p, 11684, 99000, 106000),
		model.Event{TimeMs: 101000, Kind: model.Damage, Src: p, Stream: model.SwingLanded},
		mt.At(104000).Dst(p).Died(0).Build(),
		model.Event{TimeMs: 105000, Kind: model.Resurrect, Dst: p})
	f.Events = append(f.Events, a03Hold(p, p, 11684, 155000, 162000)...)
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, config(t)), p)
	counts := part(t, n, "activity").Evidence.Counts
	if counts["active_ms"] != 9000 || counts["alive_ms"] != 59000 || counts["fight_ms"] != 60000 || counts["active_ms"] > counts["alive_ms"] {
		t.Fatal(counts)
	}
}

func TestA03ChannelPassiveControls(t *testing.T) {
	f := fixture("dps", "dps")
	p, q := f.Players[0], f.Players[1]
	pet := mt.Pet("Copper Wisp", p)
	f.Owners = map[string]string{pet.ID: p.ID}
	f.Events = a03Hold(p, p, 11684, 101000, 107000)
	f.Events = append(f.Events, a03Hold(p, q, 11672, 110000, 122000)...)
	f.Events = append(f.Events, a03Hold(p, q, 9841, 112000, 124000)...)
	f.Events = append(f.Events, a03Hold(pet, pet, 11684, 135000, 141000)...)
	f.Events = append(f.Events, model.Event{TimeMs: 130000, Kind: model.Damage, Stream: model.SwingLanded, Src: pet, Dst: q})
	for _, k := range []model.Kind{model.Heal, model.Damage, model.Missed} {
		for _, id := range []int64{11672, 9841, 11684} {
			f.Events = append(f.Events, model.Event{TimeMs: 119000, Kind: k, Src: p, Dst: q, Periodic: true, SpellID: id})
		}
	}
	got, err := score.ActiveTimes(f, config(t))
	if err != nil || got[p.ID] != model.Some(9000) || got[q.ID] != model.Some(0) {
		t.Fatal(got, err)
	}
}

func TestA03ChannelHealerNeed(t *testing.T) {
	f := fixture("healer", "healer")
	p, q := f.Players[0], f.Players[1]
	f.Events = append(f.Events, model.Event{TimeMs: 100000, InfoUnit: q.ID, HP: model.Some(50), HPMax: model.Some(100)}, model.Event{TimeMs: 150000, InfoUnit: q.ID, HP: model.Some(100), HPMax: model.Some(100)})
	f.Events = append(f.Events, a03Hold(p, p, 9863, 146000, 153000)...)
	n := playerScore(t, score.Score([]model.Fight{f}, nil, nil, config(t)), p)
	counts := part(t, n, "activity").Evidence.Counts
	if counts["active_ms"] != 8500 || counts["need_active_ms"] != 5500 || counts["need_ms"] != 50000 {
		t.Fatal(counts)
	}
}

func TestA03ChannelEngagement(t *testing.T) {
	f := wipe(engaged(fixture("dps", "dps", "dps", "dps"), 1), "c")
	p := f.Players[1]
	c := config(t)
	h := a03Hold(p, p, 11684, 120000, 126000)
	f.Events = append(f.Events, h[1], model.Event{TimeMs: 121000, Src: p, Dst: p, Kind: model.Damage, Periodic: true, SpellID: 11684}, h[2])
	if _, drop := dropNight([]model.Fight{f}, c); len(drop) != 1 || drop[0].Observed != 1 {
		t.Fatal(drop)
	}
	f.Events = append(f.Events, h[0])
	n, drop := dropNight([]model.Fight{f}, c)
	if len(drop) != 0 || part(t, playerScore(t, n, p), "activity").Evidence.Counts["active_ms"] != 6000 {
		t.Fatal("success must engage and earn the hold", drop)
	}
}

func TestA03ChannelOnOff(t *testing.T) {
	c := config(t)
	for _, length := range []int64{4000, 6000, 9000} {
		f := fixture("dps", "dps", "dps")
		p := f.Players[0]
		for _, q := range f.Players[1:] {
			f.Events = append(f.Events, model.Event{TimeMs: 120000, Kind: model.CastSuccess, Src: q}, model.Event{TimeMs: 125000, Kind: model.CastSuccess, Src: q})
		}
		hold := a03Hold(p, p, 11684, 120000, 120000+length)
		f.Events = append(f.Events, hold[0])
		off := score.Score([]model.Fight{f}, nil, nil, c)
		f.Events = append(f.Events, hold[1:]...)
		on := score.Score([]model.Fight{f}, nil, nil, c)
		for _, a := range f.Players {
			x, y := playerScore(t, off, a), playerScore(t, on, a)
			u, v := part(t, x, "activity"), part(t, y, "activity")
			if !x.Rank.Present || !y.Rank.Present || !x.Tenths.Present || !y.Tenths.Present || !u.Tenths.Present || !v.Tenths.Present {
				t.Fatal("unscored comparison")
			}
			if a.ID == p.ID {
				if u.Evidence.Counts["active_ms"] != 3000 || v.Evidence.Counts["active_ms"] != 1500+length || u.Tenths.V >= v.Tenths.V || x.Fights[0].Tenths.V >= y.Fights[0].Tenths.V || x.Tenths.V >= y.Tenths.V || x.Rank.V <= y.Rank.V {
					t.Errorf("hold %d: activity %v -> %v, fight %v -> %v, night %v -> %v, rank %v -> %v", length, u.Tenths, v.Tenths, x.Fights[0].Tenths, y.Fights[0].Tenths, x.Tenths, y.Tenths, x.Rank, y.Rank)
				}
			} else if u.Evidence.Counts["active_ms"] != v.Evidence.Counts["active_ms"] || u.Tenths != v.Tenths || x.Fights[0].Tenths != y.Fights[0].Tenths || x.Tenths != y.Tenths || x.Rank.V >= y.Rank.V {
				t.Error("unchanged median: peer scores must hold, only rank follows the overtaking player")
			}
		}
	}
}
