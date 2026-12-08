package fights

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestTankSpecGateThroughBuildReadAndStream(t *testing.T) {
	es := []model.Event{}
	for i, at := range []int64{1000, 100000} {
		fight := boss(int64(7+i), at)
		fight[3].InfoUnit, fight[3].HPMax = giant.ID, model.Some(900)
		fight = append(fight[:4], modeltest.At(at+10).Src(giant).Dst(alia).Damage(100, -1).Landed().Build(), fight[4])
		es = append(es, fight...)
	}
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}
	for _, mode := range []string{"Build", "Read", "Stream"} {
		t.Run(mode, func(t *testing.T) {
			p := shareRuleParams(params()) // the share rule is raid-only
			p.TankCapableSpecs = []string{"WARRIOR.protection"}
			p.SpecFor = func(f model.Fight, id string) string {
				if id == alia.ID && f.EncounterID == 7 {
					return "MAGE.frost"
				}
				return "WARRIOR.protection"
			}
			var result Result
			var err error
			switch mode {
			case "Build":
				result, err = Build(es, p)
			case "Read":
				result, err = Read(strings.NewReader("synthetic"), decode, p)
			case "Stream":
				result, err = Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
					want := "dps"
					if sf.Fight.EncounterID == 8 {
						want = "tank"
					}
					if sf.Fight.Roles[alia.ID] != want {
						t.Fatalf("stream callback lost spec gate: %v", sf.Fight.Roles)
					}
					return nil
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			run := only(t, result)
			if len(run.Fights) != 2 || run.Fights[0].Roles[alia.ID] != "dps" || run.Fights[1].Roles[alia.ID] != "tank" {
				t.Fatal("fight-local spec gate lost across entry points")
			}
		})
	}
}

func TestTankSpecGatePerFight(t *testing.T) {
	for _, tc := range []struct {
		name, spec, want string
		healer, lookup   bool
	}{
		{"nil lookup", "", "tank", false, false},
		{"unknown spec", "", "tank", false, true},
		{"tank capable", "WARRIOR.protection", "tank", false, true},
		// Ruling: tank-capable, not primary-role tank, still tanks on share.
		{"tank capable non-primary", "WARRIOR.arms", "tank", false, true},
		{"known dps spec", "MAGE.frost", "dps", false, true},
		{"known healer spec", "PRIEST.holy", "healer", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := params()
			p.TankCapableSpecs = []string{"WARRIOR.arms", "WARRIOR.protection"}
			p.PrimaryTankSpecs = []string{"WARRIOR.protection"}
			calls := 0
			if tc.lookup {
				p.SpecFor = func(f model.Fight, id string) string {
					calls++
					if id != alia.ID {
						t.Fatalf("lookup for nonparticipant %q", id)
					}
					if f.EncounterID == 8 {
						return "MAGE.frost"
					} // a respec must not inherit a tank role
					if f.EncounterID != 7 {
						t.Fatal("lookup lost fight context")
					}
					return tc.spec
				}
			}
			for _, encounter := range []int64{7, 8} {
				output := modeltest.At(1).Src(alia).Dst(giant).Damage(100, -1).Build()
				if tc.healer {
					output = modeltest.At(1).Src(alia).Dst(alia).Heal(100, 0).Build()
				}
				f := model.Fight{EncounterID: encounter, Players: []model.Actor{alia}, Roles: map[string]string{}, Events: []model.Event{
					output, modeltest.At(2).Src(giant).Dst(alia).Damage(100, -1).Landed().Build(),
				}}
				makeDetail(f, p)
				want := tc.want
				if encounter == 8 && tc.lookup {
					want = "dps"
					if tc.healer {
						want = "healer"
					}
				}
				if got := f.Roles[alia.ID]; got != want {
					t.Errorf("fight=%d role=%q want %q", encounter, got, want)
				}
			}
			if tc.lookup && calls != 2 {
				t.Errorf("spec lookup calls=%d want 2", calls)
			}
		})
	}
}

