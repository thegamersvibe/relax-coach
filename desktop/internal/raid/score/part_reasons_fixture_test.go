package score_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.12 part reasons (D1-D4): the night writer over the real engine's
// result. Synthetic fixtures only, shaped after the 13 Dec 3483 pull (N3) and
// the r3 all-unclear night. This file compiles on main 14646de6 (scoring
// config 1.10.1) as well, so the gate-off goldens are generated there.

// partReasonsNight scores the fights as one raid night and returns the night
// writer's input with the production reader switches for the shipped keys.
// The part-reasons gate is left to the caller.
func partReasonsNight(t *testing.T, c cfg.Config, fs ...model.Fight) result.Input {
	t.Helper()
	n := score.NewNight(model.RunRaid, fs, nil, c)
	for _, f := range fs {
		n.Fight(f, nil)
	}
	roster := []model.Actor{}
	seen := map[string]bool{}
	for _, f := range fs {
		for _, p := range f.Players {
			if !seen[p.ID] {
				seen[p.ID] = true
				roster = append(roster, p)
			}
		}
	}
	return result.Input{IncludeSpecs: true, IncludeCoverageDetail: true, Kind: model.RunRaid, ConfigVersion: c.Scoring.Version, InstanceID: model.Some(99), InstanceName: "Training Instance", Fights: fs, Roster: roster, Loggers: []string{}, Scores: n.Result()}
}

// allUnclearNight is the r3 all-unclear dps night: one boss kill whose druid
// output is not applicable (unclear form), so the night is unranked for the
// output core part.
func allUnclearNight(t *testing.T) result.Input {
	return partReasonsNight(t, druidConfig(t, ""), druidFight("DRUID.feral", unclearPull))
}

// mixedNight adds a decided cat pull after the unclear one: output is scored
// on the night, which is ranked on the usual rules.
func mixedNight(t *testing.T) result.Input {
	g := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred)}
	})
	g.ID = "fight-cat"
	g.StartMs, g.EndMs = g.StartMs+120000, g.EndMs+120000
	for i := range g.Events {
		g.Events[i].TimeMs += 120000
	}
	return partReasonsNight(t, druidConfig(t, ""), druidFight("DRUID.feral", unclearPull), g)
}

// The gate-off night files are pinned to scoring config 1.10.5 (main
// e29c74ce had them at 1.10.3, 1.10.4 at 7bc5abdd): RELAX_WRITE_PART_REASONS_GOLDEN=1 writes them.
var partReasonsGateOffGoldens = []struct {
	name  string
	night func(*testing.T) result.Input
}{
	{"part-reasons-gate-off-all-unclear.json", allUnclearNight},
	{"part-reasons-gate-off-mixed.json", mixedNight},
}

// P3: with the reader gate off (its zero value, as result.PartReasonsReady
// ships in 1.9.12), the N3 nights' files are byte-identical to 14646de6's.
func TestPartReasons_GateOff(t *testing.T) {
	for _, g := range partReasonsGateOffGoldens {
		file, err := result.Encode(g.night(t))
		if err != nil {
			t.Fatalf("%s: %v", g.name, err)
		}
		if !json.Valid(file.Bytes) {
			t.Fatalf("%s: invalid JSON", g.name)
		}
		path := filepath.Join("testdata", g.name)
		if os.Getenv("RELAX_WRITE_PART_REASONS_GOLDEN") == "1" {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, file.Bytes, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(file.Bytes, want) {
			t.Fatalf("%s: gate-off night file differs from 14646de6's (%d bytes, golden %d)", g.name, len(file.Bytes), len(want))
		}
	}
}
