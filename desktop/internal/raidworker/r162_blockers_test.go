package raidworker

// Synthetic logs only: no real log data or identities. buiden's #162
// review 6371150775 (head 99c9c79), blockers A, B and C, through the PR's own
// clockLog helpers, readListing (app pages, server nights) and Analyze.

import (
	"fmt"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// r162Outcome is what a log publishes: raid nights (with their bosses and
// ranked rows on the matching app page), dungeon pages and worker analyses.
type r162Outcome struct {
	raidBosses [][]int64
	raidRanked []int
	dungeons   int
	analyses   int
	files      []string // published night and page night file names
}

func (o r162Outcome) String() string {
	return fmt.Sprintf("raid nights bosses=%v ranked=%v dungeon pages=%d analyses=%d files=%v", o.raidBosses, o.raidRanked, o.dungeons, o.analyses, o.files)
}

func r162Read(t *testing.T, raw []byte) r162Outcome {
	t.Helper()
	c := rules(t)
	out := readListing(t, raw, c)
	var o r162Outcome
	for _, n := range out.nights {
		if n.Kind == model.RunRaid && n.Status == pipeline.StatusPublished {
			o.raidBosses = append(o.raidBosses, publishedBosses(t, n))
		}
		if n.File.Name != "" {
			o.files = append(o.files, n.File.Name)
		}
	}
	for _, p := range out.pages {
		if p.NightFile.Name != "" && !slices.Contains(o.files, p.NightFile.Name) {
			o.files = append(o.files, p.NightFile.Name)
		}
		if p.Dungeon {
			o.dungeons++
			continue
		}
		o.raidRanked = append(o.raidRanked, len(p.Ranked))
	}
	o.analyses = len(analyses(t, raw, c))
	return o
}

// r162Log is an open-world zone line, the given pulls with no zone line in
// between (each 200 s apart), then the open world again.
func r162Log(t *testing.T, pulls ...func(l *clockLog, at int64)) []byte {
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 0, "Synthetic Outside", 0)
	at := int64(30000)
	for _, pull := range pulls {
		pull(l, at)
		at += 200000
	}
	l.zone(at, 0, "Synthetic Outside", 0)
	return l.b.Bytes()
}

func boss(id, instance, difficulty, reported int64, players []model.Actor) func(*clockLog, int64) {
	return func(l *clockLog, at int64) { l.actorsPull(at, id, instance, difficulty, reported, players) }
}

func trash(players []model.Actor) func(*clockLog, int64) {
	return func(l *clockLog, at int64) { l.actorsTrash(at, players) }
}

// A: a small Molten Core pull (5 acting, reports 5) and then a Shadowfang
// Keep pull (10 acting, reports 10), no zone line between them. They are two
// places: the dungeon's ten members must not make a scored Molten Core
// night. (99c9c79: one run, published raid, 10 ranked; main: nothing.)
func TestR162A_SmallListedRaidThenDungeonPullDoNotMerge(t *testing.T) {
	o := r162Read(t, r162Log(t, boss(700001, 409, 9, 5, tenPlayers()[:5]), boss(700002, 33, 1, 10, tenPlayers())))
	if len(o.raidBosses) != 0 || o.analyses != 0 {
		t.Fatalf("%v; want no raid night and no analysis", o)
	}
}

// A, reverse order: a small Shadowfang Keep pull (3 acting) and then a real
// Hyjal pull (10 acting): the Hyjal raid publishes with its ten ranks.
// (99c9c79: one dungeon run, Hyjal lost; main: raid night, 10 ranked.)
func TestR162A_DungeonPullThenListedRaidKeepsTheRaid(t *testing.T) {
	o := r162Read(t, r162Log(t, boss(700001, 33, 1, 3, tenPlayers()[:3]), boss(700002, 2981, 242, 10, tenPlayers())))
	if len(o.raidBosses) != 1 || !slices.Equal(o.raidBosses[0], []int64{700002}) || !slices.Contains(o.raidRanked, 10) || o.analyses != 1 {
		t.Fatalf("%v; want one raid night of boss 700002, 10 ranked, 1 analysis", o)
	}
}

