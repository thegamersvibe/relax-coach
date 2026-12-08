package browse

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestSliceGzipCapIndependentOfJSON(t *testing.T) {
	// A tiny canonical object expands under gzip. This reaches the compressed
	// ceiling independently; ordinary large JSON fixtures hit the raw cap first.
	value := object{}
	part, _, err := makePart(document{}, "tiny", value)
	if err != nil {
		t.Fatal(err)
	}
	if len(part.Gzip) <= len(part.JSON) {
		t.Fatal("fixture does not isolate gzip")
	}
	cap := limits
	cap.SliceBytes = len(part.Gzip)
	if _, _, err := boundedPart(document{}, "tiny", value, false, cap); err != nil {
		t.Fatal("exact gzip boundary", err)
	}
	cap.SliceBytes--
	got, digest, err := boundedPart(document{}, "tiny", value, false, cap)
	if !errors.Is(err, ErrLimit) || !reflect.DeepEqual(got, Part{}) || digest != (Digest{}) {
		t.Fatalf("gzip-only overflow admitted: %v", err)
	}
}

func TestFinalPackCapIncludesBrowse(t *testing.T) {
	in := sample(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	cap := limits
	cap.PackBytes = len(p.Parts[0].JSON) + len(p.Parts[1].JSON)
	if _, err := encode(in, cap); err != nil {
		t.Fatal("exact final cap", err)
	}
	cap.PackBytes--
	if len(p.Parts[1].JSON) > cap.PackBytes {
		t.Fatal("running cap masks final cap")
	}
	got, err := encode(in, cap)
	if !errors.Is(err, ErrLimit) || !reflect.DeepEqual(got, Pack{}) {
		t.Fatal("browse bytes escaped final cap", err)
	}
}

func TestRunningPackCapStopsBeforeNextSlice(t *testing.T) {
	in := sample(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	later := in.Result.Fights[0]
	later.ID = strings.Repeat("b", 64)
	later.Events = append([]model.Event(nil), later.Events...)
	later.Events[0].TimeMs = later.StartMs - 1
	in.Result.Fights = append(in.Result.Fights, later)
	rebind(t, &in)
	if got, err := encode(in, limits); err == nil || !strings.Contains(err.Error(), "outside usable fight clock") || !reflect.DeepEqual(got, Pack{}) {
		t.Fatal("later-slice refusal control not reached", err)
	}
	cap := limits
	cap.PackBytes = len(p.Parts[1].JSON) - 1
	got, err := encode(in, cap)
	// Once the first slice exceeds the budget, do not build another slice or
	// reach its invalid event clock. This pins early refusal, not just final size.
	if !errors.Is(err, ErrLimit) || !reflect.DeepEqual(got, Pack{}) {
		t.Fatal("over-budget pack continued to later slice", err)
	}
}

func recapInput(t *testing.T) Input {
	t.Helper()
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	e := mt.At(18000).Src(mt.Creature("Practice Sentinel", 42)).Dst(p).Damage(20, -1).Build()
	e.InfoUnit, e.HP, e.HPMax = p.ID, model.Some(10), model.Some(100)
	f.Events = append(f.Events, e, mt.At(19000).Dst(p).Died(0).Build())
	in.Result.Deaths = []model.Death{{Player: p, FightID: f.ID, TimeMs: 19000, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided}}
	return in
}

func TestRecapRejectsFutureLogRows(t *testing.T) {
	in := recapInput(t)
	f := &in.Result.Fights[0]
	future := f.Events[1]
	future.TimeMs, future.Amount = 19500, model.Some(55)
	f.Events = append(f.Events[:2], future, f.Events[2]) // backward clock at death
	_, slice := parsedFight(t, in)
	recap := slice["deaths"].([]any)[0].(object)["recap"].([]any)
	if len(recap) != 1 || recap[0].(object)["dMs"] != float64(-1000) || recap[0].(object)["amount"] != float64(20) {
		t.Fatal("future log row entered pre-death recap", recap)
	}
}

func TestRecapHPBelongsToVictim(t *testing.T) {
	for _, infoUnit := range []string{"", "Creature-other", "victim"} {
		in := recapInput(t)
		f := &in.Result.Fights[0]
		if infoUnit == "victim" {
			f.Events[1].InfoUnit = f.Players[0].ID
		} else {
			f.Events[1].InfoUnit = infoUnit
		}
		_, slice := parsedFight(t, in)
		row := slice["deaths"].([]any)[0].(object)["recap"].([]any)[0].(object)
		if infoUnit == "victim" {
			if row["hp"] != float64(10) || row["hpMax"] != float64(100) {
				t.Fatal("victim HP lost", row)
			}
		} else if row["hp"] != nil || row["hpMax"] != nil {
			t.Fatal("another unit's HP copied onto victim", row)
		}
	}
}
