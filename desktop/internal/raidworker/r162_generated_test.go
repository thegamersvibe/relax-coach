package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// genPull is one pull of a generated log: its map, difficulty and players.
type genPull struct{ instance, difficulty, size int64 }

// genLog writes a header, the opening ("header", "outside" or "own", the first
// pull's own zone line), the pulls keep admits, and an exit. flask: 0 none, 1
// before every pull, 2 before the first only. With trash, every pull is
// followed by some.
func genLog(t *testing.T, opening string, pulls []genPull, keep func(int) bool, flask int, trash bool) []byte {
	l := newClockLog(t)
	players := tenPlayers()
	for i := 10; i < 40; i++ {
		p := players[1]
		p.ID, p.Name = fmt.Sprintf("Player-999-FB%06X", i+1), fmt.Sprintf("SampleRoster%02d-TestRealm", i+1)
		players = append(players, p)
	}
	l.header(0)
	switch opening {
	case "outside":
		l.zone(1, 0, "Synthetic Outside", 0)
	case "own":
		l.zone(1, pulls[0].instance, "Synthetic Place", pulls[0].difficulty)
	}
	at := int64(30000)
	for i, p := range pulls {
		if flask == 1 || flask == 2 && i == 0 {
			for _, a := range players {
				l.line(at-15000, "SPELL_AURA_APPLIED", append(append(fixture.Actor(a), fixture.Actor(a)...), "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
			}
		}
		if keep(i) {
			l.genPull(at, 700001+int64(i), p, players[:p.size], 60001)
			if trash {
				l.actorsTrash(at+175000, players[:max(p.size, 1)])
			}
		}
		at += 200000
	}
	l.zone(at, 0, "Synthetic Outside", 0)
	return l.b.Bytes()
}

// genPull is actorsPull with an aura list and a class spell, so Preparation is
// measured and a flask fault shows. The END is stamped 60000 ms after the
// START; durationMs is the fight length it carries.
func (l *clockLog) genPull(start, id int64, p genPull, players []model.Actor, durationMs int64) {
	name, d, n := fixture.Text("Practice Keeper"), fixture.Number(p.difficulty), fixture.Number(p.size)
	l.line(start, "ENCOUNTER_START", fixture.Number(id), name, d, n, fixture.Number(p.instance))
	for _, a := range players {
		l.line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: a.ID, Stats: make([]int64, 24), Auras: []model.Aura{{CasterID: a.ID, SpellID: 71, Stacks: 1}}})...)
	}
	for i, a := range players {
		at := start + 2000 + int64(i)*1000
		l.line(at-1, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(a), fixture.Actor(l.boss)...), "20569", fixture.Text("Practice Attack"), "0x1")...)
		l.groupDamage(at, a, l.boss)
		l.groupDamage(at+1, l.boss, a)
	}
	l.line(start+60000, "ENCOUNTER_END", fixture.Number(id), name, d, n, "1", fixture.Number(durationMs))
}

// knownMapZero: err is one of the two known refusals of a header-only map 0
// night. After trash the copy differs only in reading the last pull as cut:
// its partial flag, and one partialFight flag for each player with a row for
// that pull (TestR162MapZeroRunEndingInTrashIsRefused). Without trash the copy
// of two bosses has no trusted clock and gives no night
// (TestR162MapZeroTwoPullsClockIsRefused).
func knownMapZero(t *testing.T, err error, trash bool, source Analysis, copied []Analysis) bool {
	t.Helper()
	if trash && (!errors.Is(err, ErrTrimDifference) || len(copied) != 1) ||
		!trash && (!errors.Is(err, ErrNightIdentity) || len(copied) != 0 || source.Bosses != 2) {
		return false
	}
	if !trash {
		copied = []Analysis{source}
	}
	var nights [2]map[string]any
	for i, a := range []Analysis{source, copied[0]} {
		if err := json.Unmarshal(a.Night.Bytes, &nights[i]); err != nil {
			t.Fatal(err)
		}
		delete(nights[i], "contentHash")
		delete(nights[i], "sourceLog")
	}
	// The night file writes map 0 as null.
	if id, ok := nights[0]["raid"].(map[string]any)["instanceId"]; !ok || id != nil {
		return false
	}
	if !trash {
		return len(source.spans) == 2
	}
	pulls := nights[1]["fights"].([]any)
	last := pulls[len(pulls)-1].(map[string]any)
	if last["partial"] != true {
		return false
	}
	last["partial"] = false
	for _, p := range nights[1]["players"].(map[string]any) {
		if f, ok := p.(map[string]any)["fights"].(map[string]any)[last["id"].(string)].(map[string]any); ok {
			flags := f["flags"].([]any)
			if f["flags"] = slices.DeleteFunc(slices.Clone(flags), func(flag any) bool { return flag == "partialFight" }); len(flags) != len(f["flags"].([]any))+1 {
				return false
			}
		}
	}
	return reflect.DeepEqual(nights[0], nights[1])
}

func genPages(t *testing.T, raw []byte, c cfg.Config) (out []string) {
	t.Helper()
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pages {
		out = append(out, fmt.Sprintf("%v dungeon=%v ranked=%d night=%s rows=%d", p.Kind(), p.Dungeon, len(p.Ranked), p.NightFile.Name, fightRows(p)))
	}
	slices.Sort(out)
	return out
}

