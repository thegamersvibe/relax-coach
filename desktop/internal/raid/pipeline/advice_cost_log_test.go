package pipeline

// "Next raid: fix this" against the scorer itself: generated logs run through
// ReadPages, once as they are and once with a mistake's hits left out. No
// recorded player data.
import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const (
	costRock int64 = 1291088 // Boulder Toss
	costFel  int64 = 1313148 // Fel Fire
)

// costNight is one kill and wipes farm wipes of encounter 3339. The first
// player takes Boulder Toss on the kill and Fel Fire on each wipe (both on the
// kill with bothOnKill), and off-tanks an add on the pulls offKill and
// offWipes name.
type costNight struct {
	wipes             int
	rock, fel         int64
	offKill, offWipes bool
	bothOnKill        bool
}

func costPlayer() model.Actor { return labelPlayers("A", 1, 0x512)[0] }

func (n costNight) log(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	pair := func(src, dst model.Actor) []fixture.Field {
		return append(fixture.Actor(src), fixture.Actor(dst)...)
	}
	hit := func(ms int64, event string, src, dst, info model.Actor, hpMax, amount int64, spell ...fixture.Field) {
		f := append(append(pair(src, dst), spell...), fixture.Advanced(model.Event{InfoUnit: info.ID, HP: model.Some(hpMax * 9 / 10), HPMax: model.Some(hpMax)})...)
		for _, v := range []int64{amount, amount, -1, 1, 0, 0, 0, 0, 0, 0} {
			f = append(f, fixture.Number(v))
		}
		if len(spell) > 0 {
			f = append(f, "ST")
		}
		line(ms, event, f...)
	}
	spell := func(id int64, name string) []fixture.Field {
		return []fixture.Field{fixture.Number(id), fixture.Text(name), "0x1"}
	}
	cast := func(ms int64, p model.Actor, id int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(pair(p, model.Actor{}), spell(id, "Class Cast")...)...)
	}
	p, dps, tank := costPlayer(), labelPlayers("D", 9, 0x512), labelPlayers("E", 1, 0x511)[0]
	boss := model.Actor{ID: "Creature-0-0-0-0-250080-00000001", Name: "Synthetic Commander", Flags: 0xa48}
	add := model.Actor{ID: "Creature-0-0-0-0-990012-00000002", Name: "Synthetic Add", Flags: 0xa48}
	boulder := model.Actor{ID: "Creature-0-0-0-0-263934-00000003", Name: "Boulder", Flags: 0xa48}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", "2981", fixture.Text("Synthetic Zone"), "242")
	for i := 0; i <= n.wipes; i++ {
		kill, start := i == 0, int64(1000+i*100000)
		off := kill && n.offKill || !kill && n.offWipes
		line(start, "ENCOUNTER_START", "3339", fixture.Text("Synthetic Battalion"), "242", "20", "2981")
		cast(start+500, tank, 20569)
		cast(start+550, p, 20569)
		for _, d := range dps {
			cast(start+600, d, 75)
		}
		if off {
			line(start+800, "SPELL_AURA_APPLIED", append(append(pair(p, p), spell(71, "Defensive Stance")...), "BUFF")...)
		}
		for j := int64(0); j < 29; j++ {
			ms := start + 1000 + j*2000
			hit(ms, "SWING_DAMAGE_LANDED", boss, tank, boss, 1000000, 100)
			hit(ms+10, "SWING_DAMAGE_LANDED", tank, boss, tank, 10000, 50)
			for _, d := range dps {
				hit(ms+20, "SPELL_DAMAGE", d, boss, boss, 1000000, 200, spell(900401, "Shot")...)
			}
			hit(ms+25, "SPELL_DAMAGE", p, boss, p, 10000, 210, spell(900401, "Shot")...)
			if off {
				hit(ms+30, "SWING_DAMAGE_LANDED", add, p, add, 30000, 50)
			}
			if j != 10 {
				continue
			}
			if kill && n.rock > 0 {
				hit(ms+200, "SPELL_DAMAGE", boulder, p, p, 10000, n.rock, spell(costRock, "Boulder Toss")...)
			}
			if kill == n.bothOnKill && n.fel > 0 {
				// The first tick of the pool is free.
				hit(ms+200, "SPELL_DAMAGE", boss, p, p, 10000, 1, spell(costFel, "Fel Fire")...)
				hit(ms+1200, "SPELL_DAMAGE", boss, p, p, 10000, n.fel, spell(costFel, "Fel Fire")...)
			}
		}
		outcome := fixture.Field("0")
		if kill {
			outcome = "1"
		}
		line(start+60000, "ENCOUNTER_END", "3339", fixture.Text("Synthetic Battalion"), "242", "20", outcome, "60000")
	}
	line(int64(n.wipes+3)*100000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

// read returns the first player's published night score in tenths and advice.
func (n costNight) read(t *testing.T, c cfg.Config) (int64, []string) {
	t.Helper()
	pages, err := ReadPages(bytes.NewReader(n.log(t)), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages=%d err=%v", len(pages), err)
	}
	var f struct {
		Players map[string]struct {
			Night   struct{ Score json.Number }
			Explain struct{ Next []string }
		}
	}
	if err := json.Unmarshal(pages[0].NightFile.Bytes, &f); err != nil {
		t.Fatal(err)
	}
	p, ok := f.Players[costPlayer().Name]
	v, err := p.Night.Score.Float64()
	if !ok || err != nil || v == 0 {
		t.Fatalf("player not scored: %+v", p)
	}
	return int64(v*10 + 0.5), p.Explain.Next
}

// The advice names the mistake that costs the night most and prints exactly
// what a re-scored log without its hits gives back (plan cases 1 to 4b).
func TestAdviceNamesTheCostliestMistake(t *testing.T) {
	c := testConfig(t)
	for _, x := range []struct {
		name             string
		n                costNight
		night, rock, fel int64
		want             string
	}{
		{"same parts", costNight{rock: 2100, fel: 2000}, 781, 13, 3, "Move out of Boulder Toss: 1 hit (−1.3 points)"},
		{"off-tank on the kill", costNight{rock: 1400, fel: 9500, offKill: true}, 903, 31, 17, "Move out of Boulder Toss: 1 hit (−3.1 points)"},
		{"off-tank on the farm wipes", costNight{rock: 2100, fel: 8000, offWipes: true}, 778, 13, 39, "Move out of Fel Fire: %d hit (−3.9 points)"},
		{"shared cap", costNight{rock: 12000, fel: 12000, bothOnKill: true}, 737, 0, 0, "Avoid all of these: Boulder Toss, Fel Fire (−6.0 points)"},
		{"one is enough under the cap", costNight{rock: 12000, fel: 3000, bothOnKill: true}, 737, 42, 0, "Move out of Boulder Toss: 1 hit (−4.2 points)"},
	} {
		for _, wipes := range []int{1, 3, 6} {
			t.Run(fmt.Sprintf("%s, %d wipes", x.name, wipes), func(t *testing.T) {
				t.Parallel() // only beside each other: the test itself is not parallel
				n := x.n
				n.wipes = wipes
				night, next := n.read(t, c)
				noRock, noFel := n, n
				noRock.rock, noFel.fel = 0, 0
				r, _ := noRock.read(t, c)
				f, _ := noFel.read(t, c)
				if night != x.night || r-night != x.rock || f-night != x.fel {
					t.Fatalf("night %d, without Boulder Toss +%d, without Fel Fire +%d; want %d, +%d, +%d", night, r-night, f-night, x.night, x.rock, x.fel)
				}
				want := x.want
				if strings.Contains(want, "%d") {
					want = fmt.Sprintf(want, wipes)
					if wipes > 1 {
						want = strings.Replace(want, " hit ", " hits ", 1)
					}
				}
				if !slices.Equal(next, []string{want}) {
					t.Errorf("next %q, want %q", next, want)
				}
			})
		}
	}
}
