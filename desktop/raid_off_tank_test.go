package main

import (
	"io"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.11 R2 detection, end to end with the production rules: the shipped
// tank_markers, the druid form timeline, fights.Build and fights.Stream with
// raidFightParams, then scoring. P is the player under test; O holds the boss
// and takes the add melee P does not.
var (
	offTankP   = tankSpecMember("Cora-Stone-PvP-EU")
	offTankO   = tankSpecMember("Dain-Oak-Hill-PvP-EU")
	offTankAdd = func() model.Actor {
		a := modeltest.Creature("Invented Granite Whelp", 82)
		a.Flags = 0x40 // REACTION_HOSTILE
		return a
	}()
)

const (
	offTankStart = 100000
	offTankLen   = 30000
	// Spell ids as in specs.json; the tests read them as client facts.
	defensiveStance, bearForm, direBearForm, passiveDireBear, righteousFury, catForm = 71, 5487, 9634, 9635, 25780, 768
)

type offTankHit struct{ at, amount int64 } // ms into the pull, add melee taken by P

type offTankAura struct {
	at      int64
	spell   int64
	applied bool
}

type offTankCase struct {
	talents [][3]int64 // P's COMBATANT_INFO talents; nil: no COMBATANT_INFO for P
	seed    []int64    // aura ids in P's COMBATANT_INFO
	auras   []offTankAura
	hits    []offTankHit
	addAll  int64 // all eligible add melee on the pull (P's hits included)
	oSwings int64 // add swings that share O's part of it; 0 is one
	pBoss   int64 // boss melee P takes, of 1000
	heal    bool  // P heals O far more than he deals damage
	trash   bool  // the pull under test is trash, after a boss kill
}

func (tc offTankCase) events(t *testing.T, c cfg.Config) []model.Event {
	t.Helper()
	prot := tankSpecTalents(t, c, "1117", 0, 0, 31)
	var es []model.Event
	pull := func(at int64, boss bool, body func(at int64)) {
		var end model.Event
		if boss {
			var start model.Event
			start, end = modeltest.Encounter(model.Encounter{ID: at / 100000, Name: "Invented Adds Boss", InstanceID: model.Some(532), Difficulty: 3, GroupSize: 10, FightMs: model.Some(offTankLen), Success: model.Some(1)}, at, at+offTankLen)
			es = append(es, start)
		}
		body(at)
		if boss {
			es = append(es, end)
		}
	}
	hit := func(at int64, src, dst model.Actor, amount, hp int64) model.Event {
		e := modeltest.At(at).Src(src).Dst(dst).Damage(amount, -1).Build()
		e.InfoUnit, e.HPMax = dst.ID, model.Some(hp)
		return e
	}
	body := func(at int64, subject bool) {
		es = append(es, modeltest.At(at+1).Info(model.Combatant{PlayerID: offTankO.ID, Talents: prot}).Build())
		if subject && tc.talents != nil {
			var seed []model.Aura
			for _, id := range tc.seed {
				seed = append(seed, model.Aura{CasterID: offTankP.ID, SpellID: id, Stacks: 1})
			}
			es = append(es, modeltest.At(at+1).Info(model.Combatant{PlayerID: offTankP.ID, Talents: tc.talents, Auras: seed}).Build())
		}
		pDamage := int64(1000)
		if subject && tc.heal {
			pDamage = 10
		}
		es = append(es,
			hit(at+10, offTankP, tankSpecGiant, pDamage, 100000),
			hit(at+11, offTankO, tankSpecGiant, 1000, 100000),
			hit(at+12, offTankP, offTankAdd, pDamage/10, 5000),
			hit(at+13, offTankO, offTankAdd, 100, 5000))
		pBoss := int64(0)
		if subject {
			pBoss = tc.pBoss
		}
		es = append(es, modeltest.At(at+20).Src(tankSpecGiant).Dst(offTankO).Damage(1000-pBoss, -1).Landed().Build())
		if pBoss > 0 {
			es = append(es, modeltest.At(at+21).Src(tankSpecGiant).Dst(offTankP).Damage(pBoss, -1).Landed().Build())
		}
		if subject && tc.heal {
			es = append(es, modeltest.At(at+30).Src(offTankP).Dst(offTankO).Spell(25235, "Invented Heal").Heal(100000, 0).Build())
		}
		if !subject {
			return
		}
		var p int64
		for _, h := range tc.hits {
			p += h.amount
			es = append(es, modeltest.At(at+h.at).Src(offTankAdd).Dst(offTankP).Damage(h.amount, -1).Landed().Build())
		}
		if rest := tc.addAll - p; rest > 0 {
			n := max(tc.oSwings, 1)
			for i := range n {
				amount := rest / n
				if i == 0 {
					amount += rest % n
				}
				es = append(es, modeltest.At(at+40+i).Src(offTankAdd).Dst(offTankO).Damage(amount, -1).Landed().Build())
			}
		}
		for _, a := range tc.auras {
			k := model.AuraRemoved
			if a.applied {
				k = model.AuraApplied
			}
			es = append(es, modeltest.At(at+a.at).Src(offTankP).Dst(offTankP).Spell(a.spell, "Invented Form").Aura(k, "BUFF").Build())
		}
		if !tc.trash {
			es = append(es, modeltest.At(at+offTankLen-1).Src(offTankP).Dst(tankSpecGiant).Damage(1, -1).Build())
		}
	}
	if tc.trash {
		pull(offTankStart, true, func(at int64) { body(at, false) })
		pull(offTankStart+200000, false, func(at int64) { body(at, true) })
	} else {
		pull(offTankStart, true, func(at int64) { body(at, true) })
	}
	sort.SliceStable(es, func(i, j int) bool { return es[i].TimeMs < es[j].TimeMs })
	return es
}

// offTankRow is P's role and offTank flag on the pull under test, checked
// to agree between fights.Build and fights.Stream.
func offTankRow(t *testing.T, tc offTankCase) (role string, offTank bool, fs model.FightScore) {
	t.Helper()
	c := identityConfig(t)
	es := tc.events(t, c)
	type row struct {
		role    string
		offTank bool
		fs      model.FightScore
	}
	var rows []row
	for _, stream := range []bool{false, true} {
		p := raidFightParams(c)
		p.DetailsFor = func(model.Fight) bool { return true }
		var r fights.Result
		var err error
		var streamed []model.Fight
		if stream {
			r, err = fights.Stream(strings.NewReader("synthetic"), func(r io.Reader, emit func(model.Event)) error {
				io.Copy(io.Discard, r)
				for _, e := range es {
					emit(e)
				}
				return nil
			}, p, func(s fights.StreamedFight) error {
				streamed = append(streamed, s.Fight)
				return nil
			})
		} else {
			r, err = fights.Build(es, p)
		}
		if err != nil || len(r.Runs) != 1 || r.Runs[0].Kind != model.RunRaid {
			t.Fatalf("segmentation: %v runs=%d", err, len(r.Runs))
		}
		run := r.Runs[0]
		fs := run.Fights
		if stream {
			fs = streamed
		}
		n := score.NewNight(run.Kind, fs, nil, c)
		for _, f := range fs {
			n.Fight(f, nil)
		}
		last := fs[len(fs)-1]
		var got row
		for _, ns := range n.Result() {
			if ns.PlayerID != offTankP.ID {
				continue
			}
			for _, s := range ns.Fights {
				if s.FightID == last.ID {
					got = row{s.Role, slices.Contains(s.Flags, "offTank"), s}
				}
			}
		}
		if got.role == "" {
			t.Fatalf("no row for P on the pull under test (stream=%v)", stream)
		}
		rows = append(rows, got)
	}
	if rows[0].role != rows[1].role || rows[0].offTank != rows[1].offTank {
		t.Fatalf("Build %v/%v and Stream %v/%v disagree", rows[0].role, rows[0].offTank, rows[1].role, rows[1].offTank)
	}
	return rows[0].role, rows[0].offTank, rows[0].fs
}

func wantOffTank(t *testing.T, tc offTankCase, want bool) model.FightScore {
	t.Helper()
	return wantOffTankRole(t, tc, "dps", want)
}

// wantOffTankRole: since 1.14.0 a player set up as a tank has role tank.
func wantOffTankRole(t *testing.T, tc offTankCase, wantRole string, want bool) model.FightScore {
	t.Helper()
	role, got, fs := offTankRow(t, tc)
	if role != wantRole || got != want {
		t.Fatalf("role=%q offTank=%v, want %s offTank=%v", role, got, wantRole, want)
	}
	return fs
}

func addHits(n int64) []offTankHit { return []offTankHit{{1000, n}} }

// 6: exactly TankMinMeleeDamageShare (0.20) of the pull's add melee taken
// under a marker is an off-tank; 0.1999 is not. O takes nine of the ten add
// swings, so the share of the swings (1.14.0) decides neither case.
func TestOffTank_ThresholdInclusive(t *testing.T) {
	c := identityConfig(t)
	arms := tankSpecTalents(t, c, "1117", 31, 0, 0)
	wantOffTankRole(t, offTankCase{talents: arms, seed: []int64{defensiveStance}, hits: addHits(2000), addAll: 10000, oSwings: 9}, "tank", true)
	wantOffTankRole(t, offTankCase{talents: arms, seed: []int64{defensiveStance}, hits: addHits(1999), addAll: 10000, oSwings: 9}, "tank", false)
}

// 7: the boss rule's tank-capable gate: a known non-tank-capable spec is
// never an off-tank; an unknown spec is one only for a tank-capable class.
func TestOffTank_SpecGate(t *testing.T) {
	c := identityConfig(t)
	for _, tc := range []struct {
		name    string
		talents [][3]int64
		want    bool
	}{
		{"known frost mage", tankSpecTalents(t, c, "1112", 0, 0, 31), false},
		{"unknown spec, warrior class", tankSpecTalents(t, c, "1117", 0, 0, 30), true},
		{"unknown spec, mage class", tankSpecTalents(t, c, "1112", 0, 0, 30), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantOffTank(t, offTankCase{talents: tc.talents, seed: []int64{defensiveStance}, hits: addHits(6000), addAll: 10000}, tc.want)
		})
	}
}

