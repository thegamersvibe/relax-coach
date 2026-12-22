package browse

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

var updateBrowse = flag.Bool("update-browse-goldens", false, "regenerate synthetic browser pack goldens")

// This test-only producer is kept identical to result's reviewed golden producer.
// Comparing its output to result/testdata/night-golden-v1.json catches drift.
func r10Night(t *testing.T) result.Input {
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
	return result.Input{Kind: run.Kind, ConfigVersion: c.Scoring.Version, Build: run.Build, InstanceID: model.Some(run.InstanceID), InstanceName: run.InstanceName, Fights: run.Fights, Roster: run.Roster, Loggers: []string{}, Scores: scores, Deaths: deaths, Wipes: wipes}
}

func goldenInput(t *testing.T) Input {
	t.Helper()
	n := r10Night(t)
	f, err := result.Encode(n)
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile("../result/testdata/night-golden-v1.json")
	if err != nil || !bytes.Equal(original, f.Bytes) {
		t.Fatal("producer differs from R10 golden", err)
	}
	return Input{Config: activityConfig(t), Result: n, NightFile: f, Engine: "1.9.3", AdvancedLogging: true, DeathWindowMs: 10000}
}
func TestR10GoldenPack(t *testing.T) {
	in := goldenInput(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Encode(goldenInput(t))
	if err != nil || !reflect.DeepEqual(p, again) {
		t.Fatal("whole pipeline nondeterminism", err)
	}
	golden(t, "manifest.json", p.ManifestJSON)
	for i, part := range p.Parts {
		golden(t, partName(i), part.JSON)
	}
	if output := os.Getenv("BROWSE_PACK_OUT"); output != "" {
		exportPack(t, filepath.Join(output, "r10"), p)
	}
}
func partName(i int) string { return fmt.Sprintf("%03d.json", i) }
func golden(t *testing.T, name string, raw []byte) {
	t.Helper()
	path := filepath.Join("testdata", "r10", name)
	if *updateBrowse {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, raw) {
		t.Fatalf("golden differs: %s", name)
	}
}
func exportPack(t *testing.T, dir string, p Pack) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"manifest.json": p.ManifestJSON}
	paths := []string{}
	for i, part := range p.Parts {
		files[partName(i)] = part.JSON
		files[partName(i)+".gz"] = part.Gzip
		paths = append(paths, part.Path)
	}
	raw, err := json.Marshal(paths)
	if err != nil {
		t.Fatal(err)
	}
	files["paths.json"] = raw
	for name, raw := range files {
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
}
func validateSite(t *testing.T, p Pack) {
	t.Helper()
	validateSnapshotPack(t, p)
	root := os.Getenv("BROWSE_SITE_ROOT")
	if root == "" {
		t.Log("site snapshot checked; live Zod reader skipped: BROWSE_SITE_ROOT is unset")
		return
	}
	dir := t.TempDir()
	exportPack(t, dir, p)
	command := exec.Command("node", "testdata/validate-site.mjs", root, dir)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("site schemas: %v\n%s", err, out)
	}
	t.Log(string(out))
}
func TestSiteSchemas(t *testing.T) {
	in := goldenInput(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	validateSite(t, p)
	if os.Getenv("BROWSE_SITE_V2") == "1" {
		var r Registry
		if err := r.Register(extension("gear", ExtraObject{Value: object{"kind": "gear", "players": []any{}}})); err != nil {
			t.Fatal(err)
		}
		p, err := r.Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		validateSite(t, p)
		if output := os.Getenv("BROWSE_PACK_OUT"); output != "" {
			exportPack(t, filepath.Join(output, "r10-v2"), p)
		}
	}
}
