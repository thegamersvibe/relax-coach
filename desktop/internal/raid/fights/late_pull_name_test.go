package fights

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// buiden's unowned_melee_test.go:29 variant: alia's first trash swing hits the
// guardian while it still looks like a hostile mob, so the guardian is the
// pull's first Creature. Whether the run shows the guardian bit in the same
// fight or only in a later one, every read mode names the pull after the
// eligible mob from final ownership.
func TestUnownedGuardianFirstTargetNeverNamesPull(t *testing.T) {
	guard := modeltest.Creature("Invented Stray Guardian", 83)
	guard.Flags = 0x40
	identified := guard
	identified.Flags = 0x2040 // TYPE_GUARDIAN, still no owner
	for _, where := range []string{"same fight", "later fight"} {
		es := []model.Event{modeltest.At(1).Zone(43, "Synthetic Guardian Hall", 1).Build()}
		es = append(es,
			modeltest.At(20000).Src(alia).Dst(guard).Damage(100, -1).Build(),
			modeltest.At(20001).Src(guard).Dst(alia).Damage(80, -1).Landed().Build(),
			modeltest.At(20002).Src(giant).Dst(bram).Damage(20, -1).Landed().Build())
		if where == "same fight" {
			es = append(es, modeltest.At(20003).Src(identified).Build())
		}
		start, end := modeltest.Encounter(model.Encounter{ID: 120, Name: "Invented Guardian Boss", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, 120000, 121000)
		es = append(es, start,
			modeltest.At(120001).Info(model.Combatant{PlayerID: alia.ID}).Build(),
			modeltest.At(120001).Info(model.Combatant{PlayerID: bram.ID}).Build())
		if where == "later fight" {
			es = append(es, modeltest.At(120002).Src(identified).Build())
		}
		es = append(es, end)
		decode := func(_ io.Reader, emit func(model.Event)) error {
			for _, e := range es {
				emit(e)
			}
			return nil
		}
		for _, mode := range []string{"Build", "Read", "Stream"} {
			p := shareRuleParams(params())
			var r Result
			var err error
			var streamed []string
			switch mode {
			case "Build":
				old := buildObserver
				buildObserver = nil // this test compares the modes itself
				r, err = Build(es, p)
				buildObserver = old
			case "Read":
				r, err = Read(strings.NewReader("synthetic"), decode, p)
			case "Stream":
				r, err = Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
					if !sf.Fight.Boss {
						streamed = append(streamed, sf.Fight.Name)
					}
					return nil
				})
			}
			if err != nil {
				t.Fatalf("%s/%s: %v", where, mode, err)
			}
			run := only(t, r)
			if len(run.Fights) != 2 || run.Fights[0].Boss {
				t.Fatalf("%s/%s: %d fights", where, mode, len(run.Fights))
			}
			if got := run.Fights[0].Name; got != giant.Name {
				t.Errorf("%s/%s: pull name %q want %q", where, mode, got, giant.Name)
			}
			for _, got := range streamed {
				if got != giant.Name {
					t.Errorf("%s/Stream callback: pull name %q want %q", where, got, giant.Name)
				}
			}
		}
	}
}
