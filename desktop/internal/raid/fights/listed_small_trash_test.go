package fights

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// stray acts with no group affiliation (0x518) and has no COMBATANT_INFO, so
// a trash pull it alone fights carries no size evidence (size 0).
var stray = func() model.Actor {
	a := modeltest.Player("Fenn-Stone-PvP-EU")
	a.Flags = 0x518
	return a
}()

func strayTrash(start int64) []model.Event {
	return []model.Event{
		modeltest.At(start).Src(stray).Dst(giant).Damage(100, -1).Build(),
		modeltest.At(start+1000).Src(stray).Dst(giant).Damage(100, -1).Build(),
	}
}

// A three-player run of a listed raid (zone-in, one boss reporting 3), then
// trash only an unaffiliated player fights.
func smallRunWithStrayTrash() []model.Event {
	es := append([]model.Event{raidZone(1)}, instanceBoss(7, 1000, 43, 3)...)
	return append(es, strayTrash(100000)...)
}

// The run guard demoted the run (unknown, unlisted), so its trash, which has
// no size evidence, must not be admitted through the listing's size-0 answer
// for the run's own map: it is unknown and unscored, as with the map unlisted.
func TestListedRaidSmallGroupTrashNotAdmitted(t *testing.T) {
	p := params()
	p.InstanceKind = smallGuard(true)
	run := only(t, build(t, smallRunWithStrayTrash(), p))
	if run.Kind != model.RunUnknown || run.Listed {
		t.Fatalf("kind=%v listed=%v want unknown, unlisted", run.Kind, run.Listed)
	}
	trash := 0
	for i, f := range run.Fights {
		if f.Boss {
			continue
		}
		trash++
		if kind, listed := f.AdmissionKind(p.InstanceKind); kind != model.RunUnknown || listed {
			t.Fatalf("trash fight %d admitted: kind=%v listed=%v", i, kind, listed)
		}
		if run.Details[i].UnscoredReason != "unknownInstance" {
			t.Fatalf("trash fight %d unscored=%q want unknownInstance", i, run.Details[i].UnscoredReason)
		}
	}
	if trash != 1 {
		t.Fatalf("trash fights=%d want 1", trash)
	}
}

// Stream hands the same trash fight on with the same answer.
func TestListedRaidSmallGroupTrashNotAdmittedStream(t *testing.T) {
	es := smallRunWithStrayTrash()
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}
	p := params()
	p.InstanceKind = smallGuard(true)
	var kinds []model.RunKind
	if _, err := Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
		if !sf.Fight.Boss {
			kind, _ := sf.Fight.AdmissionKind(p.InstanceKind)
			kinds = append(kinds, kind)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 1 || kinds[0] != model.RunUnknown {
		t.Fatalf("streamed trash kinds=%v want [unknown]", kinds)
	}
}

// Guard: a lone trash pull with no size evidence in a listed raid is still a
// listed run whose fights take the listed-raid admission (single pull,
// unchanged).
func TestListedRaidLoneSizeZeroTrashStaysListed(t *testing.T) {
	p := params()
	p.InstanceKind = smallGuard(true)
	run := only(t, build(t, append([]model.Event{raidZone(1)}, strayTrash(1000)...), p))
	if !run.Listed || len(run.Fights) != 1 || run.Fights[0].RunInstanceID != 43 {
		t.Fatalf("listed=%v fights=%d", run.Listed, len(run.Fights))
	}
	if kind, listed := run.Fights[0].AdmissionKind(p.InstanceKind); kind != model.RunRaid || !listed {
		t.Fatalf("lone trash: kind=%v listed=%v want listed raid", kind, listed)
	}
}

// Guard: in a run of an unlisted map that one ten-player pull labels a raid,
// trash with no size evidence stays unknown; the run's size or kind is no
// admission for it.
func TestUnlistedRaidRunSizeZeroTrashStaysUnknown(t *testing.T) {
	p := params()
	p.InstanceKind = smallGuard(true)
	es := append([]model.Event{modeltest.At(1).Zone(77, "Invented Vault", 9).Build()}, instanceBoss(7, 1000, 77, 10)...)
	es = append(es, strayTrash(100000)...)
	run := only(t, build(t, es, p))
	if run.Kind != model.RunRaid || run.Listed {
		t.Fatalf("kind=%v listed=%v want unlisted raid", run.Kind, run.Listed)
	}
	for i, f := range run.Fights {
		if f.Boss {
			continue
		}
		if kind, _ := f.AdmissionKind(p.InstanceKind); kind != model.RunUnknown || run.Details[i].UnscoredReason != "unknownInstance" {
			t.Fatalf("trash fight %d: kind=%v unscored=%q want unknown", i, kind, run.Details[i].UnscoredReason)
		}
	}
}
