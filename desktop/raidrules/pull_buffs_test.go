package raidrules

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// pullRules are the embedded rules (the catalogue the auras writer is built
// from) and the embedded rules with the site's shared hosted document laid
// over them (the same loader the app uses for a downloaded revision), whose
// catalogue the writer must ignore.
func pullRules(t *testing.T) (embeddedConfig, hosted cfg.Config) {
	t.Helper()
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		t.Fatal(err)
	}
	e, err := cfg.LoadFS(root)
	if err != nil {
		t.Fatal(err)
	}
	h, err := checkRules(rulesGolden(t))
	if err != nil {
		t.Fatal(err)
	}
	if !h.RulesSource().Hosted || e.RulesSource().Hosted {
		t.Fatal("rule sources are not embedded and hosted")
	}
	return e.Snapshot(), h.Snapshot()
}

// catalogueAuraIDs are the aura ids of every catalogue item that is neither
// retired nor a weapon buff, by category.
func catalogueAuraIDs(c cfg.Config) map[string]map[int64]bool {
	byCategory := map[string]map[int64]bool{}
	for _, it := range c.PrepRules.Catalogue {
		if it.Retired || it.Category == "weapon" {
			continue
		}
		for _, id := range it.AuraIDs {
			if byCategory[it.Category] == nil {
				byCategory[it.Category] = map[int64]bool{}
			}
			byCategory[it.Category][id] = true
		}
	}
	return byCategory
}

// pullIDs is the id set the ruling names: every row of the two browse lists
// (ticked or not) and the aura ids of every EMBEDDED catalogue item that is
// neither retired nor a weapon buff. byCategory counts the catalogue's ids.
func pullIDs(t *testing.T) (union map[int64]bool, byCategory map[string]map[int64]bool, lists int) {
	t.Helper()
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		t.Fatal(err)
	}
	config, err := browse.LoadAuraConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	union = map[int64]bool{}
	for _, group := range [][]browse.AuraSpell{config.Consumables, config.RaidBuffs} {
		for _, r := range group {
			union[r.SpellID] = true
			lists++
		}
	}
	embeddedConfig, _ := pullRules(t)
	byCategory = catalogueAuraIDs(embeddedConfig)
	for _, ids := range byCategory {
		for id := range ids {
			union[id] = true
		}
	}
	return union, byCategory, lists
}

type pullDoc struct {
	Spells  [][]any `json:"spells"`
	Players []struct {
		Player int `json:"player"`
		Auras  []struct {
			Spell        int     `json:"spell"`
			Applications int     `json:"applications"`
			OpenAtStart  bool    `json:"openAtStart"`
			Intervals    []int64 `json:"intervals"`
		} `json:"auras"`
	} `json:"players"`
	Truncated bool `json:"truncated"`
}

// pullFight is one boss pull of n synthetic players whose COMBATANT_INFO
// snapshots list ids, and nothing else happens.
func pullFight(n int, ids []int64) (browse.Night, model.Fight) {
	f := model.Fight{ID: "start:1", StartMs: 1000, EndMs: 61000, Boss: true}
	for i := range n {
		p := model.Actor{ID: fmt.Sprintf("Player-8888-%08X", i+1), Name: fmt.Sprintf("Synthetic%d-Example", i+1), Flags: 0x514}
		f.Players = append(f.Players, p)
		info := &model.Combatant{PlayerID: p.ID}
		for _, id := range ids {
			info.Auras = append(info.Auras, model.Aura{CasterID: p.ID, SpellID: id, Stacks: 1})
		}
		f.Events = append(f.Events, model.Event{TimeMs: f.StartMs, Kind: model.CombatantInfo, Info: info})
	}
	f.Events = append(f.Events, model.Event{TimeMs: f.EndMs, Kind: model.CastSuccess, Src: f.Players[0], Dst: f.Players[0], SpellID: 99, SpellName: "Synthetic Cast"})
	return browse.Night{Players: f.Players}, f
}

