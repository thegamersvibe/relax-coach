package browse

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type positionsWire struct {
	Kind, FightID string
	Truncated     bool
	StepMs, Steps int
	Origin        [2]float64
	Unit          float64
	Bounds        [4]int64
	Tracks        []struct {
		Player   *int
		Name     *string
		Kind     string
		From     int
		XY, Gaps []int64
		Facing   []*int64
	}
	Deaths []struct {
		Player            int
		AtMs, X, Y, AgeMs int64
	}
}

func positionEvent(at int64, source, target model.Actor, unit string, x, y int64) model.Event {
	return model.Event{TimeMs: at, Kind: model.CastSuccess, Src: source, Dst: target, InfoUnit: unit, X: model.Some(x), Y: model.Some(y)}
}
func readPositions(t *testing.T, night Night, f model.Fight) (positionsWire, []byte) {
	t.Helper()
	objects, err := (Positions{}).Write(night, []model.Fight{f})
	if err != nil || len(objects) != 1 {
		t.Fatalf("objects=%v err=%v", objects, err)
	}
	if objects[0].FightID != f.ID || objects[0].Seq != 0 {
		t.Fatal("wrong descriptor")
	}
	b, err := result.Canonical(objects[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	var out positionsWire
	if err = json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out, b
}
func TestPositionsSamplingUsesInfoUnitAndMarksGaps(t *testing.T) {
	p, enemy := mt.Player("Synthetic Scout"), mt.Creature("Practice Guardian", 1)
	f := model.Fight{ID: "start:1", StartMs: 0, EndMs: 4000, Players: []model.Actor{p}, Events: []model.Event{
		positionEvent(100, enemy, p, p.ID, 10025, -2075),
		positionEvent(900, enemy, p, p.ID, 10100, -2100),
		positionEvent(2100, enemy, p, p.ID, 9950, -2000),
		{TimeMs: 4000, Kind: model.Other}, // retained span
	}}
	got, _ := readPositions(t, Night{Players: f.Players}, f)
	if got.Kind != "positions" || got.Steps != 4 || got.StepMs != 1000 || got.Unit != 0.5 || got.Origin != [2]float64{100.25, -20.75} {
		t.Fatalf("header=%+v", got)
	}
	if len(got.Tracks) != 1 || got.Tracks[0].Kind != "player" || got.Tracks[0].Player == nil || *got.Tracks[0].Player != 0 || got.Tracks[0].Name != nil {
		t.Fatalf("wrong InfoUnit tracks=%+v", got.Tracks)
	}
	tr := got.Tracks[0]
	if tr.From != 0 || !reflect.DeepEqual(tr.XY, []int64{2, -1, 2, -1, -2, 2, -2, 2}) || !reflect.DeepEqual(tr.Gaps, []int64{1, 3}) {
		t.Fatalf("track=%+v", tr)
	}
}