func TestPrimaryTankSpecStillNeedsMeleeShare(t *testing.T) {
	p := params()
	p.TankCapableSpecs = []string{"WARRIOR.protection"}
	p.PrimaryTankSpecs = []string{"WARRIOR.protection"}
	p.SpecFor = func(model.Fight, string) string { return "WARRIOR.protection" }
	f := model.Fight{Players: []model.Actor{alia}, Roles: map[string]string{}, Events: []model.Event{
		modeltest.At(1).Src(alia).Dst(giant).Damage(100, -1).Build(),
	}}
	makeDetail(f, p)
	if got := f.Roles[alia.ID]; got != "dps" {
		t.Fatalf("spec without exposure invented tank: %q", got)
	}
}

func TestTankMeleeShareBoundary(t *testing.T) {
	for _, amount := range []int64{19, 20, 21} {
		hostile := giant
		hostile.Flags = 0x40
		f := model.Fight{Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: []model.Event{
			modeltest.At(1).Src(alia).Dst(hostile).Damage(100, -1).Build(),
			modeltest.At(2).Src(hostile).Dst(alia).Damage(amount, -1).Landed().Build(),
			modeltest.At(3).Src(hostile).Dst(bram).Damage(100-amount, -1).Landed().Build(),
		}}
		p := params()
		p.TankMinMeleeDamageShare = .20
		makeDetail(f, p)
		want := "dps"
		if amount >= 20 {
			want = "tank"
		}
		if got := f.Roles[alia.ID]; got != want {
			t.Errorf("damage=%d: role=%q want %q", amount, got, want)
		}
	}
}

func TestTankMeleeEligibleDamageOnly(t *testing.T) {
	hostile := giant
	hostile.Flags = 0x40
	outsider := modeltest.Player("Invented Excluded Visitor")
	petTarget := modeltest.Pet("Invented Defender", bram)
	for _, tc := range []struct {
		name  string
		event model.Event
	}{
		{"nonparticipant", modeltest.At(4).Src(hostile).Dst(outsider).Damage(10000, -1).Landed().Build()},
		{"player source", modeltest.At(4).Src(alia).Dst(bram).Damage(10000, -1).Landed().Build()},
		{"friendly npc", modeltest.At(4).Src(model.Actor{ID: hostile.ID, Flags: 0x10}).Dst(bram).Damage(10000, -1).Landed().Build()},
		{"neutral npc", modeltest.At(4).Src(model.Actor{ID: hostile.ID, Flags: 0x20}).Dst(bram).Damage(10000, -1).Landed().Build()},
		{"unknown reaction", modeltest.At(4).Src(model.Actor{ID: giant.ID}).Dst(bram).Damage(10000, -1).Landed().Build()},
		{"guardian", modeltest.At(4).Src(model.Actor{ID: hostile.ID, Flags: 0x2040}).Dst(bram).Damage(10000, -1).Landed().Build()},
		{"owned npc", modeltest.At(4).Src(model.Actor{ID: "Creature-0-0-0-0-92-00000001", Flags: 0x40}).Dst(bram).Damage(10000, -1).Landed().Build()},
		{"spell damage", modeltest.At(4).Src(hostile).Dst(bram).Damage(10000, -1).Build()},
		{"source duplicate", func() model.Event {
			e := modeltest.At(4).Src(hostile).Dst(bram).Damage(10000, -1).Build()
			e.Stream = model.SwingSource
			return e
		}()},
		{"overkill", modeltest.At(4).Src(hostile).Dst(bram).Damage(10000, 10000).Landed().Build()},
		{"missing damage", model.Event{TimeMs: 4, Kind: model.Damage, Stream: model.SwingLanded, Src: hostile, Dst: bram}},
		{"negative damage", modeltest.At(4).Src(hostile).Dst(bram).Damage(-10000, -1).Landed().Build()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, bossFight := range []bool{false, true} {
				f := model.Fight{Boss: bossFight, BossUnits: []string{hostile.ID, "Creature-0-0-0-0-92-00000001"}, Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Owners: map[string]string{petTarget.ID: bram.ID, "Creature-0-0-0-0-92-00000001": bram.ID}, Events: []model.Event{
					modeltest.At(1).Src(hostile).Dst(alia).Damage(50, -1).Landed().Build(),
					modeltest.At(2).Src(hostile).Dst(bram).Damage(50, -1).Landed().Build(), tc.event,
				}}
				makeDetail(f, params())
				if got := f.Roles[alia.ID]; got != "tank" {
					t.Errorf("boss=%v: excluded event diluted tank to %q", bossFight, got)
				}
			}
		})
	}
}

