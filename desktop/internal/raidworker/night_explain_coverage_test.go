package raidworker

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// Spell ids of the Hyjal Summit rules (rules/raid/encounters-enabled.json).
const (
	explainWildSlash    = 1250494 // Bandalar 3337, avoidable for dps and healers
	explainBoilingWater = 1328846 // Gharalis 3345, avoidable for every role
)

var (
	explainTank = model.Actor{ID: "Player-999-FA0C0001", Name: "SampleT-TestRealm", Flags: 0x511}
	explainS    = model.Actor{ID: "Player-999-FA0C0002", Name: "SampleS-TestRealm", Flags: 0x512}
	explainD    = model.Actor{ID: "Player-999-FA0C0003", Name: "SampleD-TestRealm", Flags: 0x512}
	explainW    = model.Actor{ID: "Player-999-FA0C0004", Name: "SampleW-TestRealm", Flags: 0x512}
	explainLate = model.Actor{ID: "Player-999-FA0C0005", Name: "SampleL-TestRealm", Flags: 0x512}
)

// explainNightLog is an invented Hyjal Summit night (instance 2981): a
// Bandalar 3337 kill where Wild Slash kills a dps, an optional Bandalar wipe
// only the tank acts in (so the night drops it as not engaged) where Wild
// Slash hits and kills SampleW, and a Gharalis 3345 kill where SampleW dies to
// his own Boiling Water and SampleL, who joins for this pull only, takes
// Boiling Water ticks.
func explainNightLog(t *testing.T, droppedWipe bool) []byte {
	t.Helper()
	type row struct {
		ms     int64
		name   string
		fields []fixture.Field
	}
	var rows []row
	line := func(ms int64, name string, f ...fixture.Field) { rows = append(rows, row{ms, name, f}) }
	adv := func(unit model.Actor, hp, max int64) []fixture.Field {
		return fixture.Advanced(model.Event{InfoUnit: unit.ID, HP: model.Some(hp), HPMax: model.Some(max)})
	}
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	spell := func(ms int64, event string, src, dst model.Actor, id int64, name string, info model.Actor, max, amount, overkill int64) {
		f := append(append(pair(src, dst), fixture.Number(id), fixture.Text(name), "0x1"), adv(info, max/2, max)...)
		line(ms, event, append(append(f, nums(amount, amount, overkill, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
	}
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(pair(src, dst), adv(src, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(amount, amount, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
	}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	died := func(ms int64, p model.Actor) {
		line(ms, "UNIT_DIED", append(pair(model.Actor{}, p), "0")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")

	guardian := model.Actor{ID: "Creature-0-0-0-0-700031-00000001", Name: "Practice Summit Guardian", Flags: 0xa48}
	line(1000, "ENCOUNTER_START", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "2981")
	cast(1500, explainTank, 20569)
	for _, p := range []model.Actor{explainS, explainD, explainW} {
		cast(1600, p, 75)
	}
	for ms := int64(2000); ms <= 38000; ms += 2000 {
		swing(ms, guardian, explainTank, 100)
		swing(ms+10, explainTank, guardian, 50)
		for _, p := range []model.Actor{explainS, explainD, explainW} {
			if p == explainS && ms > 20000 {
				continue
			}
			spell(ms+20, "SPELL_DAMAGE", p, guardian, 900401, "Invented Shot", guardian, 1000000, 200, -1)
		}
	}
	spell(20500, "SPELL_DAMAGE", guardian, explainS, explainWildSlash, "Wild Slash", explainS, 10000, 12000, 2000)
	died(20510, explainS)
	for ms := int64(40000); ms <= 58000; ms += 2000 {
		spell(ms, "SPELL_DAMAGE", explainD, guardian, 900401, "Invented Shot", guardian, 1000000, 200, -1)
	}
	line(61000, "ENCOUNTER_END", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "1", "60000")

	if droppedWipe {
		// Only the tank acts: 1 of 4 present players engaged, so the night
		// drops this wipe. The others are present as targets only.
		again := model.Actor{ID: "Creature-0-0-0-0-700031-00000009", Name: "Practice Summit Guardian", Flags: 0xa48}
		line(100000, "ENCOUNTER_START", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "2981")
		cast(100500, explainTank, 20569)
		for ms := int64(101000); ms <= 139000; ms += 2000 {
			swing(ms, again, explainTank, 100)
			swing(ms+10, explainTank, again, 50)
			swing(ms+20, again, explainD, 80)
			swing(ms+30, again, explainS, 80)
		}
		spell(120500, "SPELL_DAMAGE", again, explainW, explainWildSlash, "Wild Slash", explainW, 10000, 12000, 2000)
		died(120510, explainW)
		line(141000, "ENCOUNTER_END", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "0", "40000")
	}

	vehicle := model.Actor{ID: "Vehicle-0-0-0-0-250075-00000002", Name: "Gharalis the Abyssal", Flags: 0xa48}
	kathris := model.Actor{ID: "Creature-0-0-0-0-254472-00000003", Name: "Kathris", Flags: 0xa48}
	line(200000, "ENCOUNTER_START", "3345", fixture.Text("Gharalis the Abyssal"), "242", "20", "2981")
	for ms := int64(201000); ms <= 258000; ms += 3000 {
		cast(ms, explainD, 75)
		cast(ms+1, explainW, 75)
		cast(ms+2, explainLate, 75)
	}
	for i := int64(0); i < 10; i++ {
		ms := 202000 + i*5000
		spell(ms, "SPELL_DAMAGE", explainD, vehicle, 900401, "Invented Shot", vehicle, 1000000, 500, -1)
		spell(ms+100, "SPELL_DAMAGE", explainD, kathris, 900401, "Invented Shot", kathris, 2000000, 100, -1)
		spell(ms+200, "SPELL_DAMAGE", explainLate, vehicle, 900401, "Invented Shot", vehicle, 1000000, 400, -1)
	}
	for ms := int64(201000); ms <= 258000; ms += 2000 {
		swing(ms, vehicle, explainTank, 100)
		swing(ms+10, explainTank, vehicle, 50)
	}
	for i := int64(0); i < 4; i++ {
		spell(245000+i*1000, "SPELL_PERIODIC_DAMAGE", explainTank, explainTank, explainBoilingWater, "Boiling Water", explainTank, 1000000, 150000, -1)
		spell(240000+i*1000, "SPELL_PERIODIC_DAMAGE", explainLate, explainLate, explainBoilingWater, "Boiling Water", explainLate, 10000, 1500, -1)
	}
	spell(230000, "SPELL_PERIODIC_DAMAGE", explainW, explainW, explainBoilingWater, "Boiling Water", explainW, 10000, 12000, 2000)
	died(230010, explainW)
	line(260000, "ENCOUNTER_END", "3345", fixture.Text("Gharalis the Abyssal"), "242", "20", "1", "60000")
	line(400000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Compare(a.ms, b.ms) })
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	for _, r := range rows {
		if err := fixture.Write(&b, at.Add(time.Duration(r.ms)*time.Millisecond), 0, r.name, r.fields...); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

type storedExplain struct {
	Why  []string `json:"why"`
	Next []string `json:"next"`
}

// explainNight reads one raid night through the app page builder and the
// worker, checks the worker wrote the same canonical bytes, and returns the
// page plus each player's stored explain object (nil when omitted).
func explainNight(t *testing.T, raw []byte) (pipeline.Page, map[string]*storedExplain) {
	t.Helper()
	c := rules(t)
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var page pipeline.Page
	found := 0
	for _, p := range pages {
		if len(p.NightFile.Bytes) > 0 {
			page = p
			found++
		}
	}
	if found != 1 {
		t.Fatalf("night files=%d, want 1", found)
	}
	var file struct {
		NightID string `json:"nightId"`
		Players map[string]struct {
			Explain *storedExplain `json:"explain"`
		} `json:"players"`
	}
	if err := json.Unmarshal(page.NightFile.Bytes, &file); err != nil {
		t.Fatal(err)
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil {
		t.Fatal(err)
	}
	same := 0
	for _, a := range runs {
		if a.NightID == file.NightID {
			same++
			if !bytes.Equal(a.Night.Bytes, page.NightFile.Bytes) {
				t.Error("worker night file differs from the app's")
			}
		}
	}
	if same != 1 {
		t.Fatalf("worker nights with the app's id=%d", same)
	}
	out := map[string]*storedExplain{}
	for name, p := range file.Players {
		out[name] = p.Explain
	}
	return page, out
}

func explainRows(p pipeline.Page) []pipeline.PlayerView {
	return append(append(append([]pipeline.PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...)
}

// Stored lines equal the live page's lines for every row, including a ranked
// row with Next-raid fixes and an unranked row, and a pull the night drops as
// not engaged contributes nothing: every stored explanation equals the one
// written for the same night with that pull removed from the log.
func TestNightExplainStoredNextUnrankedAndDroppedPull(t *testing.T) {
	page, stored := explainNight(t, explainNightLog(t, true))
	if len(page.NotEngaged) != 1 {
		t.Fatalf("dropped pulls=%d, want the not-engaged wipe", len(page.NotEngaged))
	}
	rankedNext, unrankedLines := 0, 0
	for _, row := range page.Ranked {
		rankedNext += len(row.Next)
	}
	for _, row := range append(append([]pipeline.PlayerView{}, page.Provisional...), page.Unscored...) {
		unrankedLines += len(row.Why) + len(row.Next)
	}
	if rankedNext == 0 || unrankedLines == 0 {
		t.Fatalf("fixture lost coverage: ranked Next lines=%d unranked lines=%d", rankedNext, unrankedLines)
	}
	for _, row := range explainRows(page) {
		e, ok := stored[row.Name]
		if !ok {
			t.Fatalf("player row missing from the night file")
		}
		if len(row.Why)+len(row.Next) == 0 {
			if e != nil {
				t.Errorf("row %d: empty explanation stored, want the field omitted", row.Key)
			}
			continue
		}
		if e == nil {
			t.Errorf("row %d: live EXPLAIN missing from the night file", row.Key)
			continue
		}
		if !slices.Equal(e.Why, row.Why) || !slices.Equal(e.Next, row.Next) {
			t.Errorf("row %d: stored lines differ from the live page", row.Key)
		}
	}
	for name, e := range stored {
		if e == nil {
			continue
		}
		for _, l := range append(slices.Clone(e.Why), e.Next...) {
			if strings.TrimSpace(l) == "" {
				t.Errorf("blank stored line for %s", name)
			}
		}
	}

	_, without := explainNight(t, explainNightLog(t, false))
	if len(without) != len(stored) {
		t.Fatalf("players with the dropped pull=%d, without=%d", len(stored), len(without))
	}
	for name, e := range stored {
		w, ok := without[name]
		if !ok {
			t.Fatal("player present only with the dropped pull")
		}
		if (e == nil) != (w == nil) || e != nil && (!slices.Equal(e.Why, w.Why) || !slices.Equal(e.Next, w.Next)) {
			t.Errorf("a dropped pull changed a stored explanation")
		}
	}
}
