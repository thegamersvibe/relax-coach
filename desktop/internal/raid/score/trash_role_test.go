package score_test

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func TestTrashEmptyMeasuredRoleStaysUnscored(t *testing.T) {
	c := config(t)
	fp := c.Scoring.Fights
	p := fights.Params{PullGapMs: fp.PullGapMs, TailMs: fp.TailMs, ReentryGapMs: fp.ReentryGapMs,
		TankMinMeleeDamageShare: fp.TankMinMeleeDamageShare, TankMinUnitHoldSwings: fp.TankMinUnitHoldSwings, TankMinBossSwingShare: fp.TankMinBossSwingShare, TankMinTopRatio: fp.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: fp.HealerRequiresNotTank,
		HealerMinHealingDamageRatio: fp.HealerMinHealingDamageRatio, HealerStrictlyGreater: fp.HealerStrictlyGreater,
		BossUnitSelection: fp.BossUnitSelection, InstanceKind: c.InstanceKind}
	a, peer := mt.Player("Invented Idle Member"), mt.Player("Invented Active Peer")
	npc := mt.Creature("Invented Role Sentinel", 81)
	npc.Flags = 0x40
	for _, night := range []string{"dps", "healer", "tank"} {
		for _, mode := range []string{"Build", "Read", "Stream"} {
			for _, trashOnly := range []bool{false, true} {
				t.Run(night+"/"+mode+"/trashOnly="+map[bool]string{true: "true", false: "false"}[trashOnly], func(t *testing.T) {
					start, end := mt.Encounter(model.Encounter{ID: 7, InstanceID: model.Some(329), GroupSize: 10, FightMs: model.Some(60000), Success: model.Some(1)}, 1000, 61000)
					output := mt.At(2000).Src(a).Dst(npc).Damage(100, -1).Build()
					output.InfoUnit, output.HPMax = npc.ID, model.Some(10000)
					es := []model.Event{start, output}
					if night == "healer" {
						es = append(es, mt.At(3000).Src(a).Dst(peer).Heal(1000, 0).Build())
					}
					if night == "tank" {
						es = append(es, mt.At(3000).Src(npc).Dst(a).Damage(100, -1).Landed().Build())
					}
					es = append(es, end,
						mt.At(100000).Src(peer).Dst(npc).Damage(100, -1).Build(),
						// An observed miss still provides neither damage nor healing.
						mt.At(100001).Src(a).Dst(npc).Miss("MISS").Build(),
						mt.At(100002).Src(npc).Dst(a).Damage(10, -1).Build(),
						model.Event{TimeMs: 120000})
					p.DetailsFor = func(f model.Fight) bool { return !trashOnly || !f.Boss }
					decode := func(_ io.Reader, emit func(model.Event)) error {
						for _, e := range es {
							emit(e)
						}
						return nil
					}
					checked := 0
					check := func(f model.Fight) {
						if f.Boss {
							return
						}
						checked++
						if f.Roles[a.ID] != "" {
							t.Errorf("empty measured role became %q", f.Roles[a.ID])
						}
						ns := score.Score([]model.Fight{f}, nil, nil, c)
						for _, n := range ns {
							if n.PlayerID == a.ID && (len(n.Fights) != 0 || n.Tenths.Present) {
								t.Errorf("unknown trash member acquired score rows: %d", len(n.Fights))
							}
						}
						// A measured peer proves scoring was not skipped by admission.
						if len(playerScore(t, ns, peer).Fights) != 1 {
							t.Fatal("control peer was not scored")
						}
					}
					var r fights.Result
					var err error
					switch mode {
					case "Build":
						r, err = fights.Build(es, p)
					case "Read":
						r, err = fights.Read(strings.NewReader("synthetic"), decode, p)
					case "Stream":
						r, err = fights.Stream(strings.NewReader("synthetic"), decode, p, func(sf fights.StreamedFight) error { check(sf.Fight); return nil })
					}
					if err != nil {
						t.Fatal(err)
					}
					if len(r.Runs) != 1 || len(r.Runs[0].Fights) != 2 {
						t.Fatal("fixture lost its boss or trash")
					}
					if mode != "Stream" {
						check(r.Runs[0].Fights[1])
					}
					if checked != 1 {
						t.Fatalf("checked trash fights=%d", checked)
					}
				})
			}
		}
	}
}