func TestTankBossMeleeOnly(t *testing.T) {
	hostile, add := giant, modeltest.Creature("Invented Melee Add", 93)
	hostile.Flags, add.Flags = 0x40, 0x40
	for _, bossFight := range []bool{false, true} {
		f := model.Fight{Boss: bossFight, BossUnits: []string{hostile.ID}, Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: []model.Event{
			modeltest.At(1).Src(alia).Dst(hostile).Damage(1, -1).Build(),
			modeltest.At(2).Src(bram).Dst(hostile).Damage(1, -1).Build(),
			modeltest.At(3).Src(hostile).Dst(alia).Damage(100, -1).Landed().Build(),
			modeltest.At(4).Src(add).Dst(bram).Damage(900, -1).Landed().Build(),
		}}
		makeDetail(f, params())
		wantA, wantB := "dps", "tank"
		if bossFight {
			wantA, wantB = "tank", "dps"
		}
		if f.Roles[alia.ID] != wantA || f.Roles[bram.ID] != wantB {
			t.Errorf("boss=%v: roles=%v", bossFight, f.Roles)
		}
	}
}

func TestNoEligibleMeleeKeepsMeasuredRole(t *testing.T) {
	f := model.Fight{Boss: true, Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: []model.Event{
		modeltest.At(1).Src(alia).Dst(giant).Damage(100, -1).Build(),
		modeltest.At(2).Src(bram).Dst(alia).Heal(100, 0).Build(),
	}}
	makeDetail(f, params())
	if f.Roles[alia.ID] != "dps" || f.Roles[bram.ID] != "healer" {
		t.Fatalf("measured roles lost without tank evidence: %v", f.Roles)
	}
}

func TestTrashTankRequiresMeleeDamageShare(t *testing.T) {
	hostile := giant
	hostile.Flags = 0x40 // REACTION_HOSTILE
	es := []model.Event{
		{TimeMs: 0},
		modeltest.At(20000).Src(alia).Dst(hostile).Damage(100, -1).Build(),
		modeltest.At(20001).Src(hostile).Dst(alia).Damage(10, -1).Landed().Build(),
		modeltest.At(20002).Src(hostile).Dst(alia).Damage(10, -1).Landed().Build(),
		modeltest.At(20003).Src(hostile).Dst(bram).Damage(980, -1).Landed().Build(),
	}
	// Night fallback can mask a broken detailed measurement. Pin the raw
	// per-fight predicate independently before checking the projected result.
	measured := model.Fight{Players: []model.Actor{alia, bram}, Roles: map[string]string{}, Events: es}
	makeDetail(measured, params())
	if measured.Roles[alia.ID] != "dps" || measured.Roles[bram.ID] != "tank" {
		t.Fatalf("measured damage-share roles=%v", measured.Roles)
	}
	// The share rule is raid-only and a trash-only run is never a raid: open
	// the run with a raid boss kill (alia deals damage there; bram is present,
	// proven by his talent line, without output, so he has no night role).
	start, end := modeltest.Encounter(model.Encounter{ID: 7, Name: giant.Name, InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, 1000, 2000)
	opener := modeltest.At(1001).Src(alia).Dst(hostile).Damage(100, -1).Build()
	opener.InfoUnit, opener.HPMax = hostile.ID, model.Some(1000)
	run := only(t, build(t, append([]model.Event{es[0], start, modeltest.At(1001).Info(model.Combatant{PlayerID: bram.ID}).Build(), opener, end}, es[1:]...), shareRuleParams(params())))
	if run.Kind != model.RunRaid || len(run.Fights) != 2 {
		t.Fatalf("fixture must be a raid run with a boss and a trash pull: %v, %d fights", run.Kind, len(run.Fights))
	}
	f := run.Fights[1]
	if f.Boss || len(f.BossUnits) != 0 {
		t.Fatal("fixture must be a trash pull")
	}
	if got := f.Roles[alia.ID]; got != "dps" {
		t.Fatalf("two light swings: role=%q want dps", got)
	}
	if got := f.Roles[bram.ID]; got != "tank" {
		t.Fatalf("measured tank: role=%q want tank", got)
	}
}
