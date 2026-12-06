package browse

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestSpanUsesLatestRetainedEventWithoutInventingDuration(t *testing.T) {
	for _, tc := range []struct {
		name     string
		duration model.Opt
		span     int64
		refuse   bool
	}{
		{"shorter than duration", model.Some(10000), 1000, false},
		{"exact cap without deaths", model.Some(10000), 70000, false},
		{"past cap without deaths", model.Some(10000), 70001, true},
		{"unknown duration", model.Opt{}, 90000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			f := &in.Result.Fights[0]
			f.DurationMs = tc.duration
			if !tc.duration.Present {
				// Keep the original complete boss so the night identity remains valid.
				in.Result.Fights = append(in.Result.Fights, *f)
				f = &in.Result.Fights[1]
				in.Result.Fights[0].DurationMs = model.Some(10000)
				f.ID += ":1"
				f.Partial = true
			}
			// The latest timestamp is not the final element in log order, and is
			// not a measured damage/heal event. All retained kinds own the span.
			f.Events = append(f.Events, model.Event{TimeMs: f.StartMs + tc.span, Kind: model.CastSuccess}, model.Event{TimeMs: f.StartMs + 500, Kind: model.CastSuccess})
			rebind(t, &in)
			p, err := Encode(in)
			if tc.refuse {
				if err == nil || !reflect.DeepEqual(p, Pack{}) {
					t.Fatal("oversized span did not refuse atomically", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			slice := obj(t, p.Parts[len(p.Parts)-1].JSON)
			if slice["spanMs"] != float64(tc.span) {
				t.Fatal("retained event span lost", slice["spanMs"])
			}
		})
	}
}

// This synthetic producer is also exported byte-for-byte to the site's fixture.
func TestTailDeathSitePack(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	boss := mt.Creature("Practice Sentinel", 42)
	f.Events = append(f.Events,
		mt.At(f.EndMs+2000).Src(boss).Dst(p).Damage(9, 1).Build(),
		mt.At(f.EndMs+2050).Dst(p).Died(0).Build())
	in.Result.Deaths = []model.Death{{Player: p, FightID: f.ID, TimeMs: f.EndMs + 2050, Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"}}
	rebind(t, &in)
	before := append([]byte{}, in.NightFile.Bytes...)
	pack, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	fight := obj(t, pack.Parts[1].JSON)
	d := fight["deaths"].([]any)[0].(map[string]any)
	recap := d["recap"].([]any)
	if d["atMs"] != float64(12050) || fight["spanMs"] != float64(12050) || len(recap) != 1 || recap[0].(map[string]any)["dMs"] != float64(-50) {
		t.Fatal("tail death or real recap changed", d)
	}
	if !bytes.Equal(before, in.NightFile.Bytes) {
		t.Fatal("night bytes changed")
	}
	validateSite(t, pack)
	legacy := in
	legacy.FormatVersion = 1
	if p, err := Encode(legacy); err == nil || len(p.Parts) != 0 || !bytes.Equal(before, in.NightFile.Bytes) {
		t.Fatal("legacy pack truncated a format-2 tail death")
	}
	if output := os.Getenv("BROWSE_PACK_OUT"); output != "" {
		exportPack(t, filepath.Join(output, "tail-death"), pack)
	}
}
