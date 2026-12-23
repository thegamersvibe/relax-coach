package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// twoHealers is a pull with two hurt healers, each the other's only patient
// (alone), or with a hurt third player as well. A casts from 101 s to
// 119 s, B from bFrom on; died is A's death, 0 for none.
func twoHealers(kill, alone bool, bFrom, died int64) (model.Fight, model.Actor, model.Actor) {
	f := fixture("healer", "healer", "dps")
	a, b, third := f.Players[0], f.Players[1], f.Players[2]
	f.EncounterID = 3062
	f.Classes = map[string]string{a.ID: "PRIEST", b.ID: "PRIEST", third.ID: "WARRIOR"}
	if !kill {
		f.Success = model.Some(0)
		f.Specs = map[string]string{a.ID: "PRIEST.holy", b.ID: "PRIEST.holy"}
	}
	f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool { return e.Src.ID == a.ID || e.Src.ID == b.ID })
	f.Events = append(f.Events, hurt(100000, f, a, 5000), hurt(100000, f, b, 5000))
	if !alone {
		f.Events = append(f.Events, hurt(100000, f, third, 5000))
	}
	for at := int64(101000); at < 119000; at += 1500 {
		f.Events = append(f.Events, castBy(at, a, 0))
	}
	for at := bFrom; at < bFrom+25500; at += 1500 {
		f.Events = append(f.Events, castBy(at, b, 0))
	}
	if died > 0 {
		f.Events = append(f.Events, mt.At(died).Dst(a).Died(0).Build())
	}
	return f, a, b
}

func peerParts(t *testing.T, f model.Fight, a, b model.Actor, c cfg.Config) (model.Part, model.Part, model.NightScore) {
	t.Helper()
	ns := shareNight(model.RunRaid, f, c)
	n := playerScore(t, ns, a)
	return part(t, n, "activity"), part(t, playerScore(t, ns, b), "activity"), n
}

// Scoring 1.12.0: with a healer dead, the other one has one patient less. That
// may not lower the number the dead healer is compared with, nor take it away.
func TestOwnDeathNeverEasesHealerComparison(t *testing.T) {
	c := shareConfig(t, shareCells)
	for name, kill := range map[string]bool{"our raid": true, "public middle on a wipe": false} {
		for _, alone := range []bool{true, false} {
			f, a, b := twoHealers(kill, alone, 132000, 0)
			alive, _, night := peerParts(t, f, a, b, c)
			if !alive.Tenths.Present || alive.Evidence.Counts["need_ms"] != 60000 {
				t.Fatalf("%s: fixture: %+v", name, alive)
			}
			// The last two leave the other healer under 45 s of need.
			for _, died := range []int64{159000, 151000, 144000, 121000} {
				f, a, b := twoHealers(kill, alone, 132000, died)
				got, other, n := peerParts(t, f, a, b, c)
				if !got.Tenths.Present || got.Tenths.V > alive.Tenths.V || got.Coverage != alive.Coverage || n.Tenths.V > night.Tenths.V {
					t.Errorf("%s, only patient %v, dead at %d: activity %v, night %v; alive %v and %v", name, alone, died, got.Tenths, n.Tenths, alive.Tenths, night.Tenths)
				}
				// The healer who lived is judged over the need he really had.
				want := int64(60000)
				if alone {
					want = died - 100000
				}
				if m := other.Evidence.Counts["need_ms"]; m != want {
					t.Errorf("%s: the living healer's need %d, want %d", name, m, want)
				}
			}
		}
	}
}

// When the other healer did his work before the death, the real comparison is
// the stricter one and stays.
func TestOwnDeathKeepsStricterHealerComparison(t *testing.T) {
	c := shareConfig(t, nil)
	f, a, b := twoHealers(true, true, 101000, 0)
	alive, _, _ := peerParts(t, f, a, b, c)
	f, a, b = twoHealers(true, true, 101000, 150000)
	got, _, _ := peerParts(t, f, a, b, c)
	// A 18 of 60 s, B 25.5 of the 50 s with a patient: the middle is 0.405.
	if n := got.Evidence.Counts; n["baseline_active_num"] != 81 || n["baseline_active_den"] != 200 {
		t.Fatalf("compared with %d/%d, want 81/200", n["baseline_active_num"], n["baseline_active_den"])
	}
	if got.Tenths.V >= alive.Tenths.V {
		t.Fatalf("activity %v dead, %v alive", got.Tenths, alive.Tenths)
	}
}

// A healer whose death leaves the others' need alone keeps every byte of
// evidence, and a dead damage dealer changes nothing here.
func TestPeerDeathOnlyForHealers(t *testing.T) {
	c := shareConfig(t, nil)
	f, a, b := twoHealers(true, true, 132000, 0)
	alive, _, _ := peerParts(t, f, a, b, c)
	f.Events = append(f.Events, mt.At(140000).Dst(f.Players[2]).Died(0).Build())
	got, _, _ := peerParts(t, f, a, b, c)
	wantToday(t, got, alive)

	// Nor when he was the only patient: his death ends the need of both, and
	// the comparison is over the need they had. A and B 18 of 50 s each.
	f, a, b = twoHealers(true, false, 132000, 0)
	f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool {
		return e.TimeMs == 100000 && e.HP.Present && (e.InfoUnit == a.ID || e.InfoUnit == b.ID)
	})
	f.Events = append(f.Events, mt.At(150000).Dst(f.Players[2]).Died(0).Build())
	got, _, _ = peerParts(t, f, a, b, c)
	if n := got.Evidence.Counts; n["need_ms"] != 50000 || n["baseline_active_num"] != 9 || n["baseline_active_den"] != 25 {
		t.Fatalf("only patient dead: need %d, compared with %d/%d, want 50000 and 9/25", n["need_ms"], n["baseline_active_num"], n["baseline_active_den"])
	}
}
