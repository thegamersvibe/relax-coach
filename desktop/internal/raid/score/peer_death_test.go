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

// Both die: only his own death is set aside. The third player was the only
// patient, and his death still ends the need of both healers at 50 s.
func TestOwnDeathKeepsTheOthersDeaths(t *testing.T) {
	c := shareConfig(t, nil)
	f, a, b := twoHealers(true, false, 132000, 155000)
	f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool {
		return e.TimeMs == 100000 && e.HP.Present && (e.InfoUnit == a.ID || e.InfoUnit == b.ID)
	})
	f.Events = append(f.Events, mt.At(150000).Dst(f.Players[2]).Died(0).Build())
	got, _, _ := peerParts(t, f, a, b, c)
	if n := got.Evidence.Counts; n["need_ms"] != 50000 || n["baseline_active_num"] != 9 || n["baseline_active_den"] != 25 {
		t.Fatalf("need %d, compared with %d/%d, want 50000 and 9/25", n["need_ms"], n["baseline_active_num"], n["baseline_active_den"])
	}
}

// The hit that kills a healer shows him at 0 health. He is no patient for the
// rest of the pull: the same score as with the death line alone, or alive. A
// wound from before that hit stays one, as it would had he lived with it.
func TestKillingHitLeavesNoPatient(t *testing.T) {
	c := shareConfig(t, shareCells)
	for name, kill := range map[string]bool{"kill": true, "wipe": false} {
		t.Run(name, func(t *testing.T) {
			// The third player is hurt from 100 s to 147 s; B goes on casting
			// after that, when everyone is healthy.
			read := func(more func(f model.Fight, a model.Actor) []model.Event) (model.Part, model.NightScore) {
				f, a, b := twoHealers(kill, false, 101000, 0)
				f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool {
					return e.TimeMs == 100000 && e.HP.Present && (e.InfoUnit == a.ID || e.InfoUnit == b.ID)
				})
				f.Events = append(f.Events, hurt(147000, f, f.Players[2], 10000))
				for at := int64(147000); at < 158000; at += 1500 {
					f.Events = append(f.Events, castBy(at, b, 0))
				}
				f.Events = append(f.Events, more(f, a)...)
				p, _, n := peerParts(t, f, a, b, c)
				return p, n
			}
			line := func(a model.Actor) model.Event { return mt.At(125001).Dst(a).Died(0).Build() }
			same := func(what string, got, want model.Part) {
				t.Helper()
				g, w := got.Evidence.Counts, want.Evidence.Counts
				if !want.Tenths.Present || got.Tenths != want.Tenths || g["baseline_active_num"] != w["baseline_active_num"] || g["baseline_active_den"] != w["baseline_active_den"] {
					t.Errorf("%s: activity %v against %d/%d, want %v against %d/%d", what, got.Tenths, g["baseline_active_num"], g["baseline_active_den"], want.Tenths, w["baseline_active_num"], w["baseline_active_den"])
				}
			}
			alive, _ := read(func(model.Fight, model.Actor) []model.Event { return nil })
			bare, bareNight := read(func(_ model.Fight, a model.Actor) []model.Event { return []model.Event{line(a)} })
			hit, hitNight := read(func(f model.Fight, a model.Actor) []model.Event {
				return []model.Event{hurt(125000, f, a, 0), line(a)}
			})
			same("death line alone", bare, alive)
			same("killed from full health", hit, bare)
			if hitNight.Tenths != bareNight.Tenths {
				t.Errorf("night %v, want %v as with the death line alone", hitNight.Tenths, bareNight.Tenths)
			}

			wounded, _ := read(func(f model.Fight, a model.Actor) []model.Event {
				return []model.Event{hurt(124000, f, a, 6000)}
			})
			killed, _ := read(func(f model.Fight, a model.Actor) []model.Event {
				return []model.Event{hurt(124000, f, a, 6000), hurt(125000, f, a, 0), line(a)}
			})
			same("wounded, then killed", killed, wounded)
			if wounded.Tenths.V >= alive.Tenths.V {
				t.Errorf("fixture: a lasting wound gives %v, unhurt %v", wounded.Tenths, alive.Tenths)
			}
		})
	}
}
