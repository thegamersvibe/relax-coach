package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestA03ChannelCache(t *testing.T) {
	in := sample(t)
	f := in.Result.Fights[0]
	p := f.Players[0]
	f.Events = append(f.Events, model.Event{TimeMs: 11000, Kind: model.AuraApplied, Src: p, Dst: p, SpellID: 11684}, model.Event{TimeMs: 11000, Kind: model.CastSuccess, Src: p, SpellID: 11684}, model.Event{TimeMs: 17000, Kind: model.AuraRemoved, Src: p, Dst: p, SpellID: 11684})
	cache := ActivityCache{}
	for range 2 {
		got, err := cache.measure(f, in.Config, score.ActiveTimes)
		if err != nil || got[p.ID] != model.Some(6000) {
			t.Fatal(got, err)
		}
	}
}
