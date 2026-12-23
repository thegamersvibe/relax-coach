package pipeline

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestA07WhyAbsorbIsOneRoll(t *testing.T) {
	tank := model.Actor{ID: "Player-1-88"}
	m := model.Event{TimeMs: 10, Kind: model.Missed, Sub: model.SubSwingMissed, MissType: "ABSORB", Absorbed: model.Some(90), Src: swingClaw, Dst: tank}
	h := model.Event{TimeMs: 11, Kind: model.Damage, Stream: model.SwingLanded, Amount: model.Some(0), Absorbed: model.Some(90), Src: swingClaw, Dst: tank, Crushing: true}
	f := model.Fight{Boss: true, MeleeUnits: []string{swingClaw.ID}, Events: []model.Event{m, h}}
	if got := pullSwings(f)[tank.ID]; got == nil || got.swings != 1 || got.landed != 1 || got.crushing != 1 || got.hitTotal.Int64() != 90 {
		t.Fatalf("Why does not show one landed roll: %+v", got)
	}
}
