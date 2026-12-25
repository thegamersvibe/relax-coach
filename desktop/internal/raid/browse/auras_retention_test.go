package browse

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Retention: the pull-snapshot rows of the wider id set are additions only.
// Every row, spell, interval, player and cell the 1.9.5 writer keeps for a
// fight is kept with the same content, and every extra it commits to a pack
// is still committed. The 1.9.5 writer is the same writer given the ticked
// list rows alone: 1.9.5 read a pull snapshot for ticked ids only, and the
// unticked rows and the catalogue only feed the wider id set.

const retentionFirstID = 7000000

// retentionCatalogue is n live items, each with its own aura id and name.
func retentionCatalogue(n int) []cfg.PrepItem {
	out := []cfg.PrepItem{}
	for i := range n {
		category := []string{"flask", "food", "elixir", "scroll"}[i%4]
		out = append(out, cfg.PrepItem{ItemID: int64(i + 1), Name: fmt.Sprintf("Synthetic Item %d", i), Category: category, AuraIDs: []int64{int64(retentionFirstID + i)}})
	}
	return out
}

// retentionLists are a ticked flask (9001), a ticked raid buff (9002) and an
// unticked list row (9003), which joins the wider id set only.
func retentionLists() AuraConfig {
	return AuraConfig{
		Consumables: []AuraSpell{
			{SpellID: 9001, Name: "Synthetic Flask", Category: "flask", Evidence: "synthetic", Ticked: true},
			{SpellID: 9003, Name: "Synthetic Unticked", Category: "other", Evidence: "synthetic", Ticked: false},
		},
		RaidBuffs: []AuraSpell{{SpellID: 9002, Name: "Synthetic Blessing", Category: "class", Evidence: "synthetic", Ticked: true}},
	}
}

// retentionWriters are the 1.9.6 writer (lists and an n-item catalogue) and
// the 1.9.5-equivalent writer (the ticked list rows alone, no catalogue).
func retentionWriters(t *testing.T, n int) (head, base Auras) {
	t.Helper()
	c := retentionLists()
	c.Catalogue = retentionCatalogue(n)
	head, err := NewAuras(c)
	if err != nil {
		t.Fatal(err)
	}
	ticked := AuraConfig{}
	for _, r := range c.Consumables {
		if r.Ticked {
			ticked.Consumables = append(ticked.Consumables, r)
		}
	}
	for _, r := range c.RaidBuffs {
		if r.Ticked {
			ticked.RaidBuffs = append(ticked.RaidBuffs, r)
		}
	}
	base, err = NewAuras(ticked)
	if err != nil {
		t.Fatal(err)
	}
	return head, base
}

// retentionLoad is a 60 s boss pull: players members whose pull snapshots
// list the ticked flask, the unticked list row and the first snapshot
// catalogue ids; buffs event buffs per player (each applied and removed pairs
// times; distinct gives every player their own spell ids); enemies with
// debuffs event debuffs each (pairs intervals); quiet trailing members get
// no event rows, and when listed is set the other members' snapshots list
// only that many catalogue ids.
type retentionLoad struct {
	name                                    string
	players, snapshot, buffs, pairs         int
	enemies, debuffs, quiet                 int
	listed                                  int // catalogue ids the other members list; -1 = snapshot
	distinct                                bool
	wantFresh                               int // snapshot-only rows kept
	wantTruncated                           bool
	wantBaseRows, wantBasePlayers, baseCuts int // the 1.9.5 counts; baseCuts = rows 1.9.5 itself clips (sanity)
}