// B: a Molten Core boss reporting 0 with nobody acting carries no size
// evidence and admits no raid: with only trash after it (six acting) the
// run is not a raid run, raid night or not. (99c9c79: the run's kind is
// raid, held alive by the size-0 boss alone; its night is refused only for
// having no complete boss fight.)
func TestR162B_BossWithoutSizeEvidenceAdmitsNoRaid(t *testing.T) {
	c := rules(t)
	six := tenPlayers()[:6]
	for name, pulls := range map[string][]func(*clockLog, int64){
		"boss0-trash":       {boss(700001, 409, 9, 0, nil), trash(six)},
		"boss0-boss0-trash": {boss(700001, 409, 9, 0, nil), boss(700002, 409, 9, 0, nil), trash(six)},
		"boss0-trash-boss0": {boss(700001, 409, 9, 0, nil), trash(six), boss(700003, 409, 9, 0, nil)},
	} {
		t.Run(name, func(t *testing.T) {
			raw := r162Log(t, pulls...)
			out := readListing(t, raw, c)
			for _, n := range out.nights {
				if n.Kind == model.RunRaid {
					t.Fatalf("night kind=raid status=%v file=%q; a boss with no size evidence must not admit a raid", n.Status, n.File.Name)
				}
			}
			if a := analyses(t, raw, c); len(a) != 0 {
				t.Fatalf("analyses=%d want 0", len(a))
			}
		})
	}
}

// buiden's B log (size-0 boss, a 3-player boss, 6-player trash): the size-0
// boss changes nothing. What remains is the 3-player boss's admission under
// the agreed whole-run size (the run's largest group, 6), the same as with
// no size-0 boss at all or with the first boss reporting 3.
func TestR162B_SizeZeroBossChangesNothing(t *testing.T) {
	three, six := tenPlayers()[:3], tenPlayers()[:6]
	without := r162Read(t, r162Log(t, boss(700002, 409, 9, 3, three), trash(six)))
	for _, first := range []int64{0, 3} {
		with := r162Read(t, r162Log(t, boss(700001, 409, 9, first, nil), boss(700002, 409, 9, 3, three), trash(six)))
		if with.String() != without.String() {
			t.Fatalf("first boss reports %d, nobody acting: %v; without it: %v", first, with, without)
		}
	}
}

// C: a valid Molten Core night (reports 5, ten acting) followed by a
// 3-player Shadowfang Keep boss keeps its ten ranks, in either order.
// (99c9c79: the same night, 0 ranked, no reason.)
func TestR162C_TrailingDungeonBossKeepsRaidRanks(t *testing.T) {
	mc, sfk := boss(700001, 409, 9, 5, tenPlayers()), boss(700002, 33, 1, 3, tenPlayers()[:3])
	for name, pulls := range map[string][]func(*clockLog, int64){"dungeon-last": {mc, sfk}, "dungeon-first": {sfk, mc}} {
		t.Run(name, func(t *testing.T) {
			o := r162Read(t, r162Log(t, pulls...))
			if len(o.raidBosses) != 1 || !slices.Contains(o.raidBosses[0], 700001) || !slices.Contains(o.raidRanked, 10) || o.analyses != 1 {
				t.Fatalf("%v; want one raid night with boss 700001, 10 ranked, 1 analysis", o)
			}
		})
	}
}

// The A split is for runs a pull alone opened. A run a zone line names keeps
// a later pull naming another listed map, as before: after a pull-entered
// Shadowfang Keep run, a zone-in to Molten Core holds both of its bosses,
// the second one naming Shadowfang Keep.
func TestR162A_ZoneNamedRunIsNotSplit(t *testing.T) {
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 0, "Synthetic Outside", 0)
	l.actorsPull(30000, 700001, 33, 1, 3, tenPlayers()[:3])
	l.zone(200000, 409, "Molten Core", 9)
	l.actorsPull(230000, 700002, 409, 9, 10, tenPlayers())
	l.actorsPull(430000, 700003, 33, 1, 3, tenPlayers()[:3])
	l.zone(630000, 0, "Synthetic Outside", 0)
	o := r162Read(t, l.b.Bytes())
	if len(o.raidBosses) != 1 || !slices.Equal(o.raidBosses[0], []int64{700002, 700003}) {
		t.Fatalf("%v; want one raid night holding bosses 700002 and 700003", o)
	}
}
