package score_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// 1.9.12 part reasons (spec SPEC-1.9.12-part-reasons.md, P1, P2, P4): the
// night writer with its reader gate on, over the real engine's result.

func encodeOn(t *testing.T, in result.Input) map[string]any {
	t.Helper()
	in.IncludePartReasons = true
	file, err := result.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(file.Bytes, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func playerOf(t *testing.T, v map[string]any, name string) map[string]any {
	t.Helper()
	p, ok := v["players"].(map[string]any)[name].(map[string]any)
	if !ok {
		t.Fatalf("no player %q", name)
	}
	return p
}

// scorePart is the engine's part for player id on fight id.
func scorePart(t *testing.T, in result.Input, id, fight, name string) model.Part {
	t.Helper()
	for _, n := range in.Scores {
		for _, fs := range n.Fights {
			if n.PlayerID != id || fs.FightID != fight {
				continue
			}
			for _, p := range fs.Parts {
				if p.Name == name {
					return p
				}
			}
		}
	}
	t.Fatalf("no %s part for %s on %s", name, id, fight)
	return model.Part{}
}

func scoreIndex(t *testing.T, in result.Input, id string) int {
	t.Helper()
	for i, n := range in.Scores {
		if n.PlayerID == id {
			return i
		}
	}
	t.Fatalf("no score for %s", id)
	return -1
}

// P1: an N3 pull gives exactly one entry {fightId, "output", "form_unclear",
// bearMs, catMs, unknownMs}, equal to the part's druid_form_* counts, and that
// fight's parts.output stays null. The decided cat pull beside it gets none.
func TestPartReasons_FormUnclearEntry(t *testing.T) {
	in := mixedNight(t)
	druid := in.Roster[0]
	na := scorePart(t, in, druid.ID, "fight", "output")
	if !na.OutputNotApplicable() {
		t.Fatalf("fixture: the unclear pull's output is not N/A: %+v", na)
	}
	c := na.Evidence.Counts
	if c["druid_form_bear_ms"] <= 0 || c["druid_form_cat_ms"] <= 0 || c["druid_form_unknown_ms"] <= 0 {
		t.Fatalf("fixture: want all three form times non-zero, got %v", c)
	}
	v := encodeOn(t, in)
	p := playerOf(t, v, druid.Name)
	want := []any{map[string]any{"fightId": "fight", "part": "output", "reason": "form_unclear",
		"bearMs": float64(c["druid_form_bear_ms"]), "catMs": float64(c["druid_form_cat_ms"]), "unknownMs": float64(c["druid_form_unknown_ms"])}}
	if !reflect.DeepEqual(p["partReasons"], want) {
		t.Fatalf("partReasons %v\nwant %v", p["partReasons"], want)
	}
	fights := p["fights"].(map[string]any)
	if out := fights["fight"].(map[string]any)["parts"].(map[string]any)["output"]; out != nil {
		t.Fatalf("the N/A pull's parts.output is %v, want null", out)
	}
	if out := fights["fight-cat"].(map[string]any)["parts"].(map[string]any)["output"]; out == nil {
		t.Fatal("fixture: the decided cat pull's output is null")
	}
	if _, ok := p["night"].(map[string]any)["noRankCause"]; ok {
		t.Fatal("noRankCause on a night with a scored output")
	}
	// The control (WARRIOR.fury) has no entry.
	if _, ok := playerOf(t, v, in.Roster[1].Name)["partReasons"]; ok {
		t.Fatal("partReasons on a non-druid")
	}

	// Two N/A pulls: two entries, in the file's fight order (start order), not
	// the scorer's row order.
	two := mixedNight(t)
	h := druidFight("DRUID.feral", unclearPull)
	h.ID = "fight-0"
	h.StartMs, h.EndMs = h.StartMs-120000, h.EndMs-120000
	for i := range h.Events {
		h.Events[i].TimeMs -= 120000
	}
	two = partReasonsNight(t, druidConfig(t, ""), append([]model.Fight{two.Fights[1], two.Fights[0]}, h)...)
	got := playerOf(t, encodeOn(t, two), druid.Name)["partReasons"].([]any)
	if len(got) != 2 || got[0].(map[string]any)["fightId"] != "fight-0" || got[1].(map[string]any)["fightId"] != "fight" {
		t.Fatalf("two N/A pulls: %v", got)
	}
}

// P2: no partReasons key for a not-measured output, a not-built utility, a
// wipe row, a decided bear pull, a cat pull and a non-druid.
func TestPartReasons_AbsentWhenNotN3(t *testing.T) {
	bear := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formDireBearAura), cast(s+1000, d, abilityMaul)}
	})
	cat := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred)}
	})
	wipe := druidFight("DRUID.feral", unclearPull)
	wipe.Success = model.Some(0)
	nonDruid := druidFight("WARRIOR.fury", unclearPull)
	c := druidConfig(t, "")
	cases := map[string]result.Input{
		"decided bear pull": partReasonsNight(t, c, bear),
		"cat pull":          partReasonsNight(t, c, cat),
		"wipe row":          partReasonsNight(t, c, wipe),
		"non-druid":         partReasonsNight(t, c, nonDruid),
	}
	// Not measured: the cat pull's output tried but unmeasured (evidence, no
	// score). Not built: a utility part with no configured measures.
	unmeasured := partReasonsNight(t, c, cat)
	notBuilt := partReasonsNight(t, c, cat)
	for i := range unmeasured.Scores {
		for j := range unmeasured.Scores[i].Fights {
			for k, p := range unmeasured.Scores[i].Fights[j].Parts {
				if p.Name == "output" {
					unmeasured.Scores[i].Fights[j].Parts[k] = model.Part{Name: "output", Evidence: model.Evidence{Text: "Measured values only; unavailable measures are excluded.", Counts: map[string]int64{}}}
				}
			}
		}
	}
	builtUtility := false
	for i := range notBuilt.Scores {
		for j := range notBuilt.Scores[i].Fights {
			for _, p := range notBuilt.Scores[i].Fights[j].Parts {
				builtUtility = builtUtility || p.Name == "utility" && p.NotBuilt
			}
		}
	}
	if !builtUtility {
		t.Fatal("fixture: no not-built utility part")
	}
	cases["not-measured output"] = unmeasured
	cases["not-built utility"] = notBuilt
	for name, in := range cases {
		in.IncludePartReasons = true
		file, err := result.Encode(in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if bytes.Contains(file.Bytes, []byte(`"partReasons"`)) || bytes.Contains(file.Bytes, []byte(`"noRankCause"`)) {
			t.Fatalf("%s: a reason key was written", name)
		}
		// With nothing to say, the gate on changes no byte.
		in.IncludePartReasons = false
		off, err := result.Encode(in)
		if err != nil || !bytes.Equal(off.Bytes, file.Bytes) {
			t.Fatalf("%s: gate on moved bytes with no reason to write (%v)", name, err)
		}
	}
}

