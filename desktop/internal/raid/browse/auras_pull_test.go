package browse

import (
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// pullCatalogue names a flask (20), two foods sharing one Well Fed aura (21,
// a neutral "Food buff" row),
// a retired elixir (22), a weapon item that also lists an aura id (23), an
// elixir whose aura an event names (24), an item sharing a list row's aura
// (13) and an item with no usable name (25), which cannot name a row.
func pullCatalogue() []cfg.PrepItem {
	return []cfg.PrepItem{
		{ItemID: 1, Name: "Synthetic Flask Item", Category: "flask", AuraIDs: []int64{20}},
		{ItemID: 2, Name: "Synthetic Stew", Category: "food", AuraIDs: []int64{21}},
		{ItemID: 3, Name: "Synthetic Bread", Category: "food", AuraIDs: []int64{21}},
		{ItemID: 4, Name: "Synthetic Retired Elixir", Category: "elixir", AuraIDs: []int64{22}, Retired: true},
		{ItemID: 5, Name: "Synthetic Oil", Category: "weapon", AuraIDs: []int64{23}, TempEnchantIDs: []int64{9}},
		{ItemID: 6, Name: "Synthetic Elixir Item", Category: "elixir", AuraIDs: []int64{24}},
		{ItemID: 7, Name: "A Catalogue Scroll", Category: "scroll", AuraIDs: []int64{13}},
		{ItemID: 8, Name: "", Category: "flask", AuraIDs: []int64{25}},
	}
}

func pullSnapshot(id string, at int64, ids ...int64) model.Event {
	info := &model.Combatant{PlayerID: id}
	for _, s := range ids {
		info.Auras = append(info.Auras, model.Aura{CasterID: id, SpellID: s, Stacks: 1})
	}
	return model.Event{TimeMs: at, Kind: model.CombatantInfo, Info: info}
}

func pullSpellName(d auraDocTest, id int64) (string, bool) {
	for _, s := range d.Spells {
		if s[0] == float64(id) && s[2] == "BUFF" {
			return s[1].(string), true
		}
	}
	return "", false
}

// A buff already on at the pull (flask, food, an unticked list row, a raid
// buff) with no aura event in the fight is written as an open-at-start row
// from the snapshot alone; retired and weapon catalogue items and ids in
// neither list nor catalogue write nothing.
func TestAurasPullSnapshotWritesIDSetRows(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	named := auraEvent(f.StartMs+4000, model.AuraRemoved, p, 24)
	named.Src, named.SpellName = p, "Event Name" // the snapshot's caster
	f.Events = []model.Event{
		pullSnapshot(p.ID, f.StartMs, 10, 13, 14, 15, 20, 21, 22, 23, 24, 25, 99),
		named,
		{TimeMs: f.EndMs, Kind: model.CastSuccess, Src: p, Dst: p, SpellID: 98, SpellName: "Synthetic Cast"},
	}
	w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
		{SpellID: 10, Name: "Synthetic Flask", Category: "flask", Evidence: "synthetic", Ticked: true},
		{SpellID: 13, Name: "Synthetic Scroll", Category: "scroll", Evidence: "synthetic", Ticked: false},
	}, RaidBuffs: []AuraSpell{
		{SpellID: 14, Name: "Synthetic Raid Buff", Category: "class", Evidence: "synthetic", Ticked: true},
		{SpellID: 15, Name: "Synthetic Unticked Raid Buff", Category: "class", Evidence: "synthetic", Ticked: false},
	}, Catalogue: pullCatalogue()})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := writeAuraTest(t, w, n, f)
	for _, id := range []int64{10, 13, 14, 15, 20, 21} {
		row, ok := r3Row(d, id)
		if !ok || !row.OpenAtStart || row.Applications != 0 || !reflect.DeepEqual(row.Intervals, []int64{0, 10000}) {
			t.Errorf("snapshot buff %d: row %+v ok=%v; want open at start, 0 applications, [0 10000]", id, row, ok)
		}
	}
	if row, ok := r3Row(d, 24); !ok || !row.OpenAtStart || !reflect.DeepEqual(row.Intervals, []int64{0, 4000}) {
		t.Errorf("snapshot buff removed later: row %+v ok=%v; want [0 4000]", row, ok)
	}
	for _, id := range []int64{22, 23, 25, 99} {
		if _, ok := r3Row(d, id); ok {
			t.Errorf("snapshot aura %d outside the id set wrote a row", id)
		}
		if _, ok := pullSpellName(d, id); ok {
			t.Errorf("snapshot aura %d outside the id set added a spell", id)
		}
	}
	for id, want := range map[int64]string{13: "Synthetic Scroll", 15: "Synthetic Unticked Raid Buff", 20: "Synthetic Flask Item", 21: "Food buff", 24: "Event Name"} {
		if got, _ := pullSpellName(d, id); got != want {
			t.Errorf("spell %d named %q, want %q", id, got, want)
		}
	}
}

