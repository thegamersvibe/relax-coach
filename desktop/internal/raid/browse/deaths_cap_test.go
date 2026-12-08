package browse

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The site reader (browsePack.ts BROWSE_MAX_FIGHT_DEATHS) refuses a fight slice
// or a browse index summary holding more than 500 deaths, whole. The writer
// carries the same number: a fight over it refuses the whole pack with
// ErrLimit, like more than 400 boss fights. Deaths are never trimmed, and the
// night file and scoring are untouched (night and raw uploads are kept).
func TestFightDeathsCapAsRuled(t *testing.T) {
	if limits.FightDeaths != 500 {
		t.Fatalf("fight deaths cap %d, want 500", limits.FightDeaths)
	}
}

// withDeaths gives fight i of the input n deaths of its first player, at
// distinct offsets inside the fight, and rebinds the night file.
func withDeaths(t *testing.T, in *Input, i, n int) {
	t.Helper()
	f := in.Result.Fights[i]
	for k := 0; k < n; k++ {
		in.Result.Deaths = append(in.Result.Deaths, model.Death{Player: f.Players[0], FightID: f.ID, TimeMs: f.StartMs + int64(k), Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"})
	}
	rebind(t, in)
}

func TestFightDeathsAtCapWrittenUnchanged(t *testing.T) {
	in := sample(t)
	withDeaths(t, &in, 0, limits.FightDeaths)
	for _, version := range []int{1, 2} {
		in.FormatVersion = version
		p, err := Encode(in)
		if err != nil {
			t.Fatalf("format %d: 500 deaths refused: %v", version, err)
		}
		slice := obj(t, p.Parts[1].JSON)["deaths"].([]any)
		summary := obj(t, p.Parts[0].JSON)["fights"].([]any)[0].(map[string]any)
		if len(slice) != limits.FightDeaths || summary["deaths"] != float64(limits.FightDeaths) {
			t.Fatalf("format %d: slice %d deaths, summary %v", version, len(slice), summary["deaths"])
		}
		for k, d := range slice {
			if d.(map[string]any)["atMs"] != float64(k) {
				t.Fatalf("format %d: death %d moved to %v", version, k, d.(map[string]any)["atMs"])
			}
		}
		// The writer reads the cap from its bounds (so the open build below
		// really has no cap): one lower refuses these 500 deaths.
		tight := limits
		tight.FightDeaths = limits.FightDeaths - 1
		if q, err := encode(in, tight); !errors.Is(err, ErrLimit) || !reflect.DeepEqual(q, Pack{}) {
			t.Fatalf("format %d: cap not read from the writer's bounds: %v", version, err)
		}
		// Exactly at the cap the pack is byte-identical to one built without it.
		open := limits
		open.FightDeaths = 1 << 30
		ref, err := encode(in, open)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(ref.ManifestJSON, p.ManifestJSON) || len(ref.Parts) != len(p.Parts) {
			t.Fatalf("format %d: cap changed the manifest", version)
		}
		for k := range p.Parts {
			if !bytes.Equal(ref.Parts[k].JSON, p.Parts[k].JSON) || !bytes.Equal(ref.Parts[k].Gzip, p.Parts[k].Gzip) {
				t.Fatalf("format %d: cap changed part %d", version, k)
			}
		}
	}
}

func TestFightDeathsOverCapRefusesWholePack(t *testing.T) {
	in := sample(t)
	withDeaths(t, &in, 0, limits.FightDeaths+1)
	before := append([]byte{}, in.NightFile.Bytes...)
	for _, version := range []int{1, 2} {
		in.FormatVersion = version
		p, err := Encode(in)
		if !errors.Is(err, ErrLimit) || !reflect.DeepEqual(p, Pack{}) {
			t.Fatalf("format %d: 501 deaths not refused whole: %v", version, err)
		}
		// The registry path (extras) shares the refusal.
		p, err = (&Registry{}).Encode(in)
		if !errors.Is(err, ErrLimit) || !reflect.DeepEqual(p, Pack{}) {
			t.Fatalf("format %d: registry kept a pack over the deaths cap: %v", version, err)
		}
	}
	if !bytes.Equal(before, in.NightFile.Bytes) {
		t.Fatal("night file changed")
	}
}

// The index summary carries every fight's deaths count, including a pull with
// no stored slice (hasSlice false), so that pull over the cap refuses too; at
// the cap it is listed with its count.
func TestFightDeathsCapCoversSummaryWithoutSlice(t *testing.T) {
	for _, n := range []int{limits.FightDeaths, limits.FightDeaths + 1} {
		in := sample(t)
		base := in.Result.Fights[0]
		for i := 1; i <= 400; i++ {
			f := base
			f.ID = fmt.Sprintf("%s:%d", base.ID, i)
			f.Boss, f.Partial, f.EncounterID, f.Success = false, false, 0, model.Opt{}
			f.StartMs = base.EndMs + int64(i)*10000
			f.EndMs = f.StartMs + 1000 + int64(i)
			f.DurationMs = model.Opt{}
			f.Events = []model.Event{{TimeMs: f.StartMs, Kind: model.EncounterStart}, {TimeMs: f.StartMs + 1000, Kind: model.EncounterEnd}}
			in.Result.Fights = append(in.Result.Fights, f)
		}
		withDeaths(t, &in, 1, n) // the shortest pull: not selected
		p, err := Encode(in)
		if n > limits.FightDeaths {
			if !errors.Is(err, ErrLimit) || !reflect.DeepEqual(p, Pack{}) {
				t.Fatalf("501 deaths on a slice-less pull not refused whole: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		row := obj(t, p.Parts[0].JSON)["fights"].([]any)[1].(map[string]any)
		if row["hasSlice"] != false || row["deaths"] != float64(n) {
			t.Fatalf("slice-less pull row %v", row)
		}
	}
}
