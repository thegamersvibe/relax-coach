package model_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// listedAt43 answers as cfg.InstanceKind does for a listed raid 43 with
// raid_group_size_above 5: size 0 (no evidence) or above 5 is a listed raid.
func listedAt43(id, size int64) (model.RunKind, bool) {
	if id == 43 && (size <= 0 || size > 5) {
		return model.RunRaid, true
	}
	if size > 5 {
		return model.RunRaid, false
	}
	return model.RunUnknown, false
}

// A fight with no run context (a score-only builder, a JSON round trip)
// keeps the listing's size-0 answer. Inside a run the guard left unlisted, a
// fight with no size evidence does not take it: it reads as the unlisted map.
func TestAdmissionKindSizeZeroListedOnlyWithoutRunContext(t *testing.T) {
	free := model.Fight{InstanceID: 43}
	if kind, listed := free.AdmissionKind(listedAt43); kind != model.RunRaid || !listed {
		t.Fatalf("no run context: kind=%v listed=%v want listed raid", kind, listed)
	}
	inRun := model.Fight{InstanceID: 43, RunContext: true}
	if kind, listed := inRun.AdmissionKind(listedAt43); kind != model.RunUnknown || listed {
		t.Fatalf("unlisted run, size 0: kind=%v listed=%v want unknown", kind, listed)
	}
	// Size evidence still decides inside the run.
	big := model.Fight{InstanceID: 43, RunContext: true, ObservedGroupSize: 10}
	if kind, listed := big.AdmissionKind(listedAt43); kind != model.RunRaid || !listed {
		t.Fatalf("unlisted run, ten observed: kind=%v listed=%v want listed raid", kind, listed)
	}
	// A listed run lends its admission as before.
	listedRun := model.Fight{InstanceID: 43, RunInstanceID: 43, RunContext: true}
	if kind, listed := listedRun.AdmissionKind(listedAt43); kind != model.RunRaid || !listed {
		t.Fatalf("listed run: kind=%v listed=%v want listed raid", kind, listed)
	}
}
