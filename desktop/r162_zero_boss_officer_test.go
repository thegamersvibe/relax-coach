package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Astra's R11 review (B widened): a listed-raid boss pull reporting 0 with
// nobody acting, inside a dungeon zone run, must not be admitted as a raid
// fight. With R11 it made the officer comparison rank and judge a 5-player
// dungeon ("Dungeon run: no ranks" above four printed ranks). Both orders,
// both dungeon maps (329, and #162's 33 with an empty 409). Controls: a real
// raid boss still ranks (raid zone, and a genuinely raid-admitted 10-player
// fight in a dungeon run, which compare/e3_runkind_test.go permits); the
// unlisted-zone case and pure dungeons stay unranked. Synthetic data only.
func TestR162ZeroBossInDungeonNeverRanksTheComparison(t *testing.T) {
	for _, tc := range []struct {
		name   string
		zone   int64
		order  []int64
		ranked int // officer comparison ranked players
	}{
		{"zeroInDungeon", 329, []int64{2981, 329}, 0},
		{"zeroInDungeonFirst", 329, []int64{329, 2981}, 0},
		{"emptyMCInSFK", 33, []int64{409, 33}, 0},
		{"emptyMCInSFKreverse", 33, []int64{33, 409}, 0},
		{"zeroInUnlisted", 99, []int64{2981, 329}, 0},
		{"pureSFK", 33, []int64{33, 33}, 0},
		{"pureDungeon", 329, []int64{329, 329}, 0},
		{"raidZone", 99, []int64{99, 329}, 10},
		{"realRaidFightInDungeon", 329, []int64{99, 329}, 9},
		// -1 is ten players on trash: trash never supplies the raid label to
		// a dungeon boss (buiden's re-review of 0b3bcb3f, point 4).
		{"dungeonBossThenRaidTrash", 1, []int64{33, -1}, 0},
		{"raidTrashThenDungeonBoss", 1, []int64{-1, 33}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			var raw bytes.Buffer
			at := time.Date(2026, 1, 3, 19, 0, 0, 0, time.UTC)
			write := func(ms int64, event string, f ...fixture.Field) {
				if err := fixture.Write(&raw, at.Add(time.Duration(ms)*time.Millisecond), 0, event, f...); err != nil {
					t.Fatal(err)
				}
			}
			swing := func(ms int64, src, dst model.Actor) {
				f := append(fixture.Actor(src), fixture.Actor(dst)...)
				f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
				f = append(f, "100", "100", "-1", "1", "0", "0", "0", "0", "0", "0")
				write(ms, "SWING_DAMAGE_LANDED", f...)
			}
			boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
			pl := make([]model.Actor, 10)
			for i := range pl {
				pl[i] = model.Actor{ID: fmt.Sprintf("Player-999-FB%06X", i+1), Name: fmt.Sprintf("Synthetic%02d-TestRealm", i), Flags: 0x514}
			}
			pl[0].Flags = 0x511
			write(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
			write(1, "ZONE_CHANGE", fixture.Number(tc.zone), fixture.Text("Synthetic Area"), "1")
			for i, id := range tc.order {
				ms := int64(30000 + 100000*i)
				n := int64(10)
				switch id {
				case 2981, 409:
					n = 0
				case 329, 33:
					n = 5
				}
				if id == -1 {
					add := model.Actor{ID: "Creature-0-0-0-0-700100-00000002", Name: "Practice Add", Flags: 0xa48}
					for j, a := range pl {
						when := ms + 1000 + int64(j)*1000
						swing(when, a, add)
						swing(when+1, add, a)
						write(when+2, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(a), fixture.Actor(add)...), "900001", fixture.Text("Practice Bolt"), "0x4")...)
					}
					continue
				}
				enc := fixture.Number(int64(710000 + i))
				write(ms, "ENCOUNTER_START", enc, fixture.Text(boss.Name), "1", fixture.Number(n), fixture.Number(id))
				for j, a := range pl[:n] {
					when := ms + 1000 + int64(j)*10
					swing(when, a, boss)
					write(when+1, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(a), fixture.Actor(boss)...), "900001", fixture.Text("Practice Bolt"), "0x4")...)
				}
				if n > 0 {
					swing(ms+4000, boss, pl[0])
				}
				write(ms+60000, "ENCOUNTER_END", enc, fixture.Text(boss.Name), "1", fixture.Number(n), "1", "60000")
			}
			write(700000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
			log := filepath.Join(game, "Logs", "WoWCombatLog-synthetic.txt")
			pred := filepath.Join(t.TempDir(), "officer.json")
			if err := os.MkdirAll(filepath.Dir(log), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(log, raw.Bytes(), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(pred, []byte(`{"version":1,"top":["Synthetic01-TestRealm"],"bottom":["Synthetic02-TestRealm"]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			pages, err := readRaidPagesSelected(bytes.NewReader(raw.Bytes()), nil, b.raidRules, pred, 0)
			if err != nil || len(pages) != 1 || pages[0].Comparison == nil {
				t.Fatalf("error=%v pages=%d", err, len(pages))
			}
			p := pages[0]
			if p.Dungeon != (tc.zone == 329 || tc.zone == 33) {
				t.Fatalf("dungeon=%v for zone %d", p.Dungeon, tc.zone)
			}
			if p.Comparison.Ranked != tc.ranked {
				t.Fatalf("comparison ranked %d players, want %d (reason %q)", p.Comparison.Ranked, tc.ranked, p.Comparison.NoReportReason)
			}
			raidCallHTML(t, b, "raidOpen", log)
			html := raidCallHTML(t, b, "raidOfficerFile", pred)
			_, s, ok := strings.Cut(html, `id="raid-comparison"`)
			if !ok {
				t.Fatal("no comparison section")
			}
			s, _, _ = strings.Cut(s, "</section>")
			if tc.ranked == 0 && (strings.Contains(s, "(rank ") || strings.Contains(s, "agreement")) {
				t.Fatalf("comparison prints ranks or agreement with no ranked player")
			}
		})
	}
}