// 8: a player who holds the boss is tank on the pull, never offTank.
func TestOffTank_BossHolderNotOffTank(t *testing.T) {
	c := identityConfig(t)
	tc := offTankCase{talents: tankSpecTalents(t, c, "1117", 0, 0, 31), seed: []int64{defensiveStance}, hits: addHits(6000), addAll: 10000, pBoss: 500}
	if role, offTank, _ := offTankRow(t, tc); role != "tank" || offTank {
		t.Fatalf("role=%q offTank=%v, want tank without offTank", role, offTank)
	}
}

// 9: healer-role pulls are never off-tanks.
func TestOffTank_HealerNeverOffTank(t *testing.T) {
	c := identityConfig(t)
	tc := offTankCase{talents: tankSpecTalents(t, c, "1100", 0, 0, 30), seed: []int64{righteousFury}, hits: addHits(6000), addAll: 10000, heal: true}
	if role, offTank, _ := offTankRow(t, tc); role != "healer" || offTank {
		t.Fatalf("role=%q offTank=%v, want healer without offTank", role, offTank)
	}
}

// 10: trash pulls keep today's rule; add melee on trash makes no off-tank.
// A trash pull has no score row here (no duration in this fixture), so the
// fights-level set is read: it must exist and hold nobody.
func TestOffTank_TrashUnaffected(t *testing.T) {
	c := identityConfig(t)
	arms := tankSpecTalents(t, c, "1117", 31, 0, 0)
	wantOffTankRole(t, offTankCase{talents: arms, seed: []int64{defensiveStance}, hits: addHits(6000), addAll: 10000}, "tank", true) // control: boss pull
	p := raidFightParams(c)
	p.DetailsFor = func(model.Fight) bool { return true }
	r, err := fights.Build(offTankCase{talents: arms, seed: []int64{defensiveStance}, hits: addHits(6000), addAll: 10000, trash: true}.events(t, c), p)
	if err != nil || len(r.Runs) != 1 || len(r.Runs[0].Fights) < 2 {
		t.Fatalf("segmentation: %v", err)
	}
	trash := r.Runs[0].Fights[1]
	if trash.Boss || trash.Roles[offTankP.ID] != "dps" {
		t.Fatalf("fixture: boss=%v role=%q", trash.Boss, trash.Roles[offTankP.ID])
	}
	v := reflect.ValueOf(trash).FieldByName("OffTanks")
	if !v.IsValid() {
		t.Fatal("model.Fight has no OffTanks set (1.9.11 R2)")
	}
	if v.Len() != 0 {
		t.Fatalf("trash pull off-tanks: %v", v.Interface())
	}
}

