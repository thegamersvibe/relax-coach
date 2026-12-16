package browse

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The three lanes the release registers must take the per-fight path.
var (
	_ StreamExtra = GearExtra{}
	_ StreamExtra = Positions{}
	_ StreamExtra = Auras{}
)

// spyStream records the encode's call order. Its Write must never run: a
// streaming lane gets one replayed fight at a time instead of the night.
type spyStream struct {
	kind  string
	trace *[]string
	fail  string // fight ID whose Fight call fails
}

func (s spyStream) Kind() string { return s.kind }
func (s spyStream) Write(Night, []model.Fight) ([]ExtraObject, error) {
	*s.trace = append(*s.trace, s.kind+" write")
	return nil, errors.New("whole-night write called")
}
func (s spyStream) Begin(n Night) FightStream {
	*s.trace = append(*s.trace, fmt.Sprintf("%s begin %d", s.kind, len(n.Players)))
	return &spyFights{spy: s}
}

type spyFights struct {
	spy  spyStream
	done bool
}

func (f *spyFights) Fight(fight model.Fight) ([]ExtraObject, error) {
	*f.spy.trace = append(*f.spy.trace, f.spy.kind+" fight "+fight.ID)
	if fight.ID == f.spy.fail {
		return nil, errors.New("synthetic failure")
	}
	// Out of Seq order on purpose: the commit still orders by fight, then Seq.
	return []ExtraObject{
		{FightID: fight.ID, Seq: 1, Value: object{"kind": f.spy.kind, "events": int64(len(fight.Events))}},
		{FightID: fight.ID, Seq: 0, Value: object{"kind": f.spy.kind, "events": int64(len(fight.Events))}},
	}, nil
}
func (f *spyFights) Finish() ([]ExtraObject, error) {
	if f.done {
		return nil, errors.New("finished twice")
	}
	f.done = true
	*f.spy.trace = append(*f.spy.trace, f.spy.kind+" finish")
	// A night-level object arrives last but publishes before every fight's.
	return []ExtraObject{{Value: object{"kind": f.spy.kind, "events": int64(0)}}}, nil
}

func TestStreamExtraSeesEachReplayedFightBeforeTheNext(t *testing.T) {
	in := replayed(goldenInput(t))
	var trace []string
	load := in.LoadFight
	in.LoadFight = func(id string) (model.Fight, error) {
		trace = append(trace, "load "+id)
		return load(id)
	}
	ids := []string{}
	for _, f := range in.Result.Fights {
		ids = append(ids, f.ID)
	}
	var r Registry
	for _, x := range []Extra{spyStream{kind: "events", trace: &trace}, spyStream{kind: "positions", trace: &trace, fail: ids[0]}} {
		if err := r.Register(x); err != nil {
			t.Fatal(err)
		}
	}
	p, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"events begin 4", "positions begin 4",
		"load " + ids[0], "events fight " + ids[0], "positions fight " + ids[0],
		"load " + ids[1], "events fight " + ids[1],
		"events finish"}
	if !reflect.DeepEqual(trace, want) {
		t.Fatalf("call order:\n got %q\nwant %q", trace, want)
	}
	// The failed lane is omitted alone and never called again; the healthy
	// lane publishes night-level first, then fight order, then Seq, and its
	// objects carry each fight's full replay, not the one-event retained copy.
	got := []string{}
	for i, x := range p.Manifest.Extras {
		id := "night"
		if x.FightID != nil {
			id = *x.FightID
		}
		got = append(got, fmt.Sprintf("%s %s %d", x.Kind, id, x.Seq))
		if v := obj(t, p.Parts[len(p.Parts)-len(p.Manifest.Extras)+i].JSON); x.FightID != nil && v["events"].(float64) < 2 {
			t.Fatalf("extra %d saw the retained copy: %v", i, v)
		}
	}
	order := []string{"events night 0", "events " + ids[0] + " 0", "events " + ids[0] + " 1", "events " + ids[1] + " 0", "events " + ids[1] + " 1"}
	if !reflect.DeepEqual(got, order) {
		t.Fatalf("extras order:\n got %q\nwant %q", got, order)
	}
}

// A whole-night writer (an Extra without StreamExtra) keeps its contract: it
// still receives every fight of the night, fully replayed, in night order.
func TestWholeNightExtraStillGetsEveryReplayedFight(t *testing.T) {
	in := goldenInput(t)
	var got []model.Fight
	x := extraFunc{kind: "events", write: func(_ Night, fights []model.Fight) ([]ExtraObject, error) {
		got = fights
		return nil, nil
	}}
	var r Registry
	if err := r.Register(x); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Encode(replayed(in)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, in.Result.Fights) {
		t.Fatal("whole-night writer did not get the replayed night")
	}
}

// selection401Night has 401 pulls, so one pull has no base slice (the
// 400-slice cap). Extras must still receive it, as the whole-night API did.
func selection401Night(t *testing.T) Input {
	in := sample(t)
	base := in.Result.Fights[0]
	for i := 1; i <= 400; i++ {
		f := base
		f.ID = fmt.Sprintf("%s:%d", base.ID, i)
		f.Boss, f.Partial, f.EncounterID, f.Success = false, false, 0, model.Opt{}
		f.StartMs = base.EndMs + int64(i)*10000
		f.EndMs = f.StartMs + int64(i)
		f.Events = []model.Event{{TimeMs: f.StartMs, Kind: model.EncounterStart}}
		in.Result.Fights = append(in.Result.Fights, f)
	}
	rebind(t, &in)
	return in
}

// wholeNight hides a lane's StreamExtra form, forcing the old dispatch path.
func wholeNight(x Extra) Extra { return extraFunc{kind: x.Kind(), write: x.Write} }

// TestStreamedLanesMatchWholeNightDispatch builds every pack twice, once
// through the per-fight dispatch and once through the whole-night dispatch,
// for each lane alone and all three together, retained and replayed, and on a
// night with an unsliced pull: the bytes must be identical.
func TestStreamedLanesMatchWholeNightDispatch(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	sel := selection401Night(t)
	if p := encodeWith(t, sel, nil); len(p.Manifest.Fights) != 400 || len(sel.Result.Fights) != 401 {
		t.Fatal("fixture lost its unsliced pull")
	}
	fixtures := map[string]Input{"r10": goldenInput(t), "stream": streamNight(t, 0), "selection401": sel}
	for name, in := range fixtures {
		for _, c := range extrasConfigs(t) {
			if name != "r10" && c.name != "all-configured" {
				continue // keep the race run short; TestExtrasPackBytesPinned covers each lane
			}
			whole := []Extra{}
			for _, x := range c.writers {
				whole = append(whole, wholeNight(x))
			}
			for _, path := range []struct {
				name string
				in   Input
			}{{"retained", in}, {"replayed", replayed(in)}} {
				if name == "selection401" && path.name == "retained" {
					continue // the app's replay path is the one under test here
				}
				streamed, legacy := encodeWith(t, path.in, c.writers), encodeWith(t, path.in, whole)
				if !reflect.DeepEqual(streamed, legacy) {
					t.Fatalf("%s/%s/%s: streamed pack differs from the whole-night dispatch", name, c.name, path.name)
				}
				auras := 0
				for _, x := range streamed.Manifest.Extras {
					if x.Kind == "auras" {
						auras++
					}
				}
				if strings.HasPrefix(c.name, "a") && auras != len(path.in.Result.Fights) { // auras*, all*
					t.Fatalf("%s/%s/%s: %d aura objects for %d fights", name, c.name, path.name, auras, len(path.in.Result.Fights))
				}
			}
		}
	}
}