func retentionFight(l retentionLoad) (Night, model.Fight) {
	f := model.Fight{ID: "start:1", StartMs: 1000, EndMs: 61000, DurationMs: model.Some(60000), Boss: true}
	at := func(ms int64) int64 { return f.StartMs + ms }
	for i := range l.players {
		p := model.Actor{ID: fmt.Sprintf("Player-8888-%08X", i+1), Name: fmt.Sprintf("Synthetic%d-Example", i+1), Flags: 0x514}
		f.Players = append(f.Players, p)
		info := &model.Combatant{PlayerID: p.ID, Auras: []model.Aura{{CasterID: p.ID, SpellID: 9001, Stacks: 1}, {CasterID: p.ID, SpellID: 9003, Stacks: 1}}}
		listed := l.snapshot
		if i < l.players-l.quiet && l.listed >= 0 {
			listed = l.listed
		}
		for k := range listed {
			info.Auras = append(info.Auras, model.Aura{CasterID: p.ID, SpellID: int64(retentionFirstID + k), Stacks: 1})
		}
		f.Events = append(f.Events, model.Event{TimeMs: f.StartMs, Kind: model.CombatantInfo, Info: info})
	}
	step := int64(60000)
	if l.pairs > 0 {
		step /= int64(l.pairs)
	}
	for i, p := range f.Players {
		if i >= l.players-l.quiet {
			continue
		}
		for b := range l.buffs {
			id := int64(5000000 + b)
			if l.distinct {
				id += int64(i * l.buffs)
			}
			for k := range l.pairs {
				f.Events = append(f.Events,
					model.Event{TimeMs: at(int64(k)*step + 100), Kind: model.AuraApplied, Src: p, Dst: p, SpellID: id, SpellName: "Synthetic Proc", AuraType: "BUFF"},
					model.Event{TimeMs: at(int64(k)*step + step/2), Kind: model.AuraRemoved, Src: p, Dst: p, SpellID: id, SpellName: "Synthetic Proc", AuraType: "BUFF"})
			}
		}
	}
	for e := range l.enemies {
		enemy := model.Actor{ID: fmt.Sprintf("Creature-0-1-99-1-%d-%08X", 7000+e, e+1), Name: fmt.Sprintf("Synthetic Enemy %02d", e), Flags: 0xa48}
		for b := range l.debuffs {
			id := int64(6000000 + b)
			for k := range l.pairs {
				f.Events = append(f.Events,
					model.Event{TimeMs: at(int64(k)*step + 200), Kind: model.AuraApplied, Src: f.Players[0], Dst: enemy, SpellID: id, SpellName: "Synthetic Debuff", AuraType: "DEBUFF"},
					model.Event{TimeMs: at(int64(k)*step + step/2), Kind: model.AuraRemoved, Src: f.Players[0], Dst: enemy, SpellID: id, SpellName: "Synthetic Debuff", AuraType: "DEBUFF"})
			}
		}
	}
	f.Events = append(f.Events, model.Event{TimeMs: f.EndMs, Kind: model.CastSuccess, Src: f.Players[0], Dst: f.Players[0], SpellID: 99, SpellName: "Synthetic Cast"})
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	return Night{Players: f.Players}, f
}

// retentionRow is one written row resolved to its owner and spell, so a
// moved spell index is not a change and different content is.
type retentionRow struct {
	Owner string
	ID    int64
	Kind  string
	Row   auraRowTest
}

// retentionDoc is a written fight with its truncated mark.
type retentionDoc struct {
	auraDocTest
	Truncated bool
}

func retentionWrite(t *testing.T, w Extra, n Night, f model.Fight) retentionDoc {
	t.Helper()
	d, b := writeAuraTest(t, w, n, f)
	var mark struct{ Truncated bool }
	if err := json.Unmarshal(b, &mark); err != nil {
		t.Fatal(err)
	}
	return retentionDoc{d, mark.Truncated}
}

type retentionView struct {
	doc       auraDocTest
	rows      map[string]retentionRow // owner/id/kind
	spells    map[string]string       // id/kind -> name
	players   []int
	intervals int
}

func retentionResolve(d retentionDoc) retentionView {
	v := retentionView{doc: d.auraDocTest, rows: map[string]retentionRow{}, spells: map[string]string{}}
	add := func(owner string, rows []auraRowTest) {
		for _, r := range rows {
			s := d.Spells[r.Spell]
			row := r
			row.Spell = 0
			key := fmt.Sprintf("%s/%d/%v", owner, int64(s[0].(float64)), s[2])
			v.rows[key] = retentionRow{owner, int64(s[0].(float64)), s[2].(string), row}
			v.intervals += len(r.Intervals) / 2
		}
	}
	for _, p := range d.Players {
		v.players = append(v.players, p.Player)
		add(fmt.Sprintf("p%d", p.Player), p.Auras)
	}
	for _, e := range d.Enemies {
		add("e"+e.Name, e.Auras)
	}
	for _, s := range d.Spells {
		v.spells[fmt.Sprintf("%d/%v", int64(s[0].(float64)), s[2])] = s[1].(string)
	}
	return v
}

// retentionFresh reports whether id is a wider-set id of the fixtures (the
// catalogue's or the unticked list row's), never one 1.9.5 read.
func retentionFresh(id int64) bool { return id == 9003 || id >= retentionFirstID && id < 8000000 }

