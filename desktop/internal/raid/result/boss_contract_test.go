package result_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func TestPartialBossWithoutEndIsExcludedFromNightID(t *testing.T) {
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	start, end := mt.Encounter(model.Encounter{ID: 42, Name: "Training Colossus", InstanceID: model.Some(99), Difficulty: 1, GroupSize: 10, Success: model.Some(0), FightMs: model.Some(60000)}, 1000, 61000)
	cut, _ := mt.Encounter(model.Encounter{ID: 43, Name: "Training Sentinel", InstanceID: model.Some(99), Difficulty: 1, GroupSize: 10}, 121000, 130000)
	// The second boss has no ENCOUNTER_END: exercise the real producer boundary.
	p := c.Scoring.Fights
	member := mt.Player("InventedMember-Example")
	member.Flags = 0x514
	built, err := fights.Build([]model.Event{start, {TimeMs: 1001, Kind: model.CastSuccess, Src: member}, end, cut, {TimeMs: 121001, Kind: model.CastSuccess, Src: member}}, fights.Params{PullGapMs: p.PullGapMs, TailMs: p.TailMs, LowConfidenceFightMs: c.Scoring.Confidence.LowConfidenceFightMs, ReentryGapMs: p.ReentryGapMs, TankMinMeleeDamageShare: p.TankMinMeleeDamageShare, TankMinUnitHoldSwings: p.TankMinUnitHoldSwings, TankMinBossSwingShare: p.TankMinBossSwingShare, TankMinTopRatio: p.TankMinTopRatio, TankCapableClasses: c.TankCapableClasses(), HealerRequiresNotTank: p.HealerRequiresNotTank, HealerMinHealingDamageRatio: p.HealerMinHealingDamageRatio, HealerStrictlyGreater: p.HealerStrictlyGreater, BossUnitSelection: p.BossUnitSelection, InstanceKind: c.InstanceKind})
	if err != nil || len(built.Runs) != 1 || len(built.Runs[0].Fights) != 2 {
		t.Fatalf("missing-end fixture: %v, runs=%d", err, len(built.Runs))
	}
	complete, partial := built.Runs[0].Fights[0], built.Runs[0].Fights[1]
	if !complete.Boss || complete.Partial || !partial.Boss || !partial.Partial || partial.Success.Present || partial.DurationMs.Present {
		t.Fatalf("wrong writer inputs: complete=%+v partial=%+v", complete, partial)
	}
	in := result.Input{Kind: model.RunRaid, ConfigVersion: "1.5.0", Fights: built.Runs[0].Fights}
	file, err := result.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		NightID string
		Fights  []map[string]any
	}
	if err := json.Unmarshal(file.Bytes, &v); err != nil {
		t.Fatal(err)
	}
	wantID := fmt.Sprintf("%x", sha256.Sum256([]byte(complete.ID)))
	if v.NightID != wantID || len(v.Fights) != 2 {
		t.Fatalf("partial entered identity or vanished: %+v", v)
	}
	row := v.Fights[1]
	if row["id"] != partial.ID || row["type"] != "boss" || row["partial"] != true {
		t.Fatalf("missing-end boss shape changed: %v", row)
	}
	if outcome, ok := row["outcome"]; !ok || outcome != nil {
		t.Fatalf("missing end must emit outcome:null: %v", row)
	}
	if duration, ok := row["durationMs"]; !ok || duration != nil {
		t.Fatalf("missing end must emit durationMs:null: %v", row)
	}
	in.Fights = []model.Fight{partial}
	if file, err := result.Encode(in); !errors.Is(err, result.ErrNoBossFight) || file.Bytes != nil || file.Name != "" {
		t.Fatalf("partial-only night produced a file: %q, %v", file.Name, err)
	}
}

func TestCompleteBossFieldsPresentInGoldenAndWipeOnly(t *testing.T) {
	golden, err := os.ReadFile("testdata/night-golden-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%x", sha256.Sum256(golden)); got != "946db482ef5842ce5587594d890ed7be9343e1991a37322d0775ae6a9d180a3e" {
		t.Fatalf("reviewed golden bytes changed: %s", got)
	}
	wipe, err := result.Encode(result.Input{Kind: model.RunRaid, ConfigVersion: "1.5.0", Fights: []model.Fight{{ID: strings.Repeat("c", 64), Boss: true, EncounterID: 42, StartMs: 1000, EndMs: 61000, DurationMs: model.Some(60000), Success: model.Some(0), Players: []model.Actor{mt.Player("InventedMember-Example")}}}})
	if err != nil || wipe.Name == "" {
		t.Fatalf("wipe-only night refused: %v", err)
	}
	for name, data := range map[string][]byte{"golden": golden, "wipe_only": wipe.Bytes} {
		t.Run(name, func(t *testing.T) {
			var v struct{ Fights []map[string]any }
			if err := json.Unmarshal(data, &v); err != nil {
				t.Fatal(err)
			}
			complete := 0
			for _, f := range v.Fights {
				if f["type"] != "boss" || f["partial"] != false {
					continue
				}
				complete++
				for _, key := range []string{"encounterId", "durationMs", "outcome"} {
					if value, ok := f[key]; !ok || value == nil {
						t.Errorf("complete boss %v has missing/null %s", f["id"], key)
					}
				}
				if name == "wipe_only" && f["outcome"] != "wipe" {
					t.Fatal("wipe was not retained")
				}
			}
			if complete == 0 || name == "wipe_only" && complete != 1 {
				t.Fatalf("fixture lost complete-boss coverage: %d", complete)
			}
		})
	}
}
