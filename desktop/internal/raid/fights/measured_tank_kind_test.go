package fights

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Synthetic class casts: one invented spell id per class.
var measuredKindClassSpell = map[int64]string{1: "WARRIOR", 2: "PALADIN", 3: "SHAMAN", 4: "DRUID", 5: "HUNTER", 6: "ROGUE", 7: "MAGE", 8: "PRIEST", 9: "WARLOCK"}

var measuredKindBrute = func() model.Actor {
	a := modeltest.Creature("Invented Kind Brute", 82)
	a.Flags = 0x40
	return a
}()

// shareRuleParams runs a melee-share test on a raid run, the share rule's only
// run kind, with every synthetic player in a tank-capable class (prep data
// naming a warrior), so the unknown-spec class check lets the share decide.
func shareRuleParams(p Params) Params {
	p.InstanceKind = func(int64, int64) (model.RunKind, bool) { return model.RunRaid, true }
	p.TankCapableClasses = []string{"WARRIOR", "PALADIN", "SHAMAN", "DRUID"}
	p.PrepClass = func(string) string { return "WARRIOR" }
	return p
}

// tankClassFight gives a hand-built fight's players a tank-capable class, as
// ResolveClasses would from the prep data shareRuleParams supplies.
func tankClassFight(f model.Fight) model.Fight {
	f.Classes = map[string]string{}
	for _, a := range f.Players {
		f.Classes[a.ID] = "WARRIOR"
	}
	return f
}

func measuredKindParams() Params {
	p := params()
	p.TankCapableClasses = []string{"WARRIOR", "PALADIN", "SHAMAN", "DRUID"}
	p.TankCapableSpecs = []string{"WARRIOR.arms", "WARRIOR.fury", "WARRIOR.protection", "PALADIN.protection", "SHAMAN.enhancement", "DRUID.feral"}
	p.ClassSpell = func(id int64) string { return measuredKindClassSpell[id] }
	return p
}

// Three fights. Boss A: alia (warrior) takes five 100-damage boss swings, bram
// takes ONE 300-damage swing: 37.5% of the boss melee damage but 1 of 6 swings,
// below half of the top taker's count. Boss B: alia takes two boss swings that
// do 0 damage (fully absorbed). Trash: the same, from an ordinary hostile NPC.
// bramSpell picks bram's class cast (0: no class evidence). No talent lines.
func measuredKindEvents(zone, bossInstance, group, bramSpell int64) []model.Event {
	es := []model.Event{modeltest.At(1).Zone(zone, "Synthetic Measured Hall", 1).Build()}
	encounter := func(id, start int64) (model.Event, model.Event) {
		return modeltest.Encounter(model.Encounter{ID: id, Name: "Invented Measured Boss", InstanceID: model.Some(bossInstance), Difficulty: 1, GroupSize: group, FightMs: model.Some(1000), Success: model.Some(1)}, start, start+1000)
	}
	hit := func(at int64, src, dst model.Actor) model.Event {
		e := modeltest.At(at).Src(src).Dst(dst).Damage(100, -1).Build()
		e.InfoUnit, e.HPMax = dst.ID, model.Some(1000)
		return e
	}
	swing := func(at int64, src, dst model.Actor, amount int64) model.Event {
		return modeltest.At(at).Src(src).Dst(dst).Damage(amount, -1).Landed().Build()
	}
	aStart, aEnd := encounter(310, 1000)
	es = append(es, aStart, model.Event{TimeMs: 1001, Kind: model.CastSuccess, Src: alia, SpellID: 1})
	if bramSpell != 0 {
		es = append(es, model.Event{TimeMs: 1001, Kind: model.CastSuccess, Src: bram, SpellID: bramSpell})
	}
	es = append(es, hit(1002, alia, giant), hit(1003, bram, giant))
	for i := int64(0); i < 5; i++ {
		es = append(es, swing(1004+i, giant, alia, 100))
	}
	es = append(es, swing(1010, giant, bram, 300), aEnd)
	bStart, bEnd := encounter(311, 100000)
	es = append(es, bStart, hit(100001, alia, giant), hit(100002, bram, giant), swing(100003, giant, alia, 0), swing(100004, giant, alia, 0), bEnd)
	es = append(es, hit(200000, alia, measuredKindBrute), hit(200001, bram, measuredKindBrute), swing(200002, measuredKindBrute, alia, 0), swing(200003, measuredKindBrute, alia, 0))
	return es
}

// measuredKindRun returns each fight's roles (boss A, boss B, trash) through
// Build, Read or Stream (Stream: the roles handed to the callback, then the
// returned Result's roles, which must agree).
func measuredKindRun(t *testing.T, es []model.Event, p Params, mode string) (model.RunKind, []map[string]string) {
	t.Helper()
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}
	var streamed []map[string]string
	var r Result
	var err error
	switch mode {
	case "Build":
		r, err = Build(es, p)
	case "Read":
		r, err = Read(strings.NewReader("synthetic"), decode, p)
	case "Stream":
		r, err = Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
			roles := map[string]string{}
			for id, role := range sf.Fight.Roles {
				roles[id] = role
			}
			streamed = append(streamed, roles)
			return nil
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	run := only(t, r)
	if len(run.Fights) != 3 {
		t.Fatalf("%s: fights=%d, want 3", mode, len(run.Fights))
	}
	var out []map[string]string
	for i, f := range run.Fights {
		out = append(out, f.Roles)
		if mode == "Stream" && (len(streamed) != 3 || !sameRoles(streamed[i], f.Roles)) {
			t.Fatalf("Stream callback roles %v differ from the result's %v", streamed, f.Roles)
		}
	}
	return run.Kind, out
}