func writePull(t *testing.T, night browse.Night, f model.Fight) (pullDoc, map[string]any) {
	t.Helper()
	w, err := Auras()
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(night, []model.Fight{f})
	if err != nil || len(out) != 1 {
		t.Fatalf("auras writer: %d objects, %v", len(out), err)
	}
	b, err := result.Canonical(out[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	var d pullDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d, out[0].Value
}

// The owner's check: consumable-spells.json has no flask or food row, so
// flasks and Well Fed must come from the embedded catalogue. A pull snapshot
// listing every embedded flask and food aura id, plus every live flask and
// food id of the shared hosted document, gets an open-at-start row for each
// embedded id and none for an id only the hosted catalogue names: the id set
// is the embedded one whichever revision scored the night.
func TestPullBuffsCoverEveryCatalogueFlaskAndFood(t *testing.T) {
	union, byCategory, lists := pullIDs(t)
	flasks, food := byCategory["flask"], byCategory["food"]
	if len(flasks) == 0 || len(food) == 0 {
		t.Fatalf("embedded catalogue names %d flask and %d food aura ids; the check needs both", len(flasks), len(food))
	}
	_, hosted := pullRules(t)
	hostedByCategory := catalogueAuraIDs(hosted)
	var ids []int64
	hostedOnly := map[int64]bool{}
	for _, set := range []map[int64]bool{flasks, food, hostedByCategory["flask"], hostedByCategory["food"]} {
		for id := range set {
			ids = append(ids, id)
			if !union[id] {
				hostedOnly[id] = true
			}
		}
	}
	if len(hostedOnly) == 0 {
		t.Fatal("the hosted document names no flask or food id outside the embedded set; the independence check needs one")
	}
	night, f := pullFight(1, ids)
	d, _ := writePull(t, night, f)
	rows := map[int64]bool{}
	for _, p := range d.Players {
		for _, a := range p.Auras {
			if a.OpenAtStart && a.Applications == 0 && d.Spells[a.Spell][2] == "BUFF" {
				rows[int64(d.Spells[a.Spell][0].(float64))] = true
			}
		}
	}
	missingFlask, missingFood, hostedRows := 0, 0, 0
	for id := range flasks {
		if !rows[id] {
			missingFlask++
			t.Errorf("flask aura %d has no open-at-start row", id)
		}
	}
	for id := range food {
		if !rows[id] {
			missingFood++
			t.Errorf("food aura %d has no open-at-start row", id)
		}
	}
	for id := range hostedOnly {
		if rows[id] {
			hostedRows++
			t.Errorf("hosted-only aura %d wrote a row", id)
		}
	}
	t.Logf("embedded id set %d (browse list rows %d, catalogue aura ids %d); flask aura ids %d covered %d; food (Well Fed) aura ids %d covered %d; hosted-only flask/food ids %d with rows %d", len(union), lists, catalogueIDs(byCategory), len(flasks), len(flasks)-missingFlask, len(food), len(food)-missingFood, len(hostedOnly), hostedRows)
}

// The embedded catalogue's shared auras: every aura id that two or more live
// items with different names list is named neutrally in a written row unless
// a browse-list row names it, and every other catalogue id keeps its one
// item name. The count and the neutral names are logged.
func TestPullBuffsSharedEmbeddedAurasTakeNeutralNames(t *testing.T) {
	union, _, _ := pullIDs(t)
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		t.Fatal(err)
	}
	lists, err := browse.LoadAuraConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[int64]string{}
	for _, group := range [][]browse.AuraSpell{lists.Consumables, lists.RaidBuffs} {
		for _, r := range group {
			listed[r.SpellID] = r.Name
		}
	}
	embeddedConfig, _ := pullRules(t)
	names := map[int64]map[string]bool{}
	for _, it := range embeddedConfig.PrepRules.Catalogue {
		if it.Retired || it.Category == "weapon" {
			continue
		}
		for _, id := range it.AuraIDs {
			if names[id] == nil {
				names[id] = map[string]bool{}
			}
			names[id][it.Name] = true
		}
	}
	var ids []int64
	for id := range union {
		ids = append(ids, id)
	}
	night, f := pullFight(1, ids)
	d, _ := writePull(t, night, f)
	written := map[int64]string{}
	for _, s := range d.Spells {
		if s[2] == "BUFF" {
			written[int64(s[0].(float64))] = s[1].(string)
		}
	}
	neutral := map[string]bool{"Flask buff": true, "Elixir buff": true, "Food buff": true, "Potion buff": true, "Scroll buff": true, "Other buff": true, "Consumable buff": true}
	shared, byList := 0, 0
	used := map[string]int{}
	for id, set := range names {
		got := written[id]
		switch {
		case listed[id] != "":
			if got != listed[id] {
				t.Errorf("aura %d: named %q, want the list's %q", id, got, listed[id])
			}
			if len(set) > 1 {
				shared++
				byList++
			}
		case len(set) > 1:
			shared++
			used[got]++
			if !neutral[got] {
				t.Errorf("aura %d shared by %d item names: named %q, want a neutral name", id, len(set), got)
			}
		default:
			if !set[got] {
				t.Errorf("aura %d: named %q, want its one item name", id, got)
			}
		}
	}
	t.Logf("embedded catalogue: %d aura ids shared by 2+ item names (%d named by a browse-list row); neutral names written: %v", shared, byList, used)
}

func catalogueIDs(byCategory map[string]map[int64]bool) int {
	all := map[int64]bool{}
	for _, ids := range byCategory {
		for id := range ids {
			all[id] = true
		}
	}
	return len(all)
}

// aurasLimits reads the site's count caps from the writer's schema and the
// part byte caps (JSON and gzip) from its limits.
func aurasLimits(t *testing.T) map[string]int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", "raid", "browse", "schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema map[string]struct {
		Fields map[string]struct {
			Max *int `json:"max"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for k, v := range schema["aurasLimits"].Fields {
		out[k] = *v.Max
	}
	b, err = os.ReadFile(filepath.Join("..", "internal", "raid", "browse", "limits.json"))
	if err != nil {
		t.Fatal(err)
	}
	var limits struct{ ExtraJSONBytes, SliceBytes int }
	if err := json.Unmarshal(b, &limits); err != nil {
		t.Fatal(err)
	}
	out["jsonBytes"], out["gzipBytes"] = limits.ExtraJSONBytes, limits.SliceBytes
	for _, k := range []string{"totalAuras", "playerAuras", "totalIntervals", "spells", "jsonBytes", "gzipBytes"} {
		if out[k] == 0 {
			t.Fatalf("schema has no aurasLimits.%s", k)
		}
	}
	return out
}

// busyLoad adds, per player, 17 more buffs from aura events with 4 intervals
// each (above the busiest private 10-player pull, 16.4 rows per player) and
// 30 enemies with 10 debuffs of 4 intervals each.
func busyLoad(f *model.Fight) { busyLoadBuffs(f, 17) }

// busyLoadBuffs is busyLoad with buffs event buffs per player.
func busyLoadBuffs(f *model.Fight, buffs int) {
	at := func(ms int64) int64 { return f.StartMs + ms }
	for _, p := range f.Players {
		for b := range buffs {
			id := int64(5000000 + b)
			for k := range 4 {
				f.Events = append(f.Events,
					model.Event{TimeMs: at(int64(k)*14000 + 1000), Kind: model.AuraApplied, Src: p, Dst: p, SpellID: id, SpellName: "Synthetic Proc", AuraType: "BUFF"},
					model.Event{TimeMs: at(int64(k)*14000 + 9000), Kind: model.AuraRemoved, Src: p, Dst: p, SpellID: id, SpellName: "Synthetic Proc", AuraType: "BUFF"})
			}
		}
	}
	for e := range 30 {
		enemy := model.Actor{ID: fmt.Sprintf("Creature-0-1-99-1-%d-%08X", 7000+e, e+1), Name: fmt.Sprintf("Synthetic Enemy %d", e), Flags: 0xa48}
		for b := range 10 {
			id := int64(6000000 + b)
			for k := range 4 {
				f.Events = append(f.Events,
					model.Event{TimeMs: at(int64(k)*14000 + 2000), Kind: model.AuraApplied, Src: f.Players[0], Dst: enemy, SpellID: id, SpellName: "Synthetic Debuff", AuraType: "DEBUFF"},
					model.Event{TimeMs: at(int64(k)*14000 + 8000), Kind: model.AuraRemoved, Src: f.Players[0], Dst: enemy, SpellID: id, SpellName: "Synthetic Debuff", AuraType: "DEBUFF"})
			}
		}
	}
}

// fullSnapshotFight is the 40-player boss pull whose every snapshot lists
// the whole embedded id set, with buffs event buffs per player and 30 enemies
// when buffs > 0.
func fullSnapshotFight(t *testing.T, buffs int) (browse.Night, model.Fight, map[int64]bool, []int64) {
	t.Helper()
	union, _, _ := pullIDs(t)
	var ids []int64
	for id := range union {
		ids = append(ids, id)
	}
	night, f := pullFight(40, ids)
	if buffs > 0 {
		busyLoadBuffs(&f, buffs)
	}
	return night, f, union, ids
}

// pullCounts counts a written fight's rows: player rows of an event buff
// (applications > 0), snapshot rows (an id-set buff open at the start with
// no application), enemy rows, and intervals.
type pullCounts struct{ eventRows, snapshotRows, enemyRows, rows, most, intervals int }

func countPull(d pullDoc, value map[string]any, union map[int64]bool) pullCounts {
	var c pullCounts
	for _, p := range d.Players {
		c.rows += len(p.Auras)
		c.most = max(c.most, len(p.Auras))
		for _, a := range p.Auras {
			c.intervals += len(a.Intervals) / 2
			switch {
			case a.Applications > 0:
				c.eventRows++
			case union[int64(d.Spells[a.Spell][0].(float64))] && a.OpenAtStart:
				c.snapshotRows++
			}
		}
	}
	if enemies, ok := value["enemies"].([]any); ok {
		for _, e := range enemies {
			for _, a := range e.(map[string]any)["auras"].([]any) {
				c.enemyRows++
				pairs, _ := a.(map[string]any)["intervals"].([]any)
				c.intervals += len(pairs) / 2
			}
		}
	}
	return c
}

// A 40-player boss pull where every snapshot lists the whole id set stays
// inside the site's count caps and the part byte caps with nothing clipped,
// and so does the busy fight with 17 event buffs per player and 30 enemies
// on top: every event row and every snapshot row is written, untruncated.
func TestPullBuffsFortyPlayerFullSnapshotsFitCaps(t *testing.T) {
	caps := aurasLimits(t)
	for _, busy := range []bool{false, true} {
		t.Run(fmt.Sprintf("busy=%v", busy), func(t *testing.T) {
			buffs, enemyRows := 0, 0
			if busy {
				buffs, enemyRows = 17, 300
			}
			night, f, union, ids := fullSnapshotFight(t, buffs)
			d, value := writePull(t, night, f)
			c := countPull(d, value, union)
			jsonBytes, gzipBytes, err := browse.EventPartSize(value)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("busy=%v: 40 players x %d ids: player rows %d (event %d, snapshot %d) + enemy rows %d = %d (totalAuras cap %d), most per player %d (cap %d), intervals %d (cap %d), spells %d (cap %d), JSON %d bytes (cap %d), gzip %d bytes (cap %d), truncated=%v",
				busy, len(ids), c.rows, c.eventRows, c.snapshotRows, c.enemyRows, c.rows+c.enemyRows, caps["totalAuras"], c.most, caps["playerAuras"], c.intervals, caps["totalIntervals"], len(d.Spells), caps["spells"], jsonBytes, caps["jsonBytes"], gzipBytes, caps["gzipBytes"], d.Truncated)
			if len(d.Players) != 40 || c.snapshotRows != 40*len(ids) || c.eventRows != 40*buffs || c.enemyRows != enemyRows || c.rows != c.eventRows+c.snapshotRows {
				t.Fatalf("rows: event %d (want %d), snapshot %d (want %d), enemy %d (want %d), other %d", c.eventRows, 40*buffs, c.snapshotRows, 40*len(ids), c.enemyRows, enemyRows, c.rows-c.eventRows-c.snapshotRows)
			}
			if c.rows+c.enemyRows > caps["totalAuras"] || c.most > caps["playerAuras"] || c.intervals > caps["totalIntervals"] || len(d.Spells) > caps["spells"] || jsonBytes > caps["jsonBytes"] || gzipBytes > caps["gzipBytes"] {
				t.Fatal("the written object exceeds a cap")
			}
			if d.Truncated {
				t.Fatal("an in-budget fight was clipped")
			}
		})
	}
}

// pullRows resolves each written row to its owner and spell, with its
// content, so a moved spell index is not a change and other content is.
func pullRows(t *testing.T, value map[string]any) map[string]string {
	t.Helper()
	spells := value["spells"].([]any)
	out := map[string]string{}
	add := func(owner string, rows []any) {
		for _, r := range rows {
			row := map[string]any{}
			for k, v := range r.(map[string]any) {
				row[k] = v
			}
			s := spells[row["spell"].(int)].([]any)
			delete(row, "spell")
			b, err := result.Canonical(row)
			if err != nil {
				t.Fatal(err)
			}
			out[fmt.Sprintf("%s/%v/%v", owner, s[0], s[2])] = string(b)
		}
	}
	for _, p := range value["players"].([]any) {
		g := p.(map[string]any)
		add(fmt.Sprintf("p%d", g["player"]), g["auras"].([]any))
	}
	for _, e := range value["enemies"].([]any) {
		g := e.(map[string]any)
		add("e"+g["name"].(string), g["auras"].([]any))
	}
	return out
}

// TestRetentionExistingEventRowsSurvive is the reviewer's over-budget case:
// the full-snapshot fight plus 11 short buffs per player (28 event buffs) at
// the shipping caps. 1.9.5 read no snapshot buff here (the embedded lists
// tick nothing), so its rows are the same fight's with the snapshots' aura
// lists emptied: 1,120 player event rows and 300 enemy rows, untruncated.
// All of them survive byte for byte; only snapshot rows are clipped, into
// the room the 8,000-row cap leaves.
func TestRetentionExistingEventRowsSurvive(t *testing.T) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		t.Fatal(err)
	}
	lists, err := browse.LoadAuraConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range append(lists.Consumables, lists.RaidBuffs...) {
		if r.Ticked {
			t.Fatalf("embedded row %d is ticked: 1.9.5 read its snapshot, so emptied snapshots are not 1.9.5's input", r.SpellID)
		}
	}
	caps := aurasLimits(t)
	night, f, union, ids := fullSnapshotFight(t, 28)
	d, value := writePull(t, night, f)
	bare := f
	bare.Events = nil
	for _, e := range f.Events {
		if e.Kind == model.CombatantInfo {
			info := *e.Info
			info.Auras = nil
			e.Info = &info
		}
		bare.Events = append(bare.Events, e)
	}
	bd, baseValue := writePull(t, night, bare)
	c, b := countPull(d, value, union), countPull(bd, baseValue, union)
	t.Logf("40 players x %d ids + 28 event buffs: 1.9.5 player event rows %d enemy rows %d truncated=%v; head player event rows %d enemy rows %d snapshot rows %d total %d (cap %d) truncated=%v",
		len(ids), b.eventRows, b.enemyRows, bd.Truncated, c.eventRows, c.enemyRows, c.snapshotRows, c.rows+c.enemyRows, caps["totalAuras"], d.Truncated)
	if b.eventRows != 1120 || b.enemyRows != 300 || b.snapshotRows != 0 || bd.Truncated {
		t.Fatalf("fixture: 1.9.5 rows event %d enemy %d snapshot %d truncated=%v", b.eventRows, b.enemyRows, b.snapshotRows, bd.Truncated)
	}
	head, base := pullRows(t, value), pullRows(t, baseValue)
	lost := 0
	for key, row := range base {
		if head[key] != row {
			lost++
		}
	}
	if lost > 0 || c.eventRows != 1120 || c.enemyRows != 300 {
		t.Fatalf("%d of %d rows 1.9.5 keeps were lost or changed: player event rows %d/1120, enemy rows %d/300", lost, len(base), c.eventRows, c.enemyRows)
	}
	if c.snapshotRows != caps["totalAuras"]-1420 || c.rows+c.enemyRows != caps["totalAuras"] || !d.Truncated {
		t.Fatalf("snapshot rows %d, total %d, truncated=%v; want the cap's room (%d) filled with snapshot rows and the fight truncated", c.snapshotRows, c.rows+c.enemyRows, d.Truncated, caps["totalAuras"]-1420)
	}
}
