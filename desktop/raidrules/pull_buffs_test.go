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

// pullRules are the two rule sets the auras lane can be given: the embedded
// rules alone, and the embedded rules with the site's shared hosted document
// laid over them (the same loader the app uses for a downloaded revision).
func pullRules(t *testing.T) map[string]cfg.Config {
	t.Helper()
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		t.Fatal(err)
	}
	embeddedConfig, err := cfg.LoadFS(root)
	if err != nil {
		t.Fatal(err)
	}
	hosted, err := checkRules(rulesGolden(t))
	if err != nil {
		t.Fatal(err)
	}
	if !hosted.RulesSource().Hosted || embeddedConfig.RulesSource().Hosted {
		t.Fatal("rule sources are not embedded and hosted")
	}
	return map[string]cfg.Config{"embedded": embeddedConfig.Snapshot(), "hosted": hosted.Snapshot()}
}

// pullIDs is the id set the design names: every row of the two browse lists
// (ticked or not) and the aura ids of every catalogue item that is neither
// retired nor a weapon buff. byCategory counts the catalogue's own ids.
func pullIDs(t *testing.T, c cfg.Config) (union map[int64]bool, byCategory map[string]map[int64]bool, lists int) {
	t.Helper()
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		t.Fatal(err)
	}
	config, err := browse.LoadAuraConfig(root)
	if err != nil {
		t.Fatal(err)
	}
	union, byCategory = map[int64]bool{}, map[string]map[int64]bool{}
	for _, group := range [][]browse.AuraSpell{config.Consumables, config.RaidBuffs} {
		for _, r := range group {
			union[r.SpellID] = true
			lists++
		}
	}
	for _, it := range c.PrepRules.Catalogue {
		if it.Retired || it.Category == "weapon" {
			continue
		}
		for _, id := range it.AuraIDs {
			union[id] = true
			if byCategory[it.Category] == nil {
				byCategory[it.Category] = map[int64]bool{}
			}
			byCategory[it.Category][id] = true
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

func writePull(t *testing.T, c cfg.Config, night browse.Night, f model.Fight) (pullDoc, map[string]any) {
	t.Helper()
	w, err := Auras()
	if err != nil {
		t.Fatal(err)
	}
	night.Catalogue = c.PrepRules.Catalogue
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
// flasks and Well Fed must come from the catalogue. A pull snapshot listing
// every flask and food aura id the active catalogue names gets an open-at-
// start row for each, with the embedded rules and with a hosted document.
func TestPullBuffsCoverEveryCatalogueFlaskAndFood(t *testing.T) {
	for source, c := range pullRules(t) {
		t.Run(source, func(t *testing.T) {
			union, byCategory, lists := pullIDs(t, c)
			flasks, food := byCategory["flask"], byCategory["food"]
			if len(flasks) == 0 || len(food) == 0 {
				t.Fatalf("%s catalogue names %d flask and %d food aura ids; the check needs both", source, len(flasks), len(food))
			}
			var ids []int64
			for id := range flasks {
				ids = append(ids, id)
			}
			for id := range food {
				ids = append(ids, id)
			}
			night, f := pullFight(1, ids)
			d, _ := writePull(t, c, night, f)
			rows := map[int64]bool{}
			for _, p := range d.Players {
				for _, a := range p.Auras {
					if a.OpenAtStart && a.Applications == 0 && d.Spells[a.Spell][2] == "BUFF" {
						rows[int64(d.Spells[a.Spell][0].(float64))] = true
					}
				}
			}
			missingFlask, missingFood := 0, 0
			for id := range flasks {
				if !rows[id] {
					missingFlask++
					t.Errorf("%s: flask aura %d has no open-at-start row", source, id)
				}
			}
			for id := range food {
				if !rows[id] {
					missingFood++
					t.Errorf("%s: food aura %d has no open-at-start row", source, id)
				}
			}
			t.Logf("%s: id set %d (browse list rows %d, catalogue aura ids %d); flask aura ids %d covered %d; food (Well Fed) aura ids %d covered %d", source, len(union), lists, catalogueIDs(byCategory), len(flasks), len(flasks)-missingFlask, len(food), len(food)-missingFood)
		})
	}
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
func busyLoad(f *model.Fight) {
	at := func(ms int64) int64 { return f.StartMs + ms }
	for _, p := range f.Players {
		for b := range 17 {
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

// A 40-player boss pull where every snapshot lists the whole id set stays
// inside the site's count caps and the part byte caps with nothing clipped.
// With a busy fight's event rows on top, every snapshot row still survives;
// whether the pack is marked truncated is logged.
func TestPullBuffsFortyPlayerFullSnapshotsFitCaps(t *testing.T) {
	caps := aurasLimits(t)
	for source, c := range pullRules(t) {
		for _, busy := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/busy=%v", source, busy), func(t *testing.T) {
				union, _, _ := pullIDs(t, c)
				var ids []int64
				for id := range union {
					ids = append(ids, id)
				}
				night, f := pullFight(40, ids)
				if busy {
					busyLoad(&f)
				}
				d, value := writePull(t, c, night, f)
				rows, intervals, most, snapshot := 0, 0, 0, 0
				for _, p := range d.Players {
					rows += len(p.Auras)
					most = max(most, len(p.Auras))
					for _, a := range p.Auras {
						intervals += len(a.Intervals) / 2
						if union[int64(d.Spells[a.Spell][0].(float64))] && a.OpenAtStart {
							snapshot++
						}
					}
				}
				enemyRows, enemyIntervals := 0, 0
				if enemies, ok := value["enemies"].([]any); ok {
					for _, e := range enemies {
						for _, a := range e.(map[string]any)["auras"].([]any) {
							enemyRows++
							pairs, _ := a.(map[string]any)["intervals"].([]any)
							enemyIntervals += len(pairs) / 2
						}
					}
				}
				jsonBytes, gzipBytes, err := browse.EventPartSize(value)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("%s busy=%v: 40 players x %d ids: player rows %d + enemy rows %d = %d (totalAuras cap %d), most per player %d (cap %d), intervals %d (cap %d), spells %d (cap %d), JSON %d bytes (cap %d), gzip %d bytes (cap %d), truncated=%v",
					source, busy, len(ids), rows, enemyRows, rows+enemyRows, caps["totalAuras"], most, caps["playerAuras"], intervals+enemyIntervals, caps["totalIntervals"], len(d.Spells), caps["spells"], jsonBytes, caps["jsonBytes"], gzipBytes, caps["gzipBytes"], d.Truncated)
				if len(d.Players) != 40 || snapshot != 40*len(ids) {
					t.Fatalf("%d snapshot rows for 40 x %d ids: some snapshot buff was not written or was clipped", snapshot, len(ids))
				}
				if rows+enemyRows > caps["totalAuras"] || most > caps["playerAuras"] || intervals+enemyIntervals > caps["totalIntervals"] || len(d.Spells) > caps["spells"] || jsonBytes > caps["jsonBytes"] || gzipBytes > caps["gzipBytes"] {
					t.Fatal("the written object exceeds a cap")
				}
				if !busy && d.Truncated {
					t.Fatal("full snapshots alone were clipped")
				}
			})
		}
	}
}
