package browse

import (
	"bytes"
	"fmt"
	"math/rand"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestPositionsDeathCapClipsEarliestFirst(t *testing.T) {
	for _, count := range []int{2000, 2001} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			p := mt.Player("Synthetic Scout")
			f := model.Fight{ID: "start:1", Players: []model.Actor{p}, Events: []model.Event{positionEvent(0, p, p, p.ID, 100, 100)}}
			// Reverse the file timestamps: the kept deaths must still be earliest.
			for i := count; i > 0; i-- {
				f.Events = append(f.Events, mt.At(int64(i)).Dst(p).Died(0).Build())
			}
			got, raw := readPositions(t, Night{Players: f.Players}, f)
			if len(got.Deaths) != 2000 || got.Truncated != (count > 2000) {
				t.Fatalf("deaths=%d truncated=%v", len(got.Deaths), got.Truncated)
			}
			for i, d := range got.Deaths {
				if d.AtMs != int64(i+1) {
					t.Fatal("not earliest-first", i, d.AtMs)
				}
			}
			_, again := readPositions(t, Night{Players: f.Players}, f)
			if !bytes.Equal(raw, again) {
				t.Fatal("death clipping drift")
			}
		})
	}
}

func TestPositionsStepCapClipsWithoutMovingFutureSamples(t *testing.T) {
	const cap = 1048576
	p := mt.Player("Synthetic Scout")
	for _, steps := range []int{cap, cap + 1} {
		f := model.Fight{ID: "start:1", Players: []model.Actor{p}, Events: []model.Event{
			positionEvent(int64(cap)*1000-1, p, p, p.ID, 100, 100),
		}}
		if steps > cap {
			f.Events = append(f.Events, positionEvent(int64(cap)*1000+1, p, p, p.ID, 9999, 9999))
		}
		got, _ := readPositions(t, Night{Players: f.Players}, f)
		if got.Steps != cap || got.Truncated != (steps > cap) || got.Tracks[0].From != cap-1 || got.Tracks[0].XY[0] != 0 {
			t.Fatalf("step clipping moved a future observation: steps=%d truncated=%v track=%+v", got.Steps, got.Truncated, got.Tracks[0])
		}
	}
	t.Run("equality at clipped boundary", func(t *testing.T) {
		f := model.Fight{ID: "start:1", Players: []model.Actor{p}, Events: []model.Event{
			positionEvent(int64(cap)*1000-1, p, p, p.ID, 100, 100),
			positionEvent(int64(cap)*1000, p, p, p.ID, 9999, 9999),
			{TimeMs: int64(cap)*1000 + 1},
		}}
		got, _ := readPositions(t, Night{Players: f.Players}, f)
		if got.Steps != cap || !got.Truncated || got.Tracks[0].From != cap-1 || got.Tracks[0].XY[0] != 0 {
			t.Fatalf("boundary observation moved into retained prefix: %+v", got.Tracks[0])
		}
	})
	// A late-only track has no valid point in the supported prefix. Return the
	// clipping failure to the shared dispatcher; never invent an earlier point.
	f := model.Fight{ID: "start:1", Players: []model.Actor{p}, Events: []model.Event{positionEvent(int64(cap)*1000+1, p, p, p.ID, 100, 100)}}
	out, err := (Positions{}).Write(Night{Players: f.Players}, []model.Fight{f})
	if err == nil || len(out) != 0 {
		t.Fatal("unrepresentable late-only track escaped the step cap")
	}
}

