package score_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

type shareCell struct {
	metric, class, profile string
	median, p90            float64
	entries                int64
	pooled                 bool
}

// Made-up shares. The rogue's top tenth is under his middle + 0.05.
var shareCells = []shareCell{
	{"activity", "WARRIOR", "WARRIOR.fury", 0.6, 0.7, 15, false},
	{"activity", "WARRIOR", "WARRIOR.protection", 0.6, 0.7, 15, false},
	{"activity", "ROGUE", "ROGUE.combat", 0.8, 0.82, 40, false},
	{"activity", "MAGE", "MAGE.fire", 0.8, 0.9, 40, true},
	{"activity", "MAGE", "MAGE.frost", 0.8, 0.9, 14, false},
	{"activity", "DRUID", "DRUID.bear", 0.5, 0.6, 30, false},
	{"activity", "DRUID", "DRUID.feral", 0.9, 0.96, 30, false},
	{"activity", "PRIEST", "PRIEST.holy", 0.9, 0.96, 30, false},
	{"activity_need", "PRIEST", "PRIEST.holy", 0.5, 0.6, 30, false},
	{"activity", "WARLOCK", "WARLOCK.destruction", 0.96, 0.99, 30, false},
	{"activity", "PRIEST", "PRIEST.shadow", 1, 1, 20, false},
}