// 18: an arms warrior in battle or berserker stance soaking 60% of the add
// melee is not an off-tank: the pull scores as normal dps with Output.
func TestOffTank_ArmsNoStanceNoWaiver(t *testing.T) {
	c := identityConfig(t)
	fs := wantOffTank(t, offTankCase{talents: tankSpecTalents(t, c, "1117", 31, 0, 0), seed: []int64{2457}, hits: addHits(6000), addAll: 10000}, false)
	for _, p := range fs.Parts {
		if p.Name == "output" && p.NotBuilt {
			t.Fatal("output not built for a normal dps pull")
		}
	}
}

// 19: the same warrior with Defensive Stance seeded from COMBATANT_INFO is an
// off-tank: output and activity are not built.
func TestOffTank_DefensiveStanceWaiver(t *testing.T) {
	c := identityConfig(t)
	fs := wantOffTankRole(t, offTankCase{talents: tankSpecTalents(t, c, "1117", 31, 0, 0), seed: []int64{defensiveStance}, hits: addHits(6000), addAll: 10000}, "tank", true)
	for _, p := range fs.Parts {
		if (p.Name == "output" || p.Name == "activity") && !p.NotBuilt {
			t.Fatalf("%s built on an off-tank pull", p.Name)
		}
	}
}

// 20: marker state is live per swing. A druid takes 30% of the add melee in
// cat form, then shifts to Dire Bear: 15% after the shift is not enough,
// 25% is.
func TestOffTank_MidPullBearShift(t *testing.T) {
	c := identityConfig(t)
	feral := tankSpecTalents(t, c, "1089", 0, 31, 0)
	for _, after := range []int64{1500, 2500} {
		tc := offTankCase{talents: feral, addAll: 10000,
			auras: []offTankAura{{5, catForm, true}, {10000, catForm, false}, {10000, direBearForm, true}},
			hits:  []offTankHit{{5000, 3000}, {15000, after}}}
		wantOffTank(t, tc, after == 2500)
	}
}

