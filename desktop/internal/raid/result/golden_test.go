package result

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

var updateGolden = flag.Bool("update-night-golden", false, "regenerate the synthetic night fixture")

// Reuses the modeltest builders used by fights and score. Every actor, instance,
// encounter, amount and timestamp is synthetic. No private file is read.
func syntheticNight(t *testing.T) Input {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC).UnixMilli()
	players := []model.Actor{mt.Player("Alia-Stone-PvP-EU"), mt.Player("Bram-Oak-Hill-PvP-EU"), mt.Player("Élan-e\u0301-PvP-EU"), mt.Player("Dara-Mist-PvP-EU")}
	boss := mt.Creature("Training Colossus", 42)
	boss.Flags = 0x40 // Explicit hostile melee evidence for the tank fixture.
	events := []model.Event{{TimeMs: start - 1000, Kind: model.Header, Raw: []string{"22", "BUILD_VERSION", "1.2.3.456", "ADVANCED_LOG_ENABLED", "1"}}, mt.At(start-500).Zone(99, "Training Instance", 1).Build()}
	for pull := 0; pull < 2; pull++ {
		at := start + int64(pull)*120000
		a, b := mt.Encounter(model.Encounter{ID: 42, Name: boss.Name, InstanceID: model.Some(99), Difficulty: 1, GroupSize: 10, Success: model.Some(int64(1 - pull)), FightMs: model.Some(60000)}, at, at+60000)
		events = append(events, a)
		for _, p := range players {
			events = append(events, mt.At(at+1).Info(model.Combatant{PlayerID: p.ID}).Build())
		}
		for i, p := range players {
			// The last roster member has only incoming evidence: no measured zero.
			if i == 3 {
				events = append(events, mt.At(at+110).Src(boss).Dst(p).Damage(10, -1).Landed().Build())
				continue
			}
			events = append(events, model.Event{TimeMs: at + 100 + int64(i)*2, Kind: model.CastSuccess, Src: p, SpellID: 123, SpellName: "Training Bolt"})
			e := mt.At(at+101+int64(i)*2).Src(p).Dst(boss).Damage(int64(i+1)*100, -1).Build()
			e.InfoUnit = boss.ID
			e.HPMax = model.Some(10000)
			e.HP = model.Some(9000)
			events = append(events, e)
		}
		if pull == 1 {
			events = append(events, mt.At(at+30000).Dst(players[0]).Died(0).Build())
		}
		events = append(events, b)
	}
	events = append(events, mt.At(start+190000).Zone(0, "Training Outdoors", 0).Build())
	for i := range events {
		events[i].OffsetH = 3
	}
	p := c.Scoring.Fights
	r, err := fights.Build(events, fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind, TalentNode: c.TalentLookup(), TalentMinPoints: c.TalentNodes.MinimumPoints, ClassSpell: c.ClassSpellLookup(), DetailsFor: func(model.Fight) bool { return true }})
	if err != nil || len(r.Runs) != 1 {
		t.Fatalf("synthetic segmentation: %v, runs %d", err, len(r.Runs))
	}
	run := r.Runs[0]
	var deaths []model.Death
	var wipes []model.Wipe
	for _, f := range run.Fights {
		ds, ws, _, err := death.Review(f, run.EndMs, *c)
		if err != nil {
			t.Fatal(err)
		}
		deaths = append(deaths, ds...)
		wipes = append(wipes, ws...)
	}
	scores := score.Score(run.Fights, deaths, nil, *c)
	if err := score.Validate(scores); err != nil {
		t.Fatal(err)
	}
	return Input{Kind: run.Kind, ConfigVersion: c.Scoring.Version, Build: run.Build, InstanceID: model.Some(run.InstanceID), InstanceName: run.InstanceName, Fights: run.Fights, Roster: run.Roster, Loggers: []string{}, Scores: scores, Deaths: deaths, Wipes: wipes}
}

func TestSyntheticNightGolden(t *testing.T) {
	in := syntheticNight(t)
	file, err := Encode(in)
	v := decodeFile(t, file, err)
	if len(v["players"].(map[string]any)) != 4 || len(v["fights"].([]any)) != 2 || len(v["wipes"].([]any)) != 1 {
		t.Fatal("fixture lost its coverage cases")
	}
	if v["formatVersion"] != float64(1) || obj(v["raid"])["name"] != "Training Instance" {
		t.Fatal("opening zone name or format version changed")
	}
	warned := 0
	for _, row := range obj(v["players"]) {
		player := obj(row)
		flags := player["flags"].([]any)
		if obj(player["night"])["score"] == nil {
			if len(flags) != 0 {
				t.Fatal("non-counting player's fight flags promoted")
			}
		} else {
			if len(flags) != 1 || flags[0] != "uncalibratedSpec" {
				t.Fatal("counting fights must yield one night warning", flags)
			}
			warned++
		}
	}
	if warned != 3 {
		t.Fatal("fixture lost counting flag coverage")
	}
	scored, unmeasured := 0, 0
	for _, n := range in.Scores {
		if n.Tenths.Present {
			scored++
		} else {
			unmeasured++
		}
	}
	if scored != 3 || unmeasured != 1 {
		t.Fatalf("fixture scores: %d measured, %d unmeasured", scored, unmeasured)
	}
	path := filepath.Join("testdata", "night-golden-v1.json")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, file.Bytes, 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file.Bytes, want) {
		t.Fatal("canonical night differs from reviewed synthetic golden; use -update-night-golden only for an intentional contract change")
	}
	again, err := Encode(syntheticNight(t))
	if err != nil || !bytes.Equal(file.Bytes, again.Bytes) {
		t.Fatal("whole pipeline is nondeterministic", err)
	}
}
