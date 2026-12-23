package raidworker

// Synthetic logs only. Astra's second #162 review (cc9eb972): A's pull split
// for both listed-map entry paths (a pull after the open world, and the first
// pull after a header with no zone line), never inside a run a zone line
// confirmed, and published by the worker after trailing trash; B and C pinned
// through the worker's own Run (trim, re-read, publish), not only helpers.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// r162Published is one raid night the worker published from a log: its
// analysis bosses and the draft's ranked players.
type r162Published struct {
	bosses, ranks int
}

// r162Deliver runs every analysed night through the worker's Run against a
// fake site, as production does (trimmed range, re-read, equivalence guard,
// draft upload). A refused night fails the test.
func r162Deliver(t *testing.T, raw []byte) []r162Published {
	t.Helper()
	rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range rr {
		ids = append(ids, s.NightID)
	}
	var out []r162Published
	for _, s := range rr {
		trimmed, re := trimAndReparse(t, raw, s)
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		f.night = s.NightID
		if len(re) > 0 {
			f.expected, f.revision = sum(trimmed), re[0].Revision
		}
		sharedNightSource(t, f, raw, ids)
		m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
		m.NightIDs = ids
		f.blobs["/source/1"] = z[0]
		f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
		_, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
		starts, _, finishes := f.published()
		if err != nil || starts != 1 || finishes != 1 {
			t.Fatalf("night %s not published: starts=%d finishes=%d err=%v", s.NightID, starts, finishes, err)
		}
		out = append(out, r162Published{bosses: int(s.Bosses), ranks: rankedPlayers(t, unzipForTest(t, f.blobs["/put/draft/read"]))})
	}
	return out
}

// r162Bosses lists the encounter ids of each published raid night.
func r162Bosses(t *testing.T, raw []byte) [][]int64 {
	return r162Read(t, raw).raidBosses
}

// The header entry path: no zone line before the first pull, so the first
// pull alone names the run's map, as the open-world gate does.
func TestR162A_HeaderEntryPullSplitsAtAnotherListedMap(t *testing.T) {
	pl := tenPlayers()
	for name, tc := range map[string]struct {
		build func(l *clockLog)
		want  []r162Published
	}{
		// A small Molten Core pull, then a ten-player Shadowfang Keep pull:
		// no raid (MC small, SFK a dungeon). Base: one 10-rank raid draft.
		"smallMC-SFK10": {func(l *clockLog) {
			l.actorsPull(30000, 700001, 409, 9, 5, pl[:5])
			l.actorsPull(230000, 700002, 33, 1, 10, pl)
		}, nil},
		// Shadowfang Keep, then ten players on Hyjal: Hyjal is a raid night.
		"SFK3-Hyjal10": {func(l *clockLog) {
			l.actorsPull(30000, 700001, 33, 1, 3, pl[:3])
			l.actorsPull(230000, 700002, 2981, 9, 10, pl)
		}, []r162Published{{1, 10}}},
		// An empty MC pull, three on SFK, six on trash: no raid.
		"emptyMC-SFK3-trash6": {func(l *clockLog) {
			l.actorsPull(30000, 700001, 409, 9, 0, nil)
			l.actorsPull(230000, 700002, 33, 1, 3, pl[:3])
			l.actorsTrash(430000, pl[:6])
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			tc.build(l)
			l.zone(830000, 0, "Synthetic Outside", 0)
			if got := r162Deliver(t, l.b.Bytes()); !slices.Equal(got, tc.want) {
				t.Fatalf("published %v, want %v", got, tc.want)
			}
		})
	}
}

// Trash after the raid boss, then a pull on another listed map with no zone
// line: the worker publishes the raid night (the split must end the run as
// its trimmed copy reads it, or the equivalence guard refuses it).
func TestR162A_TrailingTrashBeforeSplitIsPublished(t *testing.T) {
	pl := tenPlayers()
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 0, "Synthetic Outside", 0)
	l.actorsPull(30000, 700001, 409, 9, 10, pl)
	l.groupDamage(230000, pl[0], l.boss)
	l.groupDamage(235000, l.boss, pl[0])
	l.groupDamage(238000, pl[0], l.boss)
	l.actorsPull(430000, 700002, 33, 1, 3, pl[:3])
	l.zone(830000, 0, "Synthetic Outside", 0)
	if got := r162Deliver(t, l.b.Bytes()); !slices.Equal(got, []r162Published{{1, 10}}) {
		t.Fatalf("published %v", got)
	}
}