// assertRetention checks that head keeps every base row, spell, player and
// cell unchanged, and that each head row base lacks is a snapshot-only row
// of the wider id set. It returns the number of such rows.
func assertRetention(t *testing.T, head, base retentionDoc) int {
	t.Helper()
	h, b := retentionResolve(head), retentionResolve(base)
	if !reflect.DeepEqual(h.players, b.players) {
		t.Errorf("players %v, 1.9.5 kept %v", h.players, b.players)
	}
	lost := 0
	for key, row := range b.rows {
		got, ok := h.rows[key]
		if !ok || !reflect.DeepEqual(got, row) {
			lost++
			if lost <= 3 {
				t.Errorf("1.9.5 row %s %+v: got %+v (kept=%v)", key, row.Row, got.Row, ok)
			}
		}
	}
	if lost > 0 {
		t.Errorf("%d of %d rows the 1.9.5 writer keeps were lost or changed", lost, len(b.rows))
	}
	fresh := 0
	for key, row := range h.rows {
		if _, ok := b.rows[key]; ok {
			continue
		}
		fresh++
		if row.Owner[0] != 'p' || row.Kind != "BUFF" || !retentionFresh(row.ID) || row.Row.Applications != 0 || !row.Row.OpenAtStart {
			t.Errorf("row %s %+v is neither a 1.9.5 row nor a snapshot-only row of the wider id set", key, row.Row)
		}
	}
	for key, name := range b.spells {
		if h.spells[key] != name {
			t.Errorf("1.9.5 spell %s %q: got %q", key, name, h.spells[key])
		}
	}
	cellsHead, coverageHead := pullCells(head.auraDocTest)
	cellsBase, coverageBase := pullCells(base.auraDocTest)
	if !reflect.DeepEqual(cellsHead, cellsBase) || !reflect.DeepEqual(coverageHead, coverageBase) {
		t.Errorf("cells moved:\nhead %+v %+v\n1.9.5 %+v %+v", cellsHead, coverageHead, cellsBase, coverageBase)
	}
	if base.Truncated && !head.Truncated {
		t.Error("1.9.5 marked the fight truncated and the head does not")
	}
	return fresh
}

func retentionLoads() []retentionLoad {
	return []retentionLoad{
		// No cap is near: every snapshot-only row is added, nothing truncated.
		{name: "small", players: 3, snapshot: 5, listed: -1, buffs: 2, pairs: 2, enemies: 1, debuffs: 2, wantFresh: 3 * 6, wantBaseRows: 3*3 + 2, wantBasePlayers: 3},
		// totalAuras (8000): 1,460 rows 1.9.5 keeps, 6,640 snapshot-only candidates.
		{name: "totalAuras", players: 40, snapshot: 165, listed: -1, buffs: 28, pairs: 4, enemies: 30, debuffs: 10, wantFresh: 8000 - 1460, wantTruncated: true, wantBaseRows: 1460, wantBasePlayers: 40},
		// playerAuras (2000): one member with 1,991 rows 1.9.5 keeps; its
		// 1,992 spells leave room for 8 new ones, which binds first.
		{name: "playerAuras", players: 1, snapshot: 30, listed: -1, buffs: 1990, pairs: 1, wantFresh: 8, wantTruncated: true, wantBaseRows: 1991, wantBasePlayers: 1},
		// spells (2000): 1,992 spells 1.9.5 keeps (1,990 event buffs, two ticked rows).
		{name: "spells", players: 10, snapshot: 30, listed: -1, buffs: 199, pairs: 1, distinct: true, wantFresh: 10 * 8, wantTruncated: true, wantBaseRows: 2000, wantBasePlayers: 10},
		// totalIntervals (20000): 19,840 intervals 1.9.5 keeps, one more per candidate.
		{name: "totalIntervals", players: 40, snapshot: 5, listed: -1, buffs: 24, pairs: 20, enemies: 3, debuffs: 10, wantFresh: 160, wantTruncated: true, wantBaseRows: 40*25 + 30, wantBasePlayers: 40},
		// players (40): a 41st, quiet member's group weighs least for 1.9.5,
		// though its snapshot lists six catalogue ids the others do not.
		{name: "players", players: 41, snapshot: 6, listed: 0, buffs: 1, pairs: 1, quiet: 1, wantFresh: 40, wantTruncated: true, wantBaseRows: 40 * 2, wantBasePlayers: 40, baseCuts: 1},
	}
}