// Rows come only from a member's own snapshot: an outsider's snapshot of a
// catalogue buff writes nothing, and a writer built with no catalogue treats a
// catalogue id as an id outside the set.
func TestAurasPullSnapshotNeedsMemberAndCatalogue(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	outsider := mt.Player("Example Outsider")
	f.Events = []model.Event{pullSnapshot(outsider.ID, f.StartMs, 20), pullSnapshot(p.ID, f.StartMs, 21)}
	d, _ := writeAuraTest(t, Auras{}, n, f)
	if len(d.Players[0].Auras) != 0 || len(d.Spells) != 0 {
		t.Fatalf("no catalogue: rows %+v spells %v; want none", d.Players[0].Auras, d.Spells)
	}
	w, err := NewAuras(AuraConfig{Catalogue: pullCatalogue()})
	if err != nil {
		t.Fatal(err)
	}
	d, _ = writeAuraTest(t, w, n, f)
	if _, ok := r3Row(d, 21); !ok || len(d.Players[0].Auras) != 1 || len(d.Spells) != 1 {
		t.Fatalf("rows %+v spells %v; want the member's food row only", d.Players[0].Auras, d.Spells)
	}
}

// The writer owns its id set: editing the catalogue it was built from (ids,
// names, retired flags) afterwards changes no row or name.
func TestAurasPullSnapshotCatalogueIsDetached(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	f.Events = []model.Event{pullSnapshot(p.ID, f.StartMs, 20, 21, 77)}
	catalogue := pullCatalogue()
	w, err := NewAuras(AuraConfig{Catalogue: catalogue})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := writeAuraTest(t, w, n, f)
	catalogue[0].AuraIDs[0], catalogue[0].Name = 77, "Edited Name"
	catalogue[1].Retired, catalogue[2].Retired = true, true
	after, _ := writeAuraTest(t, w, n, f)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("rows moved with the caller's catalogue:\nbefore %+v\nafter  %+v", before, after)
	}
	if _, ok := r3Row(after, 77); ok {
		t.Fatal("an id added to the caller's catalogue after construction wrote a row")
	}
}

type pullCell struct {
	Player   int
	Category string
	Spell    any
	State    string
}
type pullCoverage struct {
	Spell    any
	Have, Of int
	Missing  []int
}

// pullCells resolves the cells' spell indices to (id, kind), so a moved index
// is not a change and a different spell is.
func pullCells(d auraDocTest) ([]pullCell, []pullCoverage) {
	resolve := func(s int) any { return [2]any{d.Spells[s][0], d.Spells[s][2]} }
	cells := []pullCell{}
	for _, c := range d.Consumables {
		cell := pullCell{c.Player, c.Category, nil, c.State}
		if c.Spell != nil {
			cell.Spell = resolve(*c.Spell)
		}
		cells = append(cells, cell)
	}
	coverage := []pullCoverage{}
	for _, r := range d.RaidBuffs {
		coverage = append(coverage, pullCoverage{resolve(r.Spell), r.Have, r.Of, r.Missing})
	}
	return cells, coverage
}

// The pack's own consumables and raid-buff cells come from the ticked rows
// only: the extra snapshot rows (unticked list rows, catalogue buffs) leave
// every cell's spell, state and counts as a ticked-only snapshot gives them.
func TestAurasPullSnapshotKeepsTickedCells(t *testing.T) {
	n, f := auraFixture()
	p, other := n.Players[0], mt.Player("Example Birch")
	n.Players = append(n.Players, other)
	f.Players = append(f.Players, other)
	end := model.Event{TimeMs: f.EndMs, Kind: model.CastSuccess, Src: p, Dst: p, SpellID: 98, SpellName: "Synthetic Cast"}
	// Before this change only the ticked ids (10, 14) of a snapshot counted.
	f.Events = []model.Event{pullSnapshot(p.ID, f.StartMs, 10, 14), pullSnapshot(other.ID, f.StartMs), end}
	without, _ := writeAuraTest(t, r3Config(t), n, f)
	f.Events = []model.Event{
		pullSnapshot(p.ID, f.StartMs, 10, 13, 14, 20, 21),
		pullSnapshot(other.ID, f.StartMs, 13, 20, 21, 24),
		end,
	}
	with, _ := writeAuraTest(t, r3Config(t, pullCatalogue()...), n, f)
	if len(with.Spells) <= len(without.Spells) {
		t.Fatalf("spells %d with the catalogue, %d without; the catalogue added no row", len(with.Spells), len(without.Spells))
	}
	cellsWithout, coverageWithout := pullCells(without)
	cellsWith, coverageWith := pullCells(with)
	if !reflect.DeepEqual(cellsWith, cellsWithout) || !reflect.DeepEqual(coverageWith, coverageWithout) {
		t.Fatalf("cells moved:\nwith    %+v %+v\nwithout %+v %+v", cellsWith, coverageWith, cellsWithout, coverageWithout)
	}
	if r3State(with, "flask") != "active" || len(with.RaidBuffs) != 1 || with.RaidBuffs[0].Have != 1 || with.RaidBuffs[0].Of != 2 {
		t.Fatalf("ticked cells %+v / %+v; want flask active and raid buff 1 of 2", with.Consumables, with.RaidBuffs)
	}
}