// A zone line naming the run's own map confirms it: the run is then no
// longer pull-entered and a later pull of another listed map stays in it,
// as before the split (rules/raid/README.md). Directly, and after an exit
// and a timely return.
func TestR162A_ConfirmedRunIsNotSplit(t *testing.T) {
	pl := tenPlayers()
	for _, exit := range []bool{false, true} {
		l := newClockLog(t)
		l.header(0)
		l.zone(1, 0, "Synthetic Outside", 0)
		l.actorsPull(30000, 700001, 409, 9, 10, pl)
		if exit {
			l.zone(200000, 0, "Synthetic Outside", 0)
		}
		l.zone(300000, 409, "Molten Core", 9)
		l.actorsPull(430000, 700002, 33, 1, 3, pl[:3])
		l.zone(830000, 0, "Synthetic Outside", 0)
		raw := l.b.Bytes()
		if got := r162Bosses(t, raw); len(got) != 1 || !slices.Equal(got[0], []int64{700001, 700002}) {
			t.Fatalf("exit=%v: raid nights %v, want one holding 700001 and 700002", exit, got)
		}
		if got := r162Deliver(t, raw); !slices.Equal(got, []r162Published{{2, 10}}) {
			t.Fatalf("exit=%v: published %v", exit, got)
		}
	}
}

// B, discriminating: an unlisted zone (99), an empty MC boss, a three-player
// MC boss and six-player trash publish no raid (base: a zero-rank draft).
// And on a run a zone line names Molten Core, the empty boss changes no
// player's published score, rank or reason (byte-equal player rows, but for
// the number of the example pull).
func TestR162B_EmptyBossPublishesNothingAndChangesNoRow(t *testing.T) {
	pl := tenPlayers()
	l := newClockLog(t)
	l.header(0)
	l.zone(1, 99, "Synthetic Other", 1)
	l.actorsPull(30000, 700001, 409, 9, 0, nil)
	l.actorsPull(230000, 700002, 409, 9, 3, pl[:3])
	for j, a := range pl[:6] {
		ms := 430000 + 1000*int64(j)
		l.groupDamage(ms, a, l.boss)
		l.groupDamage(ms+1, l.boss, a)
	}
	l.zone(830000, 0, "Synthetic Outside", 0)
	if got := r162Deliver(t, l.b.Bytes()); len(got) != 0 {
		t.Fatalf("zone 99: published %v, want no raid night", got)
	}

	rows := func(empty bool) []byte {
		l := newClockLog(t)
		l.header(0)
		l.zone(1, 409, "Molten Core", 9)
		if empty {
			l.actorsPull(30000, 700001, 409, 9, 0, nil)
		}
		l.actorsPull(230000, 700002, 409, 9, 3, pl[:3])
		l.actorsTrash(430000, pl[:6])
		l.zone(830000, 0, "Synthetic Outside", 0)
		out := readListing(t, l.b.Bytes(), rules(t))
		if len(out.pages) != 1 || out.pages[0].Dungeon {
			t.Fatalf("empty=%v: pages=%d", empty, len(out.pages))
		}
		p := out.pages[0]
		b, err := json.Marshal([]any{p.Ranked, p.Provisional, p.Unscored})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	with, without := rows(true), rows(false)
	// The empty boss is still an attempt of the night, so the example names the
	// same kill as pull 2 instead of pull 1. Nothing else may differ.
	second, first := []byte("Example: pull 2, "), []byte("Example: pull 1, ")
	if bytes.Contains(with, first) || !bytes.Contains(with, second) || bytes.Contains(without, second) {
		t.Fatalf("example pull numbers:\n%s\n%s", with, without)
	}
	if !bytes.Equal(bytes.ReplaceAll(with, second, first), without) {
		t.Fatalf("empty boss changed the player rows:\n%s\n%s", with, without)
	}
	if !bytes.Contains(without, []byte(`"Rank":"1"`)) {
		t.Fatalf("fixture: no player rows: %s", without)
	}
}

// C, discriminating: an inferred raid in an unlisted zone (99) with a
// trailing dungeon boss publishes its ten ranks (base: zero); reversed too.
func TestR162C_InferredRaidWithTrailingDungeonPublishesRanks(t *testing.T) {
	pl := tenPlayers()
	for _, dungeonFirst := range []bool{false, true} {
		l := newClockLog(t)
		l.header(0)
		l.zone(1, 99, "Synthetic Other", 1)
		raidAt, dungeonAt := int64(30000), int64(430000)
		if dungeonFirst {
			raidAt, dungeonAt = dungeonAt, raidAt
		}
		l.actorsPull(raidAt, 700001, 409, 9, 10, pl)
		l.actorsPull(dungeonAt, 700002, 33, 1, 3, pl[:3])
		l.zone(830000, 0, "Synthetic Outside", 0)
		if got := r162Deliver(t, l.b.Bytes()); !slices.Equal(got, []r162Published{{2, 10}}) {
			t.Fatalf("dungeonFirst=%v: published %v", dungeonFirst, got)
		}
	}
	_ = model.RunRaid
}
