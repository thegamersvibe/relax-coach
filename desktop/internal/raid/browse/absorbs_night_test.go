package browse

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// externalHealerRun is one kill whose first healer is scored against the
// synthetic external foreverlogs hps baseline, with that healer's shield of
// the given amount (no shield line at 0).
func externalHealerRun(t *testing.T, shield int64) (cfg.Config, model.Fight) {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil || len(names) == 0 {
		t.Fatal("rules", err)
	}
	for _, name := range append(names, "../cfg/testdata/baseline-forever-synthetic.json") {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		base := filepath.Base(name)
		if strings.HasPrefix(base, "baseline-forever-") {
			base = "baseline-forever.json"
		}
		files[base] = &fstest.MapFile{Data: b}
	}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	boss := mt.Creature("Training Colossus", 42)
	start, end := mt.Encounter(model.Encounter{ID: 3062, Name: boss.Name, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(1), FightMs: model.Some(60000)}, 100000, 160000)
	b := mt.NewFight(strings.Repeat("c", 64), *end.Enc, start, end).BossUnits(boss)
	players := []model.Actor{mt.Player("Alia-Stone-PvP-EU"), mt.Player("Bram-Oak-Hill-PvP-EU"), mt.Player("Cato-PvP-EU")}
	for i, role := range []string{"healer", "healer", "dps"} {
		b.Players(players[i]).Role(players[i], role)
	}
	f := b.Build()
	f.InstanceID = 99
	healer, target := players[0], players[2]
	f.Specs = map[string]string{healer.ID: "PRIEST.holy"}
	for _, p := range players {
		f.Events = append(f.Events, mt.At(110000).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{TimeMs: 110000, Kind: model.CastSuccess, Src: p})
	}
	f.Events = append(f.Events,
		model.Event{TimeMs: 119000, InfoUnit: target.ID, HP: model.Some(50), HPMax: model.Some(100)},
		mt.At(120000).Src(healer).Dst(target).Heal(6000, 0).Build())
	if shield > 0 {
		f.Events = append(f.Events, mt.At(121000).Src(boss).Dst(target).Absorb(healer, 17, shield).Build())
	}
	return c.Snapshot(), f
}

type nightBytes struct {
	night []byte
	files [][]byte // both formats: manifest then every part
}

func encodeNight(t *testing.T, c cfg.Config, f model.Fight, scores []model.NightScore) nightBytes {
	t.Helper()
	if err := score.Validate(scores); err != nil {
		t.Fatal(err)
	}
	in := Input{Config: c, Result: result.Input{Kind: model.RunRaid, ConfigVersion: c.Scoring.Version, InstanceName: "Training Instance", InstanceID: model.Some(99), Roster: f.Players, Loggers: []string{}, Fights: []model.Fight{f}, Scores: scores}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: c.Scoring.Death.WindowMs}
	night, err := result.Encode(in.Result)
	if err != nil {
		t.Fatal(err)
	}
	in.NightFile = night
	out := nightBytes{night: night.Bytes}
	for _, version := range []int{1, 2} {
		in.FormatVersion = version
		pack, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		out.files = append(out.files, pack.ManifestJSON)
		for _, part := range pack.Parts {
			out.files = append(out.files, part.JSON)
		}
	}
	return out
}

// buiden r1 point 1. With the absorb release switch off, a night scored against
// the external healer baseline must be byte-identical to main: night file,
// content hash (the pack revision) and every pack file in both formats.
//
// Main's score engine is this branch's engine minus the one evidence key, so
// main's bytes are rebuilt in process: score with the switch on, delete
// compared_absorbs_excluded from every part, encode. The flag-off output must
// equal that byte for byte. Comparing against "flag on with the key removed"
// rather than a frozen hash keeps the test valid as main changes the night
// format; the pinned main hashes were checked once out of tree (PR-12C.md).
// The zero case matters: an always-written key of 0 already changed the hash.
func TestAbsorbsFlagOffExternalHealerNightMatchesMain(t *testing.T) {
	for _, shield := range []int64{0, 300} {
		c, f := externalHealerRun(t, shield)
		off := score.Score([]model.Fight{f}, nil, nil, c)
		n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, c)
		n.IncludeAbsorbEvidence(true)
		n.Fight(f, nil)
		on := n.Result()
		external := 0
		for i := range on {
			for j := range on[i].Fights {
				for k := range on[i].Fights[j].Parts {
					part := &on[i].Fights[j].Parts[k]
					v, ok := part.Evidence.Counts["compared_absorbs_excluded"]
					if !ok {
						continue
					}
					if !strings.HasPrefix(part.Baseline, "external:forever-logs:") || v != shield {
						t.Fatalf("shield %d: unexpected absorb evidence %d on %q", shield, v, part.Baseline)
					}
					external++
					counts := map[string]int64{}
					for key, n := range part.Evidence.Counts {
						if key != "compared_absorbs_excluded" {
							counts[key] = n
						}
					}
					part.Evidence.Counts = counts
				}
			}
		}
		if external != 1 {
			t.Fatalf("shield %d: want one external hps output with the key, got %d", shield, external)
		}
		got, main := encodeNight(t, c, f, off), encodeNight(t, c, f, on)
		if bytes.Contains(got.night, []byte("compared_absorbs_excluded")) {
			t.Fatalf("shield %d: flag-off night file carries the absorb evidence key", shield)
		}
		if !bytes.Equal(got.night, main.night) {
			t.Fatalf("shield %d: flag-off night file differs from main's", shield)
		}
		if len(got.files) != len(main.files) || len(got.files) < 4 {
			t.Fatalf("shield %d: pack file count %d vs %d", shield, len(got.files), len(main.files))
		}
		for i := range got.files {
			if !bytes.Equal(got.files[i], main.files[i]) {
				t.Fatalf("shield %d: flag-off pack file %d differs from main's", shield, i)
			}
		}
	}
}
