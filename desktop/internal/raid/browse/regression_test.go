package browse

import (
	"errors"
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestWireLimitsPinned(t *testing.T) {
	if limits.SliceBytes != 1048576 || limits.PackBytes != 20971520 || limits.ExtraJSONBytes != 4194304 || limits.Format2Bytes != 67108864 || limits.MaxExtras != 3000 || limits.MaxObjects != 3400 || limits.BucketMs != 1000 || limits.PlayerBucketMs != 5000 {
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
func TestPostDurationDeathRefusesInsteadOfRewriting(t *testing.T) {
	in := sample(t)
	f := in.Result.Fights[0]
	in.Result.Deaths = []model.Death{{Player: f.Players[0], FightID: f.ID, TimeMs: f.EndMs + 1, Cause: model.CauseUnresolved, OwnerKind: model.OwnerUndecided, Confidence: "low"}}
	rebind(t, &in)
	p, err := Encode(in)
	if err == nil || len(p.Parts) != 0 {
		t.Fatal("out-of-duration death silently moved")
	}
}
func TestActualTwentyMiBRefusal(t *testing.T) {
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