// shareConfig is the shipped rules with the synthetic Warcraft Logs file,
// with or without the share cells.
func shareConfig(t *testing.T, cells []shareCell) cfg.Config {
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
	wclAttribution(v)
	for _, c := range cells {
		cell := map[string]any{"bossId": 42, "metric": c.metric, "class": c.class, "spec": c.profile, "profile": c.profile, "median": c.median, "p75": c.median, "p90": c.p90, "entries": c.entries}
		if c.pooled {
			cell["pooled"] = true
		}
		v["cells"] = append(v["cells"].([]any), cell)
	}
	if raw, err = json.Marshal(v); err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: raw}
	c, err := loadRules(t, files, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

type shareRow struct {
	role, spec string
	ms         int64 // active time of a 60 s pull, from 12 s up
}

// shareFight is a one-minute boss pull; each player casts without a gap from
// the pull on until his active time is spent.
func shareFight(kill bool, rows ...shareRow) model.Fight {
	roles := make([]string, len(rows))
	for i, r := range rows {
		roles[i] = r.role
	}
	f := fixture(roles...)
	f.EncounterID, f.Specs = 3062, map[string]string{}
	if !kill {
		f.Success = model.Some(0)
	}
	for i, r := range rows {
		p := f.Players[i]
		f.Specs[p.ID] = r.spec
		for at := int64(0); at+1500 < r.ms; at += 1000 {
			f.Events = append(f.Events, castBy(100000+at, p, 0))
		}
		f.Events = append(f.Events, castBy(100000+r.ms-1500, p, 0))
	}
	return f
}

func shareNight(kind model.RunKind, f model.Fight, c cfg.Config) []model.NightScore {
	n := score.NewNight(kind, []model.Fight{f}, nil, c)
	n.IncludeWarcraftLogsBaseline(true)
	n.Fight(f, nil)
	return n.Result()
}

func shareParts(t *testing.T, f model.Fight, c cfg.Config) []model.Part {
	t.Helper()
	ns := shareNight(model.RunRaid, f, c)
	out := make([]model.Part, len(f.Players))
	for i, p := range f.Players {
		out[i] = part(t, playerScore(t, ns, p), "activity")
	}
	return out
}

// wantSpec checks a part judged against the public middle: its points, the
// share it was compared with, the share worth 100, and a label the site reads.
func wantSpec(t *testing.T, p model.Part, tenths, num, den, top, entries int64) {
	t.Helper()
	n := p.Evidence.Counts
	if p.Tenths != model.Some(tenths) || p.Baseline != "role" || p.BaselineEntries.Present {
		t.Fatalf("want %d tenths, label role, no entries: %+v", tenths, p)
	}
	if n["baseline_active_num"] != num || n["baseline_active_den"] != den || n["spec_active_top_ppm"] != top || n["spec_active_entries"] != entries {
		t.Fatalf("want %d/%d, top %d, entries %d: %v", num, den, top, entries, n)
	}
}

// wantToday checks a part is exactly what the file without share cells gives.
func wantToday(t *testing.T, got, today model.Part) {
	t.Helper()
	if !reflect.DeepEqual(got, today) {
		t.Fatalf("not today's rule:\n got %+v\nwant %+v", got, today)
	}
}

// A kill: his share against the middle player of his spec on this boss.
func TestSpecActivityKillPoints(t *testing.T) {
	c := shareConfig(t, shareCells)
	for name, tc := range map[string]struct {
		spec                               string
		ms, tenths, num, den, top, entries int64
	}{
		"half_the_middle":  {"WARRIOR.fury", 18000, 0, 3, 5, 700000, 15},
		"below":            {"WARRIOR.fury", 27000, 350, 3, 5, 700000, 15},
		"middle":           {"WARRIOR.fury", 36000, 700, 3, 5, 700000, 15},
		"above":            {"WARRIOR.fury", 39000, 850, 3, 5, 700000, 15},
		"top":              {"WARRIOR.fury", 42000, 1000, 3, 5, 700000, 15},
		"above_the_top":    {"WARRIOR.fury", 48000, 1000, 3, 5, 700000, 15},
		"floor_on_the_top": {"ROGUE.combat", 49500, 850, 4, 5, 850000, 40},
		// Middle 0.96: middle + 0.05 would be more than the whole pull.
		"busy_spec":             {"WARLOCK.destruction", 58800, 850, 24, 25, 1000000, 30},
		"active_the_whole_pull": {"WARLOCK.destruction", 60000, 1000, 24, 25, 1000000, 30},
		"middle_never_stops":    {"PRIEST.shadow", 60000, 1000, 1, 1, 1000000, 20},
		"below_one_never_stops": {"PRIEST.shadow", 59400, 686, 1, 1, 1000000, 20},
	} {
		t.Run(name, func(t *testing.T) {
			p := shareParts(t, shareFight(true, shareRow{"dps", tc.spec, tc.ms}, shareRow{"dps", "", 30000}), c)[0]
			wantSpec(t, p, tc.tenths, tc.num, tc.den, tc.top, tc.entries)
			if _, ok := p.Evidence.Counts["baseline_players"]; ok || p.Provisional {
				t.Fatalf("nobody of our raid was used: %+v", p)
			}
			if _, ok := p.Evidence.Counts["spec_active_pooled"]; ok {
				t.Fatalf("not a pooled number: %v", p.Evidence.Counts)
			}
		})
	}
	pooled := shareParts(t, shareFight(true, shareRow{"dps", "MAGE.fire", 48000}), c)[0]
	wantSpec(t, pooled, 700, 4, 5, 900000, 40)
	if pooled.Evidence.Counts["spec_active_pooled"] != 1 {
		t.Fatalf("pooled not marked: %v", pooled.Evidence.Counts)
	}
}

// No number for the spec, a thin one, an unknown outcome or the reader switch
// off: today's score, also next to a player judged the new way.
func TestSpecActivityFallsBackToToday(t *testing.T) {
	c, plain := shareConfig(t, shareCells), shareConfig(t, nil)
	for _, spec := range []string{"", "ROGUE.subtlety", "MAGE.frost"} {
		f := shareFight(true, shareRow{"dps", spec, 30000}, shareRow{"dps", "WARRIOR.fury", 36000}, shareRow{"dps", "ROGUE.combat", 48000})
		got, today := shareParts(t, f, c), shareParts(t, f, plain)
		wantToday(t, got[0], today[0])
		if got[1].Tenths != model.Some(700) || got[2].Tenths != model.Some(700) {
			t.Fatalf("%q: neighbours %+v", spec, got[1:])
		}
	}
	f := shareFight(true, shareRow{"dps", "WARRIOR.fury", 30000}, shareRow{"dps", "ROGUE.combat", 48000})
	f.Success = model.Opt{}
	for i, p := range shareParts(t, f, c) {
		wantToday(t, p, shareParts(t, f, plain)[i])
	}
	f.Success = model.Some(1)
	if !reflect.DeepEqual(scoreWithWarcraftLogs(f, c, false), scoreWithWarcraftLogs(f, plain, false)) {
		t.Fatal("share cells applied with the reader switch off")
	}
	f.EncounterID = 3063 // two source bosses, never calibrated
	if !reflect.DeepEqual(shareNight(model.RunRaid, f, c), shareNight(model.RunRaid, f, plain)) {
		t.Fatal("share cells applied on an excluded encounter")
	}
}

// Tanks: a feral druid tanking is a bear by role, without any form line; a
// lone tank has a score on a kill and still none on a wipe.
func TestSpecActivityTanks(t *testing.T) {
	c := shareConfig(t, shareCells)
	bear := shareRow{"tank", "DRUID.feral", 30000}
	lone := shareParts(t, shareFight(true, bear), c)[0]
	wantSpec(t, lone, 700, 1, 2, 600000, 30)
	if _, ok := lone.Evidence.Counts[score.NoRolePeer]; ok {
		t.Fatalf("a scored part says nobody to compare with: %v", lone.Evidence.Counts)
	}
	wipe := shareParts(t, shareFight(false, bear), c)[0]
	if wipe.Tenths.Present || wipe.Evidence.Counts[score.NoRolePeer] != 1 {
		t.Fatalf("lone tank on a wipe: %+v", wipe)
	}
	cat := shareParts(t, shareFight(true, shareRow{"dps", "DRUID.feral", 54000}), c)[0]
	wantSpec(t, cat, 700, 9, 10, 960000, 30)
	pair := shareParts(t, shareFight(false, bear, shareRow{"tank", "WARRIOR.protection", 36000}), c)
	wantSpec(t, pair[0], 700, 1, 2, 600000, 30)
}

// A wipe: the pull's own level is taken out first. Shares over their middles
// are 0.8, 0.75 and 0.9, so the level is 0.8.
func TestSpecActivityWipe(t *testing.T) {
	c, plain := shareConfig(t, shareCells), shareConfig(t, nil)
	warrior, rogue, mage := shareRow{"dps", "WARRIOR.fury", 28800}, shareRow{"dps", "ROGUE.combat", 36000}, shareRow{"dps", "MAGE.fire", 43200}
	three := shareParts(t, shareFight(false, warrior, rogue, mage), c)
	wantSpec(t, three[0], 700, 12, 25, 560000, 15)
	wantSpec(t, three[1], 613, 16, 25, 680000, 40)
	wantSpec(t, three[2], 1000, 16, 25, 720000, 40)
	for _, p := range three {
		if p.Provisional || p.Evidence.Counts["baseline_players"] != 3 {
			t.Fatalf("three to compare with: %+v", p)
		}
	}
	// Two: the level is 0.775, and the score is provisional.
	two := shareParts(t, shareFight(false, warrior, rogue), c)
	wantSpec(t, two[1], 655, 31, 50, 658750, 40)
	if !two[0].Provisional || two[0].Evidence.Counts["baseline_players"] != 2 {
		t.Fatalf("two to compare with: %+v", two[0])
	}
	// One with a number is too few: both keep today's rule.
	f := shareFight(false, warrior, shareRow{"dps", "", 36000})
	one, today := shareParts(t, f, c), shareParts(t, f, plain)
	wantToday(t, one[0], today[0])
	wantToday(t, one[1], today[1])
	// A player without a number keeps today's rule and does not move the level.
	f = shareFight(false, warrior, rogue, shareRow{"dps", "", 15000})
	mixed := shareParts(t, f, c)
	wantToday(t, mixed[2], shareParts(t, f, plain)[2])
	wantSpec(t, mixed[1], 655, 31, 50, 658750, 40)
	// Another role is nobody's peer.
	other := shareParts(t, shareFight(false, warrior, rogue, shareRow{"tank", "WARRIOR.protection", 43200}), c)
	wantSpec(t, other[1], 655, 31, 50, 658750, 40)
	// Nobody active: no level to take out, and no division by zero.
	f = shareFight(false, warrior, rogue)
	for i := range f.Events {
		if f.Events[i].Kind == model.CastSuccess {
			f.Events[i].Kind = model.CastStart
		}
	}
	for i, p := range shareParts(t, f, c) {
		wantToday(t, p, shareParts(t, f, plain)[i])
	}
}

// An off-tank keeps having no activity and is nobody's peer.
func TestSpecActivityOffTank(t *testing.T) {
	c := shareConfig(t, shareCells)
	for _, kill := range []bool{true, false} {
		f := shareFight(kill, shareRow{"dps", "WARRIOR.fury", 28800}, shareRow{"dps", "ROGUE.combat", 36000}, shareRow{"dps", "MAGE.fire", 43200})
		markOffTank(t, &f, f.Players[2].ID)
		got := shareParts(t, f, c)
		if got[2].Tenths.Present || !got[2].NotBuilt {
			t.Fatalf("off-tank: %+v", got[2])
		}
		if !kill {
			wantSpec(t, got[1], 655, 31, 50, 658750, 40)
		}
	}
}

// A healer's need-aware share goes with activity_need; with the switch off
// the whole-pull share goes with activity.
func TestSpecActivityHealer(t *testing.T) {
	c, plain := shareConfig(t, shareCells), shareConfig(t, nil)
	heal := func(needEnd int64) model.Fight {
		f := shareFight(true, shareRow{"healer", "PRIEST.holy", 26000}, shareRow{"healer", "", 40000}, shareRow{"dps", "", 30000})
		f.Classes = map[string]string{f.Players[0].ID: "PRIEST", f.Players[1].ID: "PRIEST", f.Players[2].ID: "WARRIOR"}
		f.Events = append(f.Events, hurt(101000, f, f.Players[2], 5000))
		if needEnd > 0 {
			e := hurt(needEnd, f, f.Players[2], 10000)
			f.Events = append(f.Events, e)
		}
		return f
	}
	// Need from 101 s to 151 s, active in it to 126 s: half, his middle.
	need := shareParts(t, heal(151000), c)
	if n := need[0].Evidence.Counts; n["need_ms"] != 50000 || n["need_active_ms"] != 25000 {
		t.Fatalf("fixture: %v", n)
	}
	wantSpec(t, need[0], 700, 1, 2, 600000, 30)
	wantToday(t, need[1], shareParts(t, heal(151000), plain)[1])
	off := c
	off.Scoring.Healer.ManaOff = []string{"capacity"}
	whole := shareParts(t, heal(151000), off)[0]
	if n := whole.Evidence.Counts; n["need_ms"] != 0 || n["baseline_active_num"] != 9 || n["baseline_active_den"] != 10 || n["spec_active_top_ppm"] != 960000 {
		t.Fatalf("whole share: %+v", whole)
	}
	// Under 45 s of need the part is left out, as today.
	short, today := shareParts(t, heal(130000), c)[0], shareParts(t, heal(130000), plain)[0]
	if short.Tenths.Present || short.Evidence.Counts["need_short"] != 1 {
		t.Fatalf("29 s of need: %+v", short)
	}
	wantToday(t, short, today)
}

// Trash and dungeons keep today's rule, byte for byte.
func TestSpecActivityRaidBossesOnly(t *testing.T) {
	c, plain := shareConfig(t, shareCells), shareConfig(t, nil)
	rows := []shareRow{{"dps", "WARRIOR.fury", 28800}, {"dps", "ROGUE.combat", 36000}, {"dps", "MAGE.fire", 43200}}
	for _, kill := range []bool{true, false} {
		f := shareFight(kill, rows...)
		if !reflect.DeepEqual(shareNight(model.RunDungeon, f, c), shareNight(model.RunDungeon, f, plain)) {
			t.Fatalf("a dungeon moved (kill %v)", kill)
		}
		// A raid night with this pull and a trash pull: only the boss row moves.
		trash := shareFight(true, rows...)
		trash.ID, trash.Boss, trash.Success = "trash", false, model.Opt{}
		fights := []model.Fight{f, trash}
		row := func(c cfg.Config) model.FightScore {
			n := score.NewNight(model.RunRaid, fights, nil, c)
			n.IncludeWarcraftLogsBaseline(true)
			n.Fight(f, nil)
			n.Fight(trash, nil)
			fs := playerScore(t, n.Result(), f.Players[1]).Fights
			if len(fs) != 2 || fs[1].FightID != "trash" {
				t.Fatalf("fixture: %+v", fs)
			}
			return fs[1]
		}
		if got, want := row(c), row(plain); !reflect.DeepEqual(got, want) {
			t.Fatalf("trash moved: %+v want %+v", got, want)
		}
	}
}

// Evidence numbers stay whole numbers the site can read, whatever the cells'
// decimals multiply to; the score itself stays exact.
func TestSpecActivityEvidenceStaysSafe(t *testing.T) {
	t.Parallel()
	cells := []shareCell{
		{"activity", "WARRIOR", "WARRIOR.fury", 0.61234567890123, 0.7123456789012345, 15, false},
		{"activity", "ROGUE", "ROGUE.combat", 0.81234567890123, 0.9123456789012345, 15, false},
		{"activity", "MAGE", "MAGE.fire", 1e-300, 0.5, 15, false},
	}
	c := shareConfig(t, cells)
	const limit = int64(1)<<53 - 1
	for name, rows := range map[string][]shareRow{
		"long_decimals": {{"dps", "WARRIOR.fury", 28801}, {"dps", "ROGUE.combat", 36007}},
		"tiny_middle":   {{"dps", "WARRIOR.fury", 28801}, {"dps", "MAGE.fire", 36007}},
	} {
		for _, kill := range []bool{true, false} {
			for i, p := range shareParts(t, shareFight(kill, rows...), c) {
				n := p.Evidence.Counts
				if !p.Tenths.Present || n["spec_active_entries"] != 15 {
					t.Fatalf("%s kill %v row %d: %+v", name, kill, i, p)
				}
				for _, k := range []string{"baseline_active_num", "baseline_active_den", "spec_active_top_ppm"} {
					if n[k] < 1 || n[k] > limit {
						t.Errorf("%s kill %v row %d: %s = %d", name, kill, i, k, n[k])
					}
				}
			}
		}
	}
	p := shareParts(t, shareFight(true, shareRow{"dps", "WARRIOR.fury", 28801}), c)[0].Evidence.Counts
	if got := float64(p["baseline_active_num"]) / float64(p["baseline_active_den"]); got < 0.612345 || got > 0.612346 {
		t.Fatalf("compared share %v", got)
	}
}

// Rules without activity_by_spec keep the 1.10.7 comparison, whatever the
// numbers file holds: a new worker over an older rules folder.
func TestSpecActivityNeedsTheRulesField(t *testing.T) {
	c, plain := shareConfig(t, shareCells), shareConfig(t, nil)
	if !c.Scoring.ActivityBySpec {
		t.Fatal("the shipped rules ask for the comparison by spec")
	}
	c.Scoring.ActivityBySpec = false
	for _, kill := range []bool{true, false} {
		f := shareFight(kill, shareRow{"dps", "WARRIOR.fury", 40000}, shareRow{"dps", "ROGUE.combat", 50000}, shareRow{"dps", "MAGE.fire", 30000}, shareRow{"healer", "PRIEST.holy", 26000})
		f.Events = append(f.Events, hurt(101000, f, f.Players[0], 5000))
		got, today := shareNight(model.RunRaid, f, c), shareNight(model.RunRaid, f, plain)
		if !reflect.DeepEqual(got, today) {
			t.Fatalf("kill=%v: %+v, want %+v", kill, got, today)
		}
	}
}
