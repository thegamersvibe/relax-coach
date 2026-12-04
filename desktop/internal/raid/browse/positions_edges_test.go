package browse

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestPositionsEnemiesBossesPetsAndStableOrder(t *testing.T) {
	p := mt.Player("Synthetic Scout")
	boss, pet := mt.Creature("Practice Boss", 99), mt.Creature("Practice Companion", 98)
	f := model.Fight{ID: "start:1", EndMs: 3000, Players: []model.Actor{p}, BossUnits: []string{boss.ID}, Owners: map[string]string{pet.ID: p.ID}}
	for i := 0; i < 32; i++ {
		a := mt.Creature(fmt.Sprintf("Practice Add %02d", i), int64(i+1))
		f.Events = append(f.Events, positionEvent(100, a, p, a.ID, int64(100+i), 200))
		if i >= 2 {
			f.Events = append(f.Events, positionEvent(1100, a, p, a.ID, int64(200+i), 300))
		}
	}
	f.Events = append(f.Events, positionEvent(2200, boss, p, boss.ID, 700, 800), positionEvent(2200, pet, p, pet.ID, 600, 700))
	got, first := readPositions(t, Night{Players: f.Players}, f)
	if len(got.Tracks) != 32 {
		t.Fatalf("tracks=%d, want 30 enemies + boss + pet", len(got.Tracks))
	}
	kinds := map[string]int{}
	for _, tr := range got.Tracks {
		kinds[tr.Kind]++
		if tr.Player != nil || tr.Name == nil {
			t.Fatalf("bad nonplayer: %+v", tr)
		}
		if *tr.Name == "Practice Add 00" || *tr.Name == "Practice Add 01" {
			t.Fatal("not ranked by observed samples")
		}
		if tr.Kind == "boss" && (len(tr.Facing) != 1 || tr.Facing[0] != nil) {
			t.Fatal("model has no facing: must be unknown, never zero")
		}
		if tr.Kind != "boss" && tr.Facing != nil {
			t.Fatal("nonboss facing leaked")
		}
	}
	if !reflect.DeepEqual(kinds, map[string]int{"enemy": 30, "boss": 1, "pet": 1}) {
		t.Fatal(kinds)
	}
	_, second := readPositions(t, Night{Players: f.Players}, f)
	if !bytes.Equal(first, second) {
		t.Fatal("nondeterministic bytes")
	}
}

func TestPositionsDeathUsesExactPriorObservationAndAge(t *testing.T) {
	p, foe := mt.Player("Synthetic Scout"), mt.Creature("Practice Guardian", 1)
	f := model.Fight{ID: "start:1", EndMs: 8000, Players: []model.Actor{p}, Events: []model.Event{
		positionEvent(900, foe, p, p.ID, 900, 900), // deliberately out of timestamp order
		mt.At(850).Dst(p).Died(0).Build(),
		positionEvent(100, foe, p, p.ID, 100, 100),
		mt.At(6901).Dst(p).Died(0).Build(),
		mt.At(500).Dst(p).Died(1).Build(),
	}}
	got, _ := readPositions(t, Night{Players: f.Players}, f)
	if len(got.Deaths) != 2 {
		t.Fatalf("deaths=%+v", got.Deaths)
	}
	if d := got.Deaths[0]; d.AtMs != 850 || d.AgeMs != 750 || d.X != 0 || d.Y != 0 {
		t.Fatalf("future sample used: %+v", d)
	}
	if d := got.Deaths[1]; d.AtMs != 6901 || d.AgeMs != 6001 || d.X != 16 || d.Y != 16 {
		t.Fatalf("stale sample age lost: %+v", d)
	}
}

func TestPositionsQuantisationAndMissingData(t *testing.T) {
	for delta := int64(-10001); delta <= 10001; delta++ {
		if math.Abs(float64(positionQuantize(delta))*0.5-float64(delta)/100) > 0.5 {
			t.Fatalf("roundtrip %d", delta)
		}
	}
	p, foe := mt.Player("Synthetic Scout"), mt.Creature("Practice Guardian", 1)
	f := model.Fight{ID: "start:1", EndMs: 4000, Players: []model.Actor{p}, Events: []model.Event{
		positionEvent(1, p, foe, "", 1, 2), positionEvent(2, p, foe, p.ID, 0, 0),
		{TimeMs: 3, InfoUnit: p.ID, X: model.Some(3)}, mt.At(1000).Dst(p).Died(0).Build(),
	}}
	objects, err := (Positions{}).Write(Night{Players: f.Players}, []model.Fight{f})
	if err != nil || len(objects) != 0 {
		t.Fatalf("absent positions got %v %v", objects, err)
	}
	f.Events = append(f.Events, positionEvent(3100, p, foe, p.ID, 50, 100))
	got, _ := readPositions(t, Night{Players: f.Players}, f)
	if got.Tracks[0].From != 3 || len(got.Tracks[0].XY) != 2 || len(got.Deaths) != 0 {
		t.Fatalf("backfilled before first observation: %+v", got)
	}
}

func TestPositionsRefuseUnsafeClockCoordinatesAndAllocation(t *testing.T) {
	p := mt.Player("Synthetic Scout")
	base := model.Fight{ID: "start:1", EndMs: 1000, Players: []model.Actor{p}, Events: []model.Event{positionEvent(100, p, p, p.ID, 50, 100)}}
	for _, change := range []func(*model.Fight){
		func(f *model.Fight) { f.EndMs = math.MaxInt64 },
		func(f *model.Fight) { f.Events[0].X = model.Some(math.MinInt64) },
		func(f *model.Fight) {
			f.EndMs = int64(limits.ExtraJSONBytes) * 1000
			f.Events = append(f.Events, model.Event{TimeMs: f.EndMs})
		},
	} {
		f := base
		f.Events = append([]model.Event(nil), base.Events...)
		change(&f)
		if objects, err := (Positions{}).Write(Night{Players: f.Players}, []model.Fight{f}); err == nil || objects != nil {
			t.Fatal("unsafe positions accepted")
		}
	}
}