func sameRoles(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// The melee-damage share rule (#96) applies to raid runs only. Dungeons and
// unknown-kind runs keep the landed-swing rule: a non-tank who takes >= 20% of
// the boss melee damage from one big hit stays dps, and a pull whose only
// hostile swings did 0 damage keeps its tank. Raid runs keep #96's result
// (bram, a warrior, becomes a second tank; the 0-damage boss pull has none).
func TestMeasuredTankRuleRaidRunsOnly(t *testing.T) {
	nonRaid := []map[string]string{
		{alia.ID: "tank", bram.ID: "dps"},
		{alia.ID: "tank", bram.ID: "dps"},
		{alia.ID: "tank", bram.ID: "dps"},
	}
	raid := []map[string]string{
		{alia.ID: "tank", bram.ID: "tank"},
		{alia.ID: "dps", bram.ID: "dps"},
		{alia.ID: "dps", bram.ID: "dps"},
	}
	for _, tc := range []struct {
		name                      string
		zone, bossInstance, group int64
		kind                      model.RunKind
		want                      []map[string]string
	}{
		{"dungeon", 42, 42, 5, model.RunDungeon, nonRaid},
		{"mixed instance dungeon", 42, 99, 10, model.RunDungeon, nonRaid},
		{"unknown kind", 77, 77, 5, model.RunUnknown, nonRaid},
		{"listed raid", 43, 43, 10, model.RunRaid, raid},
		{"unlisted raid by group size", 77, 77, 10, model.RunRaid, raid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []string{"Build", "Read", "Stream"} {
				kind, got := measuredKindRun(t, measuredKindEvents(tc.zone, tc.bossInstance, tc.group, 1), measuredKindParams(), mode)
				if kind != tc.kind {
					t.Fatalf("%s: kind=%v, want %v", mode, kind, tc.kind)
				}
				for i := range tc.want {
					if !sameRoles(got[i], tc.want[i]) {
						t.Errorf("%s: fight %d roles %v, want %v", mode, i, got[i], tc.want[i])
					}
				}
			}
		})
	}
}

// On raid runs, with no talent data (spec unknown), the >= 20% melee share
// makes a tank only when the player's CLASS can tank (warrior, paladin, druid,
// shaman). Other classes never become tanks from a melee share, and neither
// does a player with no class evidence (the conservative reading).
func TestMeasuredTankUnknownSpecNeedsTankClass(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spell int64
		want  string
	}{
		{"warrior", 1, "tank"}, {"paladin", 2, "tank"}, {"shaman", 3, "tank"}, {"druid", 4, "tank"},
		{"hunter", 5, "dps"}, {"rogue", 6, "dps"}, {"mage", 7, "dps"}, {"priest", 8, "dps"}, {"warlock", 9, "dps"},
		{"unknown class", 0, "dps"},
	} {
		for _, spec := range []string{"no SpecFor", "empty spec"} {
			for _, mode := range []string{"Build", "Read", "Stream"} {
				p := measuredKindParams()
				if spec == "empty spec" {
					p.SpecFor = func(model.Fight, string) string { return "" }
				}
				_, got := measuredKindRun(t, measuredKindEvents(43, 43, 10, tc.spell), p, mode)
				if got[0][bram.ID] != tc.want || got[0][alia.ID] != "tank" {
					t.Errorf("%s/%s/%s: boss roles %v, want bram %q beside the warrior tank", tc.name, spec, mode, got[0], tc.want)
				}
			}
		}
	}
}

// A KNOWN spec keeps the tank_capable rule unchanged: the class check applies
// to unknown specs only, so a tank-capable spec is a tank even without class
// evidence, and a known non-tank spec stays dps even in a tank class.
func TestMeasuredTankKnownSpecIgnoresClassCheck(t *testing.T) {
	for _, tc := range []struct {
		name, spec string
		spell      int64
		want       string
	}{
		{"tank-capable spec, no class evidence", "WARRIOR.fury", 0, "tank"},
		{"tank-capable spec, hunter casts", "WARRIOR.fury", 5, "tank"},
		{"non-tank spec in a tank class", "PALADIN.holy", 2, "dps"},
	} {
		for _, mode := range []string{"Build", "Stream"} {
			p := measuredKindParams()
			p.SpecFor = func(_ model.Fight, id string) string {
				if id == bram.ID {
					return tc.spec
				}
				return ""
			}
			_, got := measuredKindRun(t, measuredKindEvents(43, 43, 10, tc.spell), p, mode)
			if got[0][bram.ID] != tc.want {
				t.Errorf("%s/%s: bram=%q, want %q", tc.name, mode, got[0][bram.ID], tc.want)
			}
		}
	}
}

// The night vote uses the same class check: a hunter who takes >= 20% of one
// boss's melee (and no other fight) gets no tank night role, a warrior does.
// Index mode: the vote is computed without any detailed fight.
func TestNightRoleVoteUnknownSpecNeedsTankClass(t *testing.T) {
	for _, tc := range []struct {
		name  string
		spell int64
		want  string
	}{{"hunter", 5, "dps"}, {"unknown class", 0, "dps"}, {"warrior", 1, "tank"}} {
		es := measuredKindEvents(43, 43, 10, tc.spell)
		var bossOnly []model.Event
		for _, e := range es {
			if e.TimeMs < 100000 {
				bossOnly = append(bossOnly, e)
			}
		}
		p := measuredKindParams()
		p.DetailsFor = nil
		r, err := Build(bossOnly, p)
		if err != nil {
			t.Fatal(err)
		}
		run := only(t, r)
		if got := run.nightRoles[bram.ID]; got != tc.want {
			t.Errorf("%s: night role %q, want %q", tc.name, got, tc.want)
		}
	}
}
