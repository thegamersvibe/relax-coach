package browse

import (
	"bytes"
	"errors"
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"reflect"
	"testing"
)

func TestWireLimitsPinned(t *testing.T) {
	if limits.SliceBytes != 1048576 || limits.PackBytes != 20971520 || limits.ExtraJSONBytes != 4194304 || limits.Format2Bytes != 67108864 || limits.MaxExtras != 3000 || limits.MaxObjects != 3400 || limits.BucketMs != 1000 || limits.PlayerBucketMs != 5000 || limits.MaxTailMs != 60000 {
		t.Fatalf("wire budget drift: %+v", limits)
	}
}
func TestZeroDurationCannotDiscardMeasuredActions(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	f.DurationMs = model.Some(0)
	rebind(t, &in)
	p, err := Encode(in)
	if err == nil || len(p.Parts) != 0 {
		t.Fatal("measured action silently discarded")
	}
}
func TestTailDeathUsesRetainedSpanInsteadOfDuration(t *testing.T) {
	for _, tc := range []struct {
		name        string
		span, death int64
		refuse      bool
	}{
		{"tail", 12050, 12050, false},
		{"past span", 12050, 12051, true},
		{"past span within duration", 1000, 1001, true},
		{"exact sanity cap", 70000, 70000, false},
		{"past sanity cap", 70001, 12050, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := sample(t)
			f := &in.Result.Fights[0]
			f.Events = append(f.Events, model.Event{TimeMs: f.StartMs + tc.span, Kind: model.UnitDied, Dst: f.Players[0]})
			in.Result.Deaths = []model.Death{{Player: f.Players[0], FightID: f.ID, TimeMs: f.StartMs + tc.death, Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"}}
			rebind(t, &in)
			before := append([]byte{}, in.NightFile.Bytes...)
			p, err := Encode(in)
			if tc.refuse {
				if err == nil || !reflect.DeepEqual(p, Pack{}) {
					t.Fatal("invalid span/death did not refuse atomically", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			b, s := obj(t, p.Parts[0].JSON), obj(t, p.Parts[1].JSON)
			summary := b["fights"].([]any)[0].(map[string]any)
			if p.Manifest.FormatVersion != 2 || len(p.Manifest.Extras) != 0 || !bytes.Contains(p.ManifestJSON, []byte(`"extras":[]`)) || b["formatVersion"] != float64(2) || s["formatVersion"] != float64(2) {
				t.Fatal("new packs must use format 2 even without extras")
			}
			if summary["spanMs"] != float64(tc.span) || s["spanMs"] != float64(tc.span) || summary["durationMs"] != float64(10000) || s["deaths"].([]any)[0].(map[string]any)["atMs"] != float64(tc.death) {
				t.Fatal("span, duration or death rewritten")
			}
			if !bytes.Equal(before, in.NightFile.Bytes) {
				t.Fatal("night file changed")
			}
		})
	}
}
func TestActualTwentyMiBRefusal(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	in := fortyPlayerNight(t)
	base := in.Result.Fights[0]
	original := append([]model.Death{}, in.Result.Deaths[:40]...)
	in.Result.Fights = nil
	in.Result.Deaths = nil
	in.Result.Scores = nil
	for i := 0; i < 70; i++ {
		f := base
		f.ID = fmt.Sprintf("%064x", i+1)
		in.Result.Fights = append(in.Result.Fights, f)
		for _, d := range original {
			d.FightID = f.ID
			in.Result.Deaths = append(in.Result.Deaths, d)
		}
	}
	rebind(t, &in)
	p, err := Encode(in)
	if !errors.Is(err, ErrLimit) || len(p.Parts) != 0 || len(p.ManifestJSON) != 0 {
		t.Fatal("real 20 MiB JSON pack cap not enforced", err)
	}
}
