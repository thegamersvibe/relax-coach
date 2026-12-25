package raidworker

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func capsJSLen(s string) int { return len(utf16.Encode([]rune(s))) }

// capsWant is the site-cap trim, written out independently of the writer:
// drop empty lines, keep the first 8, cut a line over 240 UTF-16 units on a
// rune boundary to at most 239 units plus "…".
func capsWant(lines []string) []string {
	var out []string
	for _, l := range lines {
		if l == "" {
			continue
		}
		if len(out) == 8 {
			break
		}
		if capsJSLen(l) > 240 {
			var b strings.Builder
			n := 0
			for _, r := range l {
				w := len(utf16.Encode([]rune{r}))
				if n+w > 239 {
					break
				}
				b.WriteRune(r)
				n += w
			}
			l = b.String() + "…"
		}
		out = append(out, l)
	}
	return out
}

// capsNightLog is an invented Hyjal Summit night on one boss (Bandalar 3337):
// progress wipes of full and short length, a kill, then farm wipes of full
// and short length, everyone engaged in every pull. Since COMPILED D22 the
// night card cuts the Wipes line before its weights, so the pressure on the cap
// comes from the encounter name instead: with capsBossName whole, the dps
// cards' pull example would pass 240 UTF-16 units. Since scoring 1.12.0 the
// card shortens the name, so the live line fits already.
// capsBossName is an invented 206-character encounter name.
var capsBossName = "Practice Summit Guardian" + strings.Repeat(" and Its Echo", 14)

func capsNightLog(t *testing.T, progress, farm int) []byte {
	t.Helper()
	type row struct {
		ms     int64
		name   string
		fields []fixture.Field
	}
	var rows []row
	line := func(ms int64, name string, f ...fixture.Field) { rows = append(rows, row{ms, name, f}) }
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	adv := func(unit model.Actor, hp, max int64) []fixture.Field {
		return fixture.Advanced(model.Event{InfoUnit: unit.ID, HP: model.Some(hp), HPMax: model.Some(max)})
	}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	swing := func(ms int64, src, dst model.Actor, amount int64) {
		f := append(pair(src, dst), adv(src, 900000, 1000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(amount, amount, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
	}
	shot := func(ms int64, src, dst model.Actor) {
		f := append(append(pair(src, dst), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(dst, 500000, 1000000)...)
		line(ms, "SPELL_DAMAGE", append(append(f, nums(200, 200, -1, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
	}
	cast := func(ms int64, src model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(id), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Summit"), "242")
	at, pull := int64(1000), 0
	encounter := func(lengthMs int64, kill bool) {
		pull++
		boss := model.Actor{ID: fmt.Sprintf("Creature-0-0-0-0-700031-%08X", pull), Name: capsBossName, Flags: 0xa48}
		line(at, "ENCOUNTER_START", "3337", fixture.Text(capsBossName), "242", "20", "2981")
		cast(at+500, explainTank, 20569)
		for _, p := range []model.Actor{explainS, explainD, explainW} {
			cast(at+600, p, 75)
		}
		for ms := at + 1000; ms < at+lengthMs-500; ms += 2000 {
			swing(ms, boss, explainTank, 100)
			swing(ms+10, explainTank, boss, 50)
			for _, p := range []model.Actor{explainS, explainD, explainW} {
				shot(ms+20, p, boss)
			}
		}
		line(at+lengthMs, "ENCOUNTER_END", "3337", fixture.Text(capsBossName), "242", "20", fixture.Field(map[bool]string{true: "1", false: "0"}[kill]), fixture.Number(lengthMs))
		at += lengthMs + 30000
	}
	for range progress {
		encounter(50000, false)
		encounter(20000, false)
	}
	encounter(50000, true)
	for range farm {
		encounter(50000, false)
		encounter(20000, false)
	}
	line(at+60000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Compare(a.ms, b.ms) })
	var b bytes.Buffer
	start := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	for _, r := range rows {
		if err := fixture.Write(&b, start.Add(time.Duration(r.ms)*time.Millisecond), 0, r.name, r.fields...); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

// Both producers (the app page builder and the worker) write the same capped
// night: every stored line fits the site's caps, the stored lines are the
// live page's lines trimmed exactly as the site requires, and app and worker
// bytes are equal (explainNight).
func TestNightExplainWriterCapsAppAndWorker(t *testing.T) {
	page, stored := explainNight(t, capsNightLog(t, 1, 12))
	shortened := 0
	for _, row := range explainRows(page) {
		for _, l := range append(slices.Clone(row.Why), row.Next...) {
			if capsJSLen(l) > 240 {
				t.Errorf("row %d: live line of %d UTF-16 units, its end would be cut", row.Key, capsJSLen(l))
			}
			if strings.Contains(l, capsBossName[:24]) && strings.Contains(l, "… (") && !strings.Contains(l, capsBossName) {
				shortened++
			}
		}
		want := struct{ why, next []string }{capsWant(row.Why), capsWant(row.Next)}
		e := stored[row.Name]
		if len(want.why)+len(want.next) == 0 {
			if e != nil {
				t.Errorf("row %d: explain stored with no line to keep", row.Key)
			}
			continue
		}
		if e == nil {
			t.Errorf("row %d: explain missing from the night file", row.Key)
			continue
		}
		if !slices.Equal(e.Why, want.why) || !slices.Equal(e.Next, want.next) {
			t.Errorf("row %d: stored lines are not the live lines trimmed to the site caps", row.Key)
		}
		for _, lines := range [][]string{e.Why, e.Next} {
			if len(lines) > 8 {
				t.Errorf("row %d: %d lines in one array, the site accepts 8", row.Key, len(lines))
			}
			for _, l := range lines {
				if n := capsJSLen(l); n < 1 || n > 240 {
					t.Errorf("row %d: stored line of %d UTF-16 units, the site accepts 1..240", row.Key, n)
				}
			}
		}
	}
	if shortened == 0 {
		t.Fatal("fixture lost coverage: no live line had to shorten the boss name")
	}
}