func TestPositionsDeathAfterLastKeptStep(t *testing.T) {
	last := positionSample{at: 1000, x: 100, y: 100}
	unit := &positionUnit{id: "synthetic", kind: "player", player: 0, first: last, samples: map[int]positionSample{1: last}}
	value, err := positionValue("start:1", []*positionUnit{unit}, 2, []positionDeath{
		{player: 0, at: 2000, last: last},
		{player: 0, at: 2001, last: last},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	deaths := value["deaths"].([]any)
	if len(deaths) != 1 || deaths[0].(object)["atMs"] != int64(2000) {
		t.Fatal("death outside clipped steps retained", deaths)
	}
}

func TestPositionsPointAndWireClipping(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	p, q := mt.Player("Synthetic Scout"), mt.Player("Synthetic Medic")
	f := model.Fight{ID: "start:1", Players: []model.Actor{p, q}, Events: []model.Event{
		positionEvent(0, p, p, p.ID, 100, 100), positionEvent(500, q, q, q.ID, 200, 200),
		mt.At(1000).Dst(p).Died(0).Build(), mt.At(1000).Dst(q).Died(0).Build(),
		{TimeMs: 600000000},
	}}
	got, raw := readPositions(t, Night{Players: f.Players}, f)
	if !got.Truncated || len(got.Tracks) != 1 || *got.Tracks[0].Player != 0 {
		t.Fatal("point cap did not retain the earliest equally-sampled track")
	}
	if len(raw) > limits.ExtraJSONBytes {
		t.Fatal("raw wire cap exceeded")
	}
	points := 0
	for _, tr := range got.Tracks {
		points += len(tr.XY) / 2
	}
	if points > 1048576 || got.Steps > 1048576 {
		t.Fatal("sample cap exceeded")
	}
	for _, d := range got.Deaths {
		if d.Player != 0 {
			t.Fatal("death retained without its track")
		}
	}
	_, again := readPositions(t, Night{Players: f.Players}, f)
	if !bytes.Equal(raw, again) {
		t.Fatal("size clipping drift")
	}
}

func TestPositionsCompressedWireClipping(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	const steps = 6000
	f := model.Fight{ID: "start:1"}
	units := []*positionUnit{}
	rng := rand.New(rand.NewSource(91))
	for i := 0; i < 20; i++ {
		a := model.Actor{ID: fmt.Sprintf("Pet-synthetic-%02d", i), Name: fmt.Sprintf("Synthetic unit %02d", i)}
		u := &positionUnit{id: a.ID, kind: "pet", name: a.Name, samples: map[int]positionSample{}}
		for step := 0; step < steps; step++ {
			s := positionSample{at: int64(step) * 1000, x: rng.Int63n(1000000000000) + 1, y: rng.Int63n(1000000000000) + 1}
			if step == 0 {
				u.first = s
			}
			u.samples[step] = s
			f.Events = append(f.Events, positionEvent(s.at, a, a, a.ID, s.x, s.y))
		}
		units = append(units, u)
	}
	f.Events = append(f.Events, model.Event{TimeMs: steps * 1000})
	control, err := positionValue(f.ID, units, steps, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	full, _, err := makePart(document{}, "", control)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.JSON) > limits.ExtraJSONBytes || len(full.Gzip) <= limits.SliceBytes {
		t.Fatalf("fixture must isolate gzip pressure: raw=%d gzip=%d", len(full.JSON), len(full.Gzip))
	}
	out, err := (Positions{}).Write(Night{}, []model.Fight{f})
	if err != nil || len(out) != 1 {
		t.Fatal("gzip overflow refused rather than clipped", err)
	}
	part, _, err := makePart(document{}, "", out[0].Value)
	if err != nil || len(part.JSON) > limits.ExtraJSONBytes || len(part.Gzip) > limits.SliceBytes || out[0].Value["truncated"] != true {
		t.Fatal("wire overflow escaped", err)
	}
	tracks := out[0].Value["tracks"].([]any)
	if len(tracks) != 10 || tracks[0].(object)["name"] != "Synthetic unit 00" || tracks[9].(object)["name"] != "Synthetic unit 09" {
		t.Fatal("size clipping lost deterministic rank order")
	}
	t.Logf("gzip-only pressure: raw=%d gzip=%d; clipped raw=%d gzip=%d", len(full.JSON), len(full.Gzip), len(part.JSON), len(part.Gzip))
}

func TestPositionsValidatorDeathBoundary(t *testing.T) {
	if err := validatePositionCounts(0, 0, 0, 2000, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := validatePositionCounts(0, 0, 0, 2001, 1, 1); err == nil {
		t.Fatal("death cap bypassed")
	}
}