// Generated logs over the rule: with no zone line of its own, every run of
// consecutive pulls on one map reads as if it were alone in the log (pages and
// worker nights), and every worker copy reads as its source. The default is a
// small set; R162_GENERATED=full runs six sizes, and three pulls.
func TestR162OneRuleGenerated(t *testing.T) {
	c, ctx := d16gConfig(t), context.Background()
	full := os.Getenv("R162_GENERATED") == "full"
	type group struct {
		maps  []genPull
		sizes []int64
		pulls int
	}
	maps := []genPull{{409, 9, 0}, {2981, 242, 0}, {33, 1, 0}, {229, 1, 0}, {1, 1, 0}, {0, 1, 0}, {409, 0, 0}}
	groups := []group{{[]genPull{maps[1], maps[2], maps[3], maps[4], maps[5]}, []int64{5, 10}, 2}}
	if full {
		groups = []group{{maps, []int64{0, 1, 5, 6, 10, 40}, 2}, {[]genPull{maps[1], maps[2], maps[3], maps[4], maps[5], {2981, 0, 0}}, []int64{5, 10}, 3}}
	}
	logs, copies, known := 0, 0, 0
	for _, g := range groups {
		var one []genPull
		for _, m := range g.maps {
			for _, n := range g.sizes {
				one = append(one, genPull{m.instance, m.difficulty, n})
			}
		}
		cases := [][]genPull{{}}
		for range g.pulls {
			var next [][]genPull
			for _, head := range cases {
				for _, p := range one {
					next = append(next, append(slices.Clone(head), p))
				}
			}
			cases = next
		}
		openings := []string{"header", "outside"}
		if full {
			openings = append(openings, "own")
		}
		for _, opening := range openings {
			alonePages, aloneNights := map[string][]string{}, map[string][]Analysis{}
			for ci, pulls := range cases {
				flasks := []int{ci % 3}
				if full && g.pulls == 2 {
					flasks = []int{0, 1, 2}
				}
				for _, flask := range flasks {
					for _, trash := range []bool{false, true} {
						logs++
						id := fmt.Sprintf("%s %v flask=%d trash=%v", opening, pulls, flask, trash)
						raw := genLog(t, opening, pulls, func(int) bool { return true }, flask, trash)
						runs, err := Analyze(ctx, bytes.NewReader(raw), c)
						if err != nil {
							t.Fatalf("%s: %v", id, err)
						}
						src := filepath.Join(t.TempDir(), "source.log")
						if err := os.WriteFile(src, raw, 0o600); err != nil {
							t.Fatal(err)
						}
						for i, run := range runs {
							path, err := trimNight(ctx, t.TempDir(), src, run)
							if err != nil {
								t.Fatalf("%s run %d: %v", id, i, err)
							}
							b, err := os.ReadFile(path)
							if err != nil {
								t.Fatal(err)
							}
							again, err := Analyze(ctx, bytes.NewReader(b), c)
							if err != nil {
								t.Fatalf("%s run %d copy: %v", id, i, err)
							}
							copies++
							// Known on main: header only, trash after a run on map 0
							// (TestR162MapZeroRunEndingInTrashIsRefused). Only that
							// night, and only its last pull read as cut.
							// Without trash, a map 0 night of both pulls has no
							// trusted clock in the copy
							// (TestR162MapZeroTwoPullsClockIsRefused).
							if err := trimmedNightEquivalent(run, again); err != nil && opening == "header" && knownMapZero(t, err, trash, run, again) {
								known++
							} else if err != nil {
								t.Errorf("%s run %d: the worker refuses it: %v", id, i, err)
							}
						}
						if opening == "own" || trash {
							continue // a zone-named run keeps every pull; trash belongs to the run before it
						}
						var wantPages []string
						var wantNights []Analysis
						for lo := 0; lo < len(pulls); {
							hi := lo
							for hi < len(pulls) && pulls[hi].instance == pulls[lo].instance {
								hi++
							}
							k := fmt.Sprint(pulls[lo:hi], lo, len(pulls), flask)
							if _, ok := aloneNights[k]; !ok {
								part := genLog(t, opening, pulls, func(i int) bool { return i >= lo && i < hi }, flask, false)
								alonePages[k] = genPages(t, part, c)
								if aloneNights[k], err = Analyze(ctx, bytes.NewReader(part), c); err != nil {
									t.Fatal(err)
								}
							}
							wantPages = append(wantPages, alonePages[k]...)
							wantNights = append(wantNights, aloneNights[k]...)
							lo = hi
						}
						slices.Sort(wantPages)
						if got := genPages(t, raw, c); !slices.Equal(got, wantPages) {
							t.Errorf("%s: pages\n got %v\nwant %v", id, got, wantPages)
						}
						if len(runs) != len(wantNights) {
							t.Errorf("%s: %d nights, want %d", id, len(runs), len(wantNights))
							continue
						}
						for i := range runs {
							if err := trimmedNightEquivalent(wantNights[i], runs[i:i+1]); err != nil {
								t.Errorf("%s night %d differs from the pull alone: %v", id, i, err)
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d logs, %d copies, %d known map 0 refusals", logs, copies, known)
}
