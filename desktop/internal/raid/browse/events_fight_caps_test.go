package browse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Site review (wow-forever-hub #26, points 1 and 2): one fight's events are
// bounded in total rows and parts, and every header list is bounded. The site
// reader carries the same numbers (eventsLimits.ts); a fight over any of them
// gets the existing fightBytes note, never a truncated list.
func TestEventFightCapsAsRuled(t *testing.T) {
	got := [...]int{limits.EventFightRows, limits.EventFightParts, limits.EventUnits, limits.EventSpells, limits.EventMissTypes, limits.EventBossDeaths}
	if got != [...]int{400000, 16, 4096, 4096, 16, 64} {
		t.Fatalf("event fight caps %v", got)
	}
	if limits.EventFightParts*limits.EventPartRows != limits.EventFightRows {
		t.Fatalf("parts %d x rows %d != fight rows %d", limits.EventFightParts, limits.EventPartRows, limits.EventFightRows)
	}
	if limits.EventFightParts > maxExtraSeq+1 {
		t.Fatalf("parts cap %d above the seam's seq range", limits.EventFightParts)
	}
}

// fightNote asserts the fight's events are one fightBytes note carrying the
// fight's full row count.
func fightNote(t *testing.T, fp EventFight, rows int, why string) {
	t.Helper()
	if fp.Omitted != "fightBytes" || len(fp.Objects) != 1 || fp.Gzip != 0 || fp.Rows != rows {
		t.Fatalf("%s: omitted=%q objects=%d gzip=%d rows=%d", why, fp.Omitted, len(fp.Objects), fp.Gzip, fp.Rows)
	}
	v := fp.Objects[0].Value
	if v["omitted"].(object)["reason"] != "fightBytes" || v["total"] != rows || v["count"] != 0 {
		t.Fatalf("%s: note %v", why, v["omitted"])
	}
}

func storedParts(t *testing.T, fp EventFight, parts int, why string) {
	t.Helper()
	if fp.Omitted != "" || len(fp.Objects) != parts {
		t.Fatalf("%s: omitted=%q objects=%d, want %d parts", why, fp.Omitted, len(fp.Objects), parts)
	}
}

// Point 1: 400,000 rows (16 full parts) are stored; 400,001 rows are not.
func TestEventFightRowsCap(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	if testing.Short() {
		t.Skip("builds a 400,001-row fight")
	}
	night, f := rowsFight("a", true, limits.EventFightRows+1)
	fightNote(t, partsOf(t, Events{}, night, f), limits.EventFightRows+1, "400,001 rows")
	f.Events = f.Events[:limits.EventFightRows]
	at := partsOf(t, Events{}, night, f)
	storedParts(t, at, limits.EventFightParts, "400,000 rows")
	if last := at.Objects[limits.EventFightParts-1].Value; last["first"] != limits.EventFightRows-limits.EventPartRows || last["count"] != limits.EventPartRows {
		t.Fatalf("last part first=%v count=%v", last["first"], last["count"])
	}
}

// Point 1: the parts cap holds on its own, even when a (test-only) smaller
// row stride would need more parts for few rows.
func TestEventFightPartsCap(t *testing.T) {
	night, f := rowsFight("b", false, limits.EventFightParts+1)
	fightNote(t, partsOf(t, Events{PartEvents: 1}, night, f), limits.EventFightParts+1, "17 parts")
	f.Events = f.Events[:limits.EventFightParts]
	storedParts(t, partsOf(t, Events{PartEvents: 1}, night, f), limits.EventFightParts, "16 parts")
}

// listFight builds a fight whose header list `which` has exactly n entries.
func listFight(which string, n int) (Night, model.Fight) {
	p := mt.Player("Practice-Lister")
	mob := mt.Creature("Practice Target", 51)
	f := model.Fight{ID: strings.Repeat("c", 64), StartMs: 1000, EndMs: 1000 + int64(n)*10 + 10, Players: []model.Actor{p}}
	add := func(e model.Event) { f.Events = append(f.Events, e) }
	switch which {
	case "units": // the player plus n-1 distinct targets
		for i := 1; i < n; i++ {
			add(mt.At(int64(1000+i*10)).Src(p).Dst(mt.Creature(fmt.Sprintf("Practice Crowd %d", i), 52)).Spell(900200, "Practice Poke").Damage(5, -1).Build())
		}
	case "spells":
		for i := 0; i < n; i++ {
			add(mt.At(int64(1000+i*10)).Src(p).Dst(mob).Spell(int64(910000+i), "Practice Variant").Damage(5, -1).Build())
		}
	case "missTypes":
		for i := 0; i < n; i++ {
			add(mt.At(int64(1000+i*10)).Src(p).Dst(mob).Spell(900201, "Practice Swipe").Miss(fmt.Sprintf("PRACTICE%02d", i)).Build())
		}
	case "bossDeaths": // n configured boss units, each dies once
		f.Boss, f.DurationMs, f.Success = true, model.Some(int64(n)*10+10), model.Some(1)
		for i := 0; i < n; i++ {
			boss := mt.Creature(fmt.Sprintf("Practice Warden %d", i), 53)
			f.BossUnits = append(f.BossUnits, boss.ID)
			add(mt.At(int64(1000+i*10)).Src(p).Dst(boss).Spell(900202, "Practice Strike").Damage(5, -1).Build())
			add(mt.At(int64(1005 + i*10)).Dst(boss).Died(0).Build())
		}
	}
	return Night{Players: []model.Actor{p}}, f
}

// Point 2: each header list is stored at its cap and omitted (fightBytes) at
// cap+1; a bigger table is never cut down.
func TestEventHeaderListCaps(t *testing.T) {
	for _, c := range []struct {
		which string
		cap   int
	}{{"units", limits.EventUnits}, {"spells", limits.EventSpells}, {"missTypes", limits.EventMissTypes}, {"bossDeaths", limits.EventBossDeaths}} {
		t.Run(c.which, func(t *testing.T) {
			night, f := listFight(c.which, c.cap)
			at := partsOf(t, Events{}, night, f)
			storedParts(t, at, 1, "at cap")
			if got := len(at.Objects[0].Value[c.which].([]any)); got != c.cap {
				t.Fatalf("%s: %d entries at cap, want %d", c.which, got, c.cap)
			}
			night, f = listFight(c.which, c.cap+1)
			fp := partsOf(t, Events{}, night, f)
			fightNote(t, fp, fp.Rows, "cap+1")
		})
	}
}

// A noted fight is not charged to its night budget, so the next fight of the
// same kind is still stored (the stream applies the caps before the budget).
func TestEventFightCapNoteIsNotCharged(t *testing.T) {
	night, over := listFight("missTypes", limits.EventMissTypes+1)
	_, small := rowsFight("d", false, 3)
	s := Events{TrashGzipBytes: 1 << 20}.Stream(night)
	got, err := s.Fight(over)
	if err != nil || len(got) != 1 || got[0].Value["omitted"].(object)["reason"] != "fightBytes" {
		t.Fatalf("over-cap fight: %v err=%v", got, err)
	}
	if s.trash != 0 {
		t.Fatalf("a noted fight charged %d bytes", s.trash)
	}
	if got, err = s.Fight(small); err != nil || len(got) != 1 || got[0].Value["omitted"] != nil {
		t.Fatalf("next fight not stored: %v err=%v", got, err)
	}
}

// Review (r1): the units cap counts the table after the owner join. One unit
// that enters only through Owners counts: 4,095 event units plus one
// owner-only unit are stored as 4,096; 4,096 plus one get the note.
func TestEventUnitsCapCountsOwnerOnlyUnit(t *testing.T) {
	keeper := mt.Creature("Practice Keeper", 54) // never in an event
	for _, c := range []struct {
		events int
		stored bool
	}{{limits.EventUnits - 1, true}, {limits.EventUnits, false}} {
		night, f := listFight("units", c.events)
		pet := f.Events[0].Dst
		f.Owners = map[string]string{pet.ID: keeper.ID}
		fp := partsOf(t, Events{}, night, f)
		if !c.stored {
			fightNote(t, fp, fp.Rows, "4,096 event units + 1 owner-only unit")
			continue
		}
		storedParts(t, fp, 1, "4,095 event units + 1 owner-only unit")
		units := fp.Objects[0].Value["units"].([]any)
		if len(units) != limits.EventUnits {
			t.Fatalf("%d units stored, want %d (owner joined)", len(units), limits.EventUnits)
		}
	}
}

// Review (r1): the boss cap counts boss deaths, not configured boss units.
// 70 configured boss units (over the 64 cap) with 3 deaths are stored whole.
func TestEventBossDeathsCapCountsDeathsNotUnits(t *testing.T) {
	night, f := listFight("bossDeaths", limits.EventBossDeaths)
	for i := 0; i < 6; i++ { // configured, never in the fight
		f.BossUnits = append(f.BossUnits, mt.Creature(fmt.Sprintf("Practice Reserve %d", i), 55).ID)
	}
	if len(f.BossUnits) <= limits.EventBossDeaths {
		t.Fatalf("fixture has %d boss units", len(f.BossUnits))
	}
	// Keep the first three deaths only.
	kept, deaths := f.Events[:0], 0
	for _, e := range f.Events {
		if e.IsDeath() {
			if deaths == 3 {
				continue
			}
			deaths++
		}
		kept = append(kept, e)
	}
	f.Events = kept
	fp := partsOf(t, Events{}, night, f)
	storedParts(t, fp, 1, "70 boss units, 3 deaths")
	if got := len(fp.Objects[0].Value["bossDeaths"].([]any)); got != 3 {
		t.Fatalf("%d boss deaths stored, want 3", got)
	}
}