// P4: the r3 all-unclear dps night gets noRankCause "form_unclear", and its
// unrankedReason is unchanged. Not written for one decided pull, another
// no-rank reason, a ranked night, the bear-tank control, a dungeon run or a
// writer without coverage detail.
func TestNoRankCause_FormUnclear(t *testing.T) {
	in := allUnclearNight(t)
	druid := in.Roster[0]
	v := encodeOn(t, in)
	night := playerOf(t, v, druid.Name)["night"].(map[string]any)
	if night["noRankCause"] != "form_unclear" || night["unrankedReason"] != "core part not measured: output" || night["rank"] != nil {
		t.Fatalf("all-unclear night: %v", night)
	}
	if len(playerOf(t, v, druid.Name)["partReasons"].([]any)) != 1 {
		t.Fatal("all-unclear night: want one partReasons entry")
	}
	if _, ok := playerOf(t, v, in.Roster[1].Name)["night"].(map[string]any)["noRankCause"]; ok {
		t.Fatal("noRankCause on the control")
	}

	noCause := func(what string, in result.Input) {
		t.Helper()
		in.IncludePartReasons = true
		file, err := result.Encode(in)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if bytes.Contains(file.Bytes, []byte(`"noRankCause"`)) {
			t.Fatalf("%s: noRankCause written", what)
		}
	}
	// One decided pull: ranked, output scored.
	noCause("one decided pull", mixedNight(t))
	// Another no-rank reason on the same scores.
	other := allUnclearNight(t)
	other.Scores[scoreIndex(t, other, druid.ID)].UnrankedReason = model.ReasonLowCoverage
	noCause("another no-rank reason", other)
	// A ranked night (the control's night is ranked; so is a cat night).
	ranked := partReasonsNight(t, druidConfig(t, ""), druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred)}
	}))
	if !ranked.Scores[scoreIndex(t, ranked, druid.ID)].Rank.Present {
		t.Fatal("fixture: the cat night is not ranked")
	}
	noCause("ranked night", ranked)
	// Bear-tank control (TestDruidForm_AllUnclearBearTankStillRanks shape): his
	// output is N/A, so the pull has an entry, but the tank ranks.
	f := druidFight("DRUID.feral", unclearPull)
	tank := fixture("tank", "tank")
	tank.EncounterID, tank.Specs = f.EncounterID, map[string]string{tank.Players[0].ID: "DRUID.feral", tank.Players[1].ID: "WARRIOR.protection"}
	tank.Events = append(tank.Events, unclearPull(tank.Players[0], tank.StartMs, tank.DurationMs.V)...)
	tanks := partReasonsNight(t, druidConfig(t, ""), tank)
	noCause("bear-tank control", tanks)
	if p := playerOf(t, encodeOn(t, tanks), tank.Players[0].Name); p["partReasons"] == nil || p["night"].(map[string]any)["rank"] == nil {
		t.Fatalf("bear-tank control: want an entry and a rank, got %v", p)
	}
	// A dungeon run has no night rank: no cause in its run total.
	dungeon := allUnclearNight(t)
	dungeon.Kind = model.RunDungeon
	noCause("dungeon run", dungeon)
	// A writer without coverage detail writes no unrankedReason, so no cause.
	detailOff := allUnclearNight(t)
	detailOff.IncludeCoverageDetail = false
	noCause("coverage detail off", detailOff)
}

// S6 source: the Go-written synthetic fixture the site parity test reads
// (go-night-part-reasons-v1.json), the r3 all-unclear night with the gate on.
// It carries both keys. Pinned here; RELAX_WRITE_PART_REASONS_GOLDEN=1
// rewrites it.
func TestPartReasons_GateOnFixture(t *testing.T) {
	in := allUnclearNight(t)
	in.IncludePartReasons = true
	file, err := result.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "go-night-part-reasons-v1.json")
	if os.Getenv("RELAX_WRITE_PART_REASONS_GOLDEN") == "1" {
		if err := os.WriteFile(path, file.Bytes, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file.Bytes, want) {
		t.Fatal("gate-on fixture moved")
	}
	for _, key := range []string{`"partReasons":[{`, `"noRankCause":"form_unclear"`} {
		if !bytes.Contains(want, []byte(key)) {
			t.Fatalf("fixture lacks %s", key)
		}
	}
}