// sharedCatalogue: two foods sharing one Well Fed aura (31), two elixirs
// sharing one aura (32), a food and an elixir sharing one aura (33), a flask
// and a scroll that each name their own aura (34, 35), an item sharing a
// browse-list row's aura with a second item (36), and an item listed twice
// under one name (37).
func sharedCatalogue() []cfg.PrepItem {
	return []cfg.PrepItem{
		{ItemID: 1, Name: "Synthetic Bread", Category: "food", AuraIDs: []int64{31}},
		{ItemID: 2, Name: "Synthetic Stew", Category: "food", AuraIDs: []int64{31}},
		{ItemID: 3, Name: "Synthetic Elixir A", Category: "elixir", AuraIDs: []int64{32}},
		{ItemID: 4, Name: "Synthetic Elixir B", Category: "elixir", AuraIDs: []int64{32}},
		{ItemID: 5, Name: "Synthetic Snack", Category: "food", AuraIDs: []int64{33}},
		{ItemID: 6, Name: "Synthetic Tonic", Category: "elixir", AuraIDs: []int64{33}},
		{ItemID: 7, Name: "Synthetic Flask", Category: "flask", AuraIDs: []int64{34}},
		{ItemID: 8, Name: "Synthetic Scroll", Category: "scroll", AuraIDs: []int64{35}},
		{ItemID: 9, Name: "Synthetic Fish", Category: "food", AuraIDs: []int64{36}},
		{ItemID: 10, Name: "Synthetic Roast", Category: "food", AuraIDs: []int64{36}},
		{ItemID: 11, Name: "Synthetic Potion", Category: "potion", AuraIDs: []int64{37}},
		{ItemID: 12, Name: "Synthetic Potion", Category: "potion", AuraIDs: []int64{37}},
	}
}

// A snapshot-only row whose aura several catalogue items with different
// names share cannot tell which item the player used, so it takes a neutral
// name for the items' category ("Consumable buff" across categories); an id
// with one item name keeps it, a browse-list row's name still wins, and the
// result is the same in the catalogue's given and reversed order (a first-
// or last-wins choice would name a food the player did not eat).
func TestAurasPullSnapshotSharedAuraTakesNeutralName(t *testing.T) {
	want := map[int64]string{
		31: "Food buff", 32: "Elixir buff", 33: "Consumable buff",
		34: "Synthetic Flask", 35: "Synthetic Scroll", 36: "Synthetic List Food", 37: "Synthetic Potion",
	}
	for _, reversed := range []bool{false, true} {
		catalogue := sharedCatalogue()
		if reversed {
			slices.Reverse(catalogue)
		}
		n, f := auraFixture()
		p := n.Players[0]
		f.Events = []model.Event{
			pullSnapshot(p.ID, f.StartMs, 31, 32, 33, 34, 35, 36, 37),
			{TimeMs: f.EndMs, Kind: model.CastSuccess, Src: p, Dst: p, SpellID: 98, SpellName: "Synthetic Cast"},
		}
		w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
			{SpellID: 36, Name: "Synthetic List Food", Category: "other", Evidence: "synthetic", Ticked: false},
		}, Catalogue: catalogue})
		if err != nil {
			t.Fatal(err)
		}
		d, _ := writeAuraTest(t, w, n, f)
		for id, name := range want {
			if got, ok := pullSpellName(d, id); !ok || got != name {
				t.Errorf("reversed=%v: spell %d named %q (ok=%v), want %q", reversed, id, got, ok, name)
			}
		}
	}
}
