package score_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// sourcedForeverConfig loads the shipped rules with the synthetic snapshot,
// its first boss (bossId 42, encounter 3062) attributed to source.
func sourcedForeverConfig(t *testing.T, source string) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	raw, err := os.ReadFile("../cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	v["bosses"].([]any)[0].(map[string]any)["source"] = source
	if source == "warcraftlogs" {
		wclAttribution(v)
	}
	raw, err = json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	c, err := loadRules(t, files, nil)
	if err != nil {
		t.Fatalf("snapshot with source %q refused: %v", source, err)
	}
	return c.Snapshot()
}

// wclAttribution makes the synthetic snapshot a Warcraft Logs file: the
// loader refuses a warcraftlogs boss in a Forever Logs file, so a
// warcraftlogs cell comes only from a file that is Warcraft Logs throughout.
func wclAttribution(v map[string]any) {
	src := v["source"].(map[string]any)
	src["name"], src["url"] = "Warcraft Logs", "https://forever.warcraftlogs.com/"
	src["filters"].(map[string]any)["damageMode"] = "all-enemies"
	for _, b := range v["bosses"].([]any) {
		b.(map[string]any)["source"] = "warcraftlogs"
	}
}

func sourcedFight() model.Fight {
	f := fixture("dps", "dps")
	f.EncounterID = 3062
	f.Specs = map[string]string{f.Players[0].ID: "WARRIOR.fury"}
	for i := range f.Events {
		if f.Events[i].Kind == model.Damage {
			f.Events[i].Amount = model.Some(9000)
		}
	}
	return f
}

func scoreWithWarcraftLogs(f model.Fight, c cfg.Config, on bool) []model.NightScore {
	n := score.NewNight(model.RunRaid, []model.Fight{f}, nil, c)
	n.IncludeWarcraftLogsBaseline(on)
	n.Fight(f, nil)
	return n.Result()
}

// A warcraftlogs cell scores like a foreverlogs one and says where it came
// from, but only with the reader switch on. Off (the default, Score and every
// producer while WarcraftLogsReaderReady is false) it is not applied at all:
// the row keeps the role method, exactly as if the snapshot had no such boss.
func TestForeverWarcraftLogsCellBehindReaderSwitch(t *testing.T) {
	f := sourcedFight()
	c := sourcedForeverConfig(t, "warcraftlogs")
	hit := f.Players[0].ID

	on := scoreWithWarcraftLogs(f, c, true)
	for _, n := range on {
		p := part(t, n, "output")
		if n.PlayerID == hit {
			if p.Tenths != model.Some(350) || p.Baseline != "external:warcraft-logs:2026-01-02" || p.BaselineEntries != model.Some(15) {
				t.Fatalf("warcraftlogs cell not applied with its own attribution: %+v", p)
			}
			if slices.Contains(n.Fights[0].Flags, "uncalibratedSpec") {
				t.Fatal("applied cell left uncalibratedSpec")
			}
		} else if p.Baseline != "role" {
			t.Fatalf("peer changed: %+v", p)
		}
	}

	// Switch off: identical to scoring with no snapshot at all.
	none := c
	none.Forever = nil
	want := score.Score([]model.Fight{f}, nil, nil, none)
	for name, got := range map[string][]model.NightScore{
		"Score":      score.Score([]model.Fight{f}, nil, nil, c),
		"switch off": scoreWithWarcraftLogs(f, c, false),
	} {
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: a warcraftlogs cell changed scoring with the reader switch off", name)
		}
		for _, n := range got {
			if n.PlayerID == hit && part(t, n, "output").Baseline != "role" {
				t.Fatalf("%s: %+v", name, part(t, n, "output"))
			}
		}
	}
}

// The switch never touches a foreverlogs boss, named or by default.
func TestForeverForeverLogsCellIgnoresWarcraftLogsSwitch(t *testing.T) {
	t.Parallel()
	f := sourcedFight()
	want := score.Score([]model.Fight{f}, nil, nil, foreverConfig(t)) // no source key
	for _, c := range []cfg.Config{foreverConfig(t), sourcedForeverConfig(t, "foreverlogs")} {
		for _, on := range []bool{false, true} {
			got := scoreWithWarcraftLogs(f, c, on)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("switch %v: foreverlogs scoring changed", on)
			}
			for _, n := range got {
				if p := part(t, n, "output"); n.PlayerID == f.Players[0].ID && p.Baseline != "external:forever-logs:2026-01-02" {
					t.Fatalf("switch %v: %+v", on, p)
				}
			}
		}
	}
}

// The site's night reader accepts external:warcraft-logs:<date> and dated nights
// may use a Warcraft Logs file, so the producers apply warcraftlogs
// cells. With the switch off a Warcraft Logs baseline would score every row by
// the role method.
func TestWarcraftLogsReaderSwitchOn(t *testing.T) {
	if !score.WarcraftLogsReaderReady {
		t.Fatal("WarcraftLogsReaderReady is off: a Warcraft Logs baseline would score every row by the role method")
	}
}