// 21: hits after SPELL_AURA_REMOVED 71 do not count.
func TestOffTank_MarkerRemovedMidPull(t *testing.T) {
	c := identityConfig(t)
	arms := tankSpecTalents(t, c, "1117", 31, 0, 0)
	for _, before := range []int64{1000, 2500} {
		tc := offTankCase{talents: arms, seed: []int64{defensiveStance}, addAll: 10000,
			auras: []offTankAura{{10000, defensiveStance, false}},
			hits:  []offTankHit{{5000, before}, {15000, 3000}}}
		wantOffTank(t, tc, before == 2500)
	}
}

// 22: Righteous Fury 25780 and Bear Form 5487 each qualify.
func TestOffTank_RighteousFuryAndBearForm(t *testing.T) {
	c := identityConfig(t)
	wantOffTank(t, offTankCase{talents: tankSpecTalents(t, c, "1100", 0, 0, 30), seed: []int64{righteousFury}, hits: addHits(6000), addAll: 10000}, true)
	wantOffTankRole(t, offTankCase{talents: tankSpecTalents(t, c, "1089", 0, 31, 0), auras: []offTankAura{{5, bearForm, true}}, hits: addHits(6000), addAll: 10000}, "tank", true)
}

// 23: 9635 "Dire Bear Form (Passive)" alone is not a marker.
func TestOffTank_PassiveDireBearNotMarker(t *testing.T) {
	c := identityConfig(t)
	feral := tankSpecTalents(t, c, "1089", 0, 31, 0)
	wantOffTank(t, offTankCase{talents: feral, seed: []int64{passiveDireBear}, auras: []offTankAura{{5, passiveDireBear, true}}, hits: addHits(6000), addAll: 10000}, false)
}

// 24: no marker in COMBATANT_INFO and no aura event: no off-tank (fails safe).
func TestOffTank_NoCombatantInfo(t *testing.T) {
	c := identityConfig(t)
	wantOffTank(t, offTankCase{talents: tankSpecTalents(t, c, "1117", 0, 0, 30), hits: addHits(6000), addAll: 10000}, false)
}
