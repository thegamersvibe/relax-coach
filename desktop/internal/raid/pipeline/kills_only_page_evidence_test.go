package pipeline

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"cmp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// killsOnlyPagesLog is an invented Hyjal night with three Bandalar (3337)
// pulls: a kill, a wipe and a pull whose END carries no outcome. In every pull
// SampleS takes one Wild Slash he survives, then dies to a second one, so each
// pull carries its own death and its own avoidable hits.
func killsOnlyPagesLog(t *testing.T) []byte {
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
	spell := func(ms int64, src, dst model.Actor, id int64, name string, info model.Actor, hp, max, amount, overkill int64) {
		f := append(append(pair(src, dst), fixture.Number(id), fixture.Text(name), "0x1"), adv(info, hp, max)...)
		line(ms, "SPELL_DAMAGE", append(append(f, nums(amount, amount, overkill, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
	}
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(pair(src, dst), adv(src, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(amount, amount, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
	}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")
	guardian := model.Actor{ID: "Creature-0-0-0-0-700031-00000001", Name: "Practice Summit Guardian", Flags: 0xa48}
	for i, outcome := range []fixture.Field{"1", "0", "nil"} {
		at := int64(1000 + i*100000)
		line(at, "ENCOUNTER_START", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", "2981")
		cast(at+500, hyjalTank, 20569)
		for _, p := range []model.Actor{hyjalSlash, hyjalDps, hyjalWater} {
			cast(at+600, p, 75)
		}
		for ms := at + 1000; ms <= at+58000; ms += 2000 {
			swing(ms, guardian, hyjalTank, 100)
			swing(ms+10, hyjalTank, guardian, 50)
			for _, p := range []model.Actor{hyjalSlash, hyjalDps, hyjalWater} {
				if p == hyjalSlash && ms > at+40000 {
					continue
				}
				spell(ms+20, p, guardian, 900401, "Invented Shot", guardian, 500000, 1000000, 200, -1)
			}
		}
		spell(at+10500, guardian, hyjalSlash, hyjalWildSlash, "Wild Slash", hyjalSlash, 7000, 10000, 3000, -1)
		spell(at+39500, guardian, hyjalSlash, hyjalWildSlash, "Wild Slash", hyjalSlash, 0, 10000, 12000, 2000)
		line(at+39510, "UNIT_DIED", append(pair(model.Actor{}, hyjalSlash), "0")...)
		line(at+60000, "ENCOUNTER_END", "3337", fixture.Text("Practice Summit Guardian"), "242", "20", outcome, "59000")
	}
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

// sampleSRow is SampleS's page row (Why and Next).
func sampleSRow(t *testing.T, c cfg.Config, raw []byte) PlayerView {
	t.Helper()
	pages, err := ReadPages(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	var rows []PlayerView
	for _, p := range pages {
		for _, v := range append(append(append([]PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...) {
			if v.Name == hyjalSlash.Name {
				rows = append(rows, v)
			}
		}
	}
	if len(rows) != 1 {
		t.Fatalf("SampleS rows on the pages: %d, want 1", len(rows))
	}
	return rows[0]
}

// F1 (review r2): Kills only through the page builder, past the player
// evidence hook (page.go, mineSkips := playerEvidenceSkips(...)). With a
// kill, a wipe and an unknown-outcome pull, each with its own death and its
// own avoidable hits, the player's page counts only the kill's: the Kills-only
// line names the uncounted pull and the avoidable fix names the kill's 2 hits,
// where every pull counted names 6.
func TestKillsOnlyPageShowsOnlyTheKillsEvidence(t *testing.T) {
	raw := killsOnlyPagesLog(t)
	all := testConfig(t)
	all.Scoring.Night.ProgressRule = "off"
	ko := all
	ko.Scoring.Night.KillsOnly = true
	ko.Scoring.Night.TrashShare, ko.Scoring.Night.WipeWeight, ko.Scoring.Night.FarmWipeWeight = 0, 0, 0

	every := sampleSRow(t, all, raw)
	if !slices.Contains(every.Next, "Move out of Wild Slash: 6 hits (a cause of the −15.8 points on Mechanics)") {
		t.Fatalf("fixture: every pull counted should name 6 hits, got %q", every.Next)
	}
	kills := sampleSRow(t, ko, raw)
	want := "Kills only (officer rule): 1 boss kill counted; wipes and trash are not in this score. 1 boss pull with an unknown outcome was not counted."
	if !slices.Contains(kills.Why, want) {
		t.Fatalf("Kills only Why %q, want %q", kills.Why, want)
	}
	for _, l := range append(append([]string{}, kills.Why...), kills.Next...) {
		if strings.Contains(l, "Wild Slash") && !strings.Contains(l, "Wild Slash: 2 hits") || strings.Contains(l, "Wipes:") {
			t.Fatalf("a wipe's or unknown pull's evidence on the Kills-only page: %q", l)
		}
	}
	if !slices.ContainsFunc(kills.Next, func(l string) bool { return strings.HasPrefix(l, "Move out of Wild Slash: 2 hits") }) {
		t.Fatalf("Kills only: want the kill's 2 hits, got next %q", kills.Next)
	}
}