// TestRetentionBaseRowsKeptAtEveryCap is the property over the fixtures: the
// rows (content included), spells, players and cells the 1.9.5 writer keeps
// equal the head's non-snapshot rows exactly; only snapshot-only rows of the
// wider id set are added, in the room each cap leaves, and in a fixed order.
func TestRetentionBaseRowsKeptAtEveryCap(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	for _, l := range retentionLoads() {
		t.Run(l.name, func(t *testing.T) {
			head, base := retentionWriters(t, l.snapshot)
			n, f := retentionFight(l)
			hd := retentionWrite(t, head, n, f)
			bd := retentionWrite(t, base, n, f)
			b := retentionResolve(bd)
			if len(b.rows) != l.wantBaseRows || len(b.players) != l.wantBasePlayers || bd.Truncated != (l.baseCuts > 0) {
				t.Fatalf("fixture: 1.9.5 keeps %d rows of %d players truncated=%v; want %d of %d", len(b.rows), len(b.players), bd.Truncated, l.wantBaseRows, l.wantBasePlayers)
			}
			fresh := assertRetention(t, hd, bd)
			h := retentionResolve(hd)
			t.Logf("%s: 1.9.5 rows %d, head rows %d (snapshot-only %d), intervals %d, spells %d, truncated=%v", l.name, len(b.rows), len(h.rows), fresh, h.intervals, len(hd.Spells), hd.Truncated)
			if fresh != l.wantFresh || hd.Truncated != l.wantTruncated {
				t.Errorf("snapshot-only rows %d truncated=%v; want %d truncated=%v", fresh, hd.Truncated, l.wantFresh, l.wantTruncated)
			}
			again := retentionWrite(t, head, n, f)
			if !reflect.DeepEqual(again, hd) {
				t.Error("the head writer is not deterministic")
			}
		})
	}
}

// Within the snapshot-only rows the order is fixed: equal rows go by night
// player order, then spell id, so at the totalAuras cap the last members'
// highest ids are the ones left out.
func TestRetentionSnapshotOnlyOrderIsFixed(t *testing.T) {
	l := retentionLoads()[1]
	head, _ := retentionWriters(t, l.snapshot)
	n, f := retentionFight(l)
	d := retentionWrite(t, head, n, f)
	h := retentionResolve(d)
	var all []string
	for p := range l.players {
		for _, id := range append([]int64{9003}, func() (ids []int64) {
			for k := range l.snapshot {
				ids = append(ids, int64(retentionFirstID+k))
			}
			return
		}()...) {
			all = append(all, fmt.Sprintf("p%d/%d/BUFF", p, id))
		}
	}
	keep := l.wantFresh
	for i, key := range all {
		if _, ok := h.rows[key]; ok != (i < keep) {
			t.Fatalf("snapshot-only row %s (rank %d of %d) kept=%v; want the first %d in player, id order", key, i, len(all), ok, keep)
		}
	}
}

// TestRetentionExistingEventRowsSurviveSynthetic is the reviewer's over-budget case
// with synthetic ids: 40 members with full snapshots and 28 event buffs each
// plus 30 enemies, at the shipping caps. 1.9.5 keeps 1,160/1,160 player event
// and ticked rows and 300/300 enemy rows untruncated; every one survives
// unchanged and only snapshot-only rows are left out.
func TestRetentionExistingEventRowsSurviveSynthetic(t *testing.T) {
	l := retentionLoads()[1]
	head, base := retentionWriters(t, l.snapshot)
	n, f := retentionFight(l)
	hd := retentionWrite(t, head, n, f)
	bd := retentionWrite(t, base, n, f)
	if bd.Truncated {
		t.Fatal("fixture: 1.9.5 clipped the fight itself")
	}
	playerRows, enemyRows := 0, 0
	h, b := retentionResolve(hd), retentionResolve(bd)
	for key, row := range b.rows {
		if got, ok := h.rows[key]; ok && reflect.DeepEqual(got, row) {
			if row.Owner[0] == 'p' {
				playerRows++
			} else {
				enemyRows++
			}
		}
	}
	if playerRows != 40*29 || enemyRows != 300 {
		t.Fatalf("1.9.5 rows kept unchanged: players %d/%d enemies %d/300", playerRows, 40*29, enemyRows)
	}
	if !hd.Truncated || len(h.rows) != 8000 {
		t.Fatalf("rows %d truncated=%v; want the 8000 cap filled with snapshot-only rows and truncated", len(h.rows), hd.Truncated)
	}
}
