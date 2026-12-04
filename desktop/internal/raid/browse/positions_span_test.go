package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestPositionsRetainTailAndUseLatestEventSpan(t *testing.T) {
	p := mt.Player("Synthetic Scout")
	f := model.Fight{ID: "start:1", EndMs: 10000, DurationMs: model.Some(10000), Players: []model.Actor{p}, Events: []model.Event{
		positionEvent(9000, p, p, p.ID, 100, 200),
		mt.At(12050).Dst(p).Died(0).Build(),
		positionEvent(12000, p, p, p.ID, 300, 400), // file clock went backwards
	}}
	got, _ := readPositions(t, Night{Players: f.Players}, f)
	if got.Steps != 13 || len(got.Deaths) != 1 || got.Deaths[0].AtMs != 12050 || got.Deaths[0].AgeMs != 50 {
		t.Fatalf("retained tail lost: %+v", got)
	}
	tr := got.Tracks[0]
	if tr.XY[len(tr.XY)-2] != 4 || tr.XY[len(tr.XY)-1] != 4 {
		t.Fatal("tail position lost", tr)
	}
}

func TestPositionsDoNotInventSamplesBeyondRetainedSpan(t *testing.T) {
	p := mt.Player("Synthetic Scout")
	for _, at := range []int64{0, 1000, 1200} {
		f := model.Fight{ID: "start:1", EndMs: 8000, DurationMs: model.Some(8000), Players: []model.Actor{p}, Events: []model.Event{positionEvent(at, p, p, p.ID, 50, 100)}}
		got, _ := readPositions(t, Night{Players: f.Players}, f)
		if int64(got.Steps-1)*1000 > at || len(got.Tracks) != 1 {
			t.Fatalf("samples beyond retained span %d: %+v", at, got)
		}
	}
}

func TestPositionsSpanTailLimitExactAndPast(t *testing.T) {
	p := mt.Player("Synthetic Scout")
	for _, extra := range []int64{60000, 60001} {
		f := model.Fight{ID: "start:1", EndMs: 10000, DurationMs: model.Some(10000), Players: []model.Actor{p}, Events: []model.Event{positionEvent(10000+extra, p, p, p.ID, 50, 100)}}
		objects, err := (Positions{}).Write(Night{Players: f.Players}, []model.Fight{f})
		if extra == 60000 && (err != nil || len(objects) != 1) {
			t.Fatal("exact tail cap refused", err)
		}
		if extra == 60001 && (err == nil || objects != nil) {
			t.Fatal("past tail cap accepted")
		}
	}
}
