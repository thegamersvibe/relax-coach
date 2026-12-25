package fights

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// smallGuard classifies as cfg.InstanceKind does with instances.json listing
// 43 as a raid (listed) or not: a listed raid with a group of 1 to 5 answers
// as the unlisted map would.
func smallGuard(listed bool) func(id, size int64) (model.RunKind, bool) {
	return func(id, size int64) (model.RunKind, bool) {
		if listed && id == 43 && (size <= 0 || size > 5) {
			return model.RunRaid, true
		}
		if size > 5 {
			return model.RunRaid, false
		}
		return model.RunUnknown, false
	}
}

// A three-player run of a listed raid lends no listed-raid admission to its
// fights in the one-pass read either: the run is unlisted and unknown, and
// each fight is unscored for its instance, exactly as with the map unlisted.
func TestListedRaidSmallGroupRunLendsNoAdmission(t *testing.T) {
	es := append([]model.Event{raidZone(1)}, instanceBoss(7, 1000, 43, 3)...)
	es = append(es, instanceBoss(8, 200000, 43, 3)...)
	read := func(listed bool) Run {
		p := params()
		p.InstanceKind = smallGuard(listed)
		return only(t, build(t, es, p))
	}
	was, now := read(false), read(true)
	if now.Kind != model.RunUnknown || now.Listed {
		t.Fatalf("kind=%v listed=%v want unknown, unlisted", now.Kind, now.Listed)
	}
	for i, f := range now.Fights {
		if f.RunInstanceID != 0 || now.Details[i].UnscoredReason != "unknownInstance" {
			t.Fatalf("fight %d: run instance=%d unscored=%q", i, f.RunInstanceID, now.Details[i].UnscoredReason)
		}
	}
	if !reflect.DeepEqual(was.Details, now.Details) || !reflect.DeepEqual(was.Fights, now.Fights) {
		t.Fatal("listing changed a small group's fights")
	}
	// Control: a full raid there is a listed raid and lends its admission.
	big := append([]model.Event{raidZone(1)}, instanceBoss(7, 1000, 43, 20)...)
	p := params()
	p.InstanceKind = smallGuard(true)
	run := only(t, build(t, big, p))
	if run.Kind != model.RunRaid || !run.Listed || run.Fights[0].RunInstanceID != 43 {
		t.Fatalf("full raid: kind=%v listed=%v run instance=%d", run.Kind, run.Listed, run.Fights[0].RunInstanceID)
	}
}

// Stream hands each fight to its callback with the same run context as the
// final result: a small group's run of a listed raid gives its streamed
// fights no run instance.
func TestListedRaidSmallGroupStreamLendsNoAdmission(t *testing.T) {
	es := append([]model.Event{raidZone(1)}, instanceBoss(7, 1000, 43, 3)...)
	es = append(es, instanceBoss(8, 200000, 43, 3)...)
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}
	p := params()
	p.InstanceKind = smallGuard(true)
	var streamed []int64
	r, err := Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
		streamed = append(streamed, sf.Fight.RunInstanceID)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if run := only(t, r); run.Kind != model.RunUnknown || run.Listed {
		t.Fatalf("kind=%v listed=%v want unknown, unlisted", run.Kind, run.Listed)
	}
	if !reflect.DeepEqual(streamed, []int64{0, 0}) {
		t.Fatalf("streamed run instances=%v want [0 0]", streamed)
	}
}
