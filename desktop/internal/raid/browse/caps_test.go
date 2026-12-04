package browse

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"strings"
	"testing"
)

func TestFightSelection401AndBossOverflow(t *testing.T) {
	in := sample(t)
	base := in.Result.Fights[0]
	for i := 1; i <= 400; i++ {
		f := base
		f.ID = fmt.Sprintf("%s:%d", base.ID, i)
		f.Boss = false
		f.Partial = false
		f.EncounterID = 0
		f.Success = model.Opt{}
		f.StartMs = base.EndMs + int64(i)*10000
		f.EndMs = f.StartMs + int64(i)
		f.Events = []model.Event{{TimeMs: f.StartMs, Kind: model.EncounterStart}}
		in.Result.Fights = append(in.Result.Fights, f)
	}
	rebind(t, &in)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Manifest.Fights) != 400 || len(p.Parts) != 401 {
		t.Fatal("fight cap not enforced")
	}
	rows := obj(t, p.Parts[0].JSON)["fights"].([]any)
	if len(rows) != 401 || rows[0].(map[string]any)["hasSlice"] != true || rows[1].(map[string]any)["hasSlice"] != false || rows[2].(map[string]any)["hasSlice"] != true {
		t.Fatal("selection order")
	}
	for i := range in.Result.Fights {
		f := &in.Result.Fights[i]
		f.Boss = true
		f.ID = fmt.Sprintf("%064x", i+1)
		f.EncounterID = 42
		f.DurationMs = model.Some(1)
		f.Success = model.Some(0)
	}
	rebind(t, &in)
	p, err = Encode(in)
	if !errors.Is(err, ErrLimit) || len(p.Parts) != 0 {
		t.Fatal("boss overflow not atomic", err)
	}
}
func TestRefusesChangedNightAndUnsafeIDs(t *testing.T) {
	for _, mutate := range []func(*Input){func(in *Input) {
		in.NightFile.Bytes = append([]byte{}, in.NightFile.Bytes...)
		in.NightFile.Bytes[0] = '['
	}, func(in *Input) { in.Result.Fights[0].ID = strings.Repeat("b", 64) }, func(in *Input) { in.Result.Fights[0].ID = "../../escape"; rebind(t, in) }} {
		in := sample(t)
		mutate(&in)
		p, err := Encode(in)
		if err == nil || len(p.Parts) != 0 || len(p.ManifestJSON) != 0 {
			t.Fatal("accepted unbound/unsafe input")
		}
	}
	in := sample(t)
	in.Result.Fights[0].Boss = false
	in.Result.Fights[0].Partial = true
	p, err := Encode(in)
	if err == nil || len(p.Parts) != 0 {
		t.Fatal("bossless pack")
	}
}
func TestSliceAndPackCapExactBoundaries(t *testing.T) {
	in := sample(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var total, largest int
	for _, part := range p.Parts {
		total += len(part.JSON)
		largest = max(largest, len(part.JSON))
	}
	cap := limits
	cap.SliceBytes = largest
	cap.PackBytes = total
	if _, err := encode(in, cap); err != nil {
		t.Fatal("exact cap refused", err)
	}
	cap.PackBytes = total - 1
	if p, err := encode(in, cap); !errors.Is(err, ErrLimit) || len(p.Parts) != 0 {
		t.Fatal("total cap escaped", err)
	}
	cap = limits
	cap.SliceBytes = 1
	if p, err := encode(in, cap); !errors.Is(err, ErrLimit) || len(p.Parts) != 0 {
		t.Fatal("slice cap escaped", err)
	}
}
func TestOversizedSliceDegradesOnlySeries(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	f.EndMs = f.StartMs + 600000
	f.DurationMs = model.Some(600000)
	event := f.Events[0]
	f.Events = nil
	for i := 0; i < 120; i++ {
		e := event
		e.TimeMs = f.StartMs + int64(i)*5000
		f.Events = append(f.Events, e)
		e.Src, e.Dst = e.Dst, e.Src
		f.Events = append(f.Events, e)
	}
	rebind(t, &in)
	full, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	cap := limits
	cap.SliceBytes = len(full.Parts[1].JSON) - 1
	smaller, err := encode(in, cap)
	if err != nil {
		t.Fatal(err)
	}
	a, b := obj(t, full.Parts[1].JSON), obj(t, smaller.Parts[1].JSON)
	if b["playerBucketMs"] != 2*a["playerBucketMs"].(float64) {
		t.Fatal("no coarsening")
	}
	if !bytes.Equal(full.Parts[0].JSON, smaller.Parts[0].JSON) {
		t.Fatal("totals changed")
	}
	cap.SliceBytes = len(smaller.Parts[1].JSON) - 1
	dropped, err := encode(in, cap)
	if err != nil {
		t.Fatal(err)
	}
	row := obj(t, dropped.Parts[1].JSON)["players"].([]any)[0].(map[string]any)
	if row["series"].(map[string]any)["damageTaken"] != nil {
		t.Fatal("series not dropped")
	}
}
