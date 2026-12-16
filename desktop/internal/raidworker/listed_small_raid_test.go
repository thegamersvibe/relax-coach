package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// listingRules loads the shipped rules with instance id removed from
// instances.json (listed=false) or listed as the raid name (listed=true),
// whatever the shipped list says about it.
func listingRules(t *testing.T, id int64, name string, listed bool) cfg.Config {
	t.Helper()
	src, dir := "../../../rules/raid", t.TempDir()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if e.Name() == "instances.json" {
			var doc map[string]any
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			kept := []any{}
			for _, i := range doc["instances"].([]any) {
				if int64(i.(map[string]any)["id"].(float64)) != id {
					kept = append(kept, i)
				}
			}
			if listed {
				kept = append(kept, map[string]any{"id": id, "name": name, "kind": "raid", "source": "synthetic test listing"})
			}
			doc["instances"] = kept
			if b, err = json.MarshalIndent(doc, "", "  "); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := cfg.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return *c
}

// A one-minute boss pull naming instance at difficulty, with group members
// on the ENCOUNTER_START line.
func (l *clockLog) groupPull(start, id, instance, difficulty, group int64) {
	hit := append(fixture.Actor(l.p), fixture.Actor(l.boss)...)
	hit = append(hit, "900001", fixture.Text("Practice Bolt"), "0x4")
	hit = append(hit, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	hit = append(hit, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	swing := append(fixture.Actor(l.boss), fixture.Actor(l.p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	l.line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), fixture.Number(difficulty), fixture.Number(group), fixture.Number(instance))
	l.line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
	l.line(start+29000, "SPELL_DAMAGE", hit...)
	l.line(start+30000, "SWING_DAMAGE_LANDED", swing...)
	l.line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), fixture.Number(difficulty), fixture.Number(group), "1", "60000")
}

// A trash pull: the logger and one creature, no encounter lines.
func (l *clockLog) trashPull(start int64) {
	hit := append(fixture.Actor(l.p), fixture.Actor(l.boss)...)
	hit = append(hit, "900001", fixture.Text("Practice Bolt"), "0x4")
	hit = append(hit, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	hit = append(hit, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	l.line(start, "SPELL_DAMAGE", hit...)
	l.line(start+20000, "SPELL_DAMAGE", hit...)
}

// listingOutput is everything a log yields under c: the app's pages (night
// file bytes included), the server build and the worker's analyses.
type listingOutput struct {
	pages  []pipeline.Page
	nights []pipeline.Night
	runs   []byte
	kinds  []model.RunKind
}

func readListing(t *testing.T, raw []byte, c cfg.Config) listingOutput {
	t.Helper()
	var out listingOutput
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range pages {
		pages[i].BrowsePacks = nil
	}
	out.pages = pages
	if out.nights, err = pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{2}}); err != nil {
		t.Fatal(err)
	}
	for i := range out.nights {
		out.kinds = append(out.kinds, out.nights[i].Kind)
		out.nights[i].Packs = nil
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil {
		t.Fatal(err)
	}
	if out.runs, err = json.Marshal(runs); err != nil {
		t.Fatal(err)
	}
	return out
}

// How the log enters the raid: its zone line, or only its boss pull after
// leaving another instance (the listing gate), or only its boss pull in the
// open-world run that follows a header.
type entry string

const (
	zoneIn        entry = "zone_in"
	pullAfterExit entry = "pull_after_exit"
	pullOutdoor   entry = "pull_outdoor_after_header"
	// trashOnly zones in and never pulls a boss: no listed-raid notice.
	trashOnly entry = "trash_only"
)

func smallRaidLog(t *testing.T, instance int64, name string, group int64, how entry) []byte {
	l := newClockLog(t)
	l.header(0)
	switch how {
	case zoneIn, trashOnly:
		l.zone(1, instance, name, 9)
	case pullAfterExit:
		l.hall(1)
		l.zone(2, 0, "Synthetic Town", 0)
	case pullOutdoor:
		l.zone(1, 1, "Kalimdor", 0)
	}
	if how == trashOnly {
		l.trashPull(30000)
		l.trashPull(200000)
	} else {
		l.groupPull(30000, 700001, instance, 9, group)
		l.groupPull(200000, 700002, instance, 9, group)
	}
	l.zone(300000, 0, "Synthetic Town", 0)
	return l.b.Bytes()
}

// Listing a raid never makes a small group's run a raid night: a three-player
// Molten Core or Onyxia farm reads exactly as with the map unlisted, entered
// by zone line or by a boss pull in the open-world run. Entered by boss pull
// alone after leaving another instance, a listed pull opens the run (the
// unlisted map opened none): it is a non-raid page naming the listed map,
// with no published night, no worker analysis and no scored fight. A full
// raid there still opens a raid.
func TestListedRaidSmallGroupReadsAsUnlisted(t *testing.T) {
	for _, m := range []struct {
		id   int64
		name string
	}{{409, "Molten Core"}, {249, "Onyxia's Lair"}} {
		before, after := listingRules(t, m.id, m.name, false), listingRules(t, m.id, m.name, true)
		for _, how := range []entry{zoneIn, pullAfterExit, pullOutdoor, trashOnly} {
			t.Run(m.name+"/"+string(how), func(t *testing.T) {
				raw := smallRaidLog(t, m.id, m.name, 3, how)
				was, now := readListing(t, raw, before), readListing(t, raw, after)
				for _, k := range now.kinds {
					if k == model.RunRaid {
						t.Fatal("a three-player run of a listed raid became a raid night")
					}
				}
				if how == pullAfterExit {
					if len(was.pages) != 0 || len(was.nights) != 0 || string(was.runs) != "null" {
						t.Fatalf("unlisted map: pages=%d nights=%d runs=%s, want none", len(was.pages), len(was.nights), was.runs)
					}
					if len(now.pages) != 1 || len(now.nights) != 1 || string(now.runs) != "null" {
						t.Fatalf("listed pull: pages=%d nights=%d runs=%s, want one page, one night, no analysis", len(now.pages), len(now.nights), now.runs)
					}
					p, n := now.pages[0], now.nights[0]
					if n.Kind != model.RunUnknown || n.Status != pipeline.StatusNotPublished || p.NightFile.Bytes != nil {
						t.Fatalf("listed pull: night kind=%v status=%v file=%d bytes, want unknown, not published", n.Kind, n.Status, len(p.NightFile.Bytes))
					}
					if rows := fightRows(p); rows != 0 {
						t.Fatalf("listed pull: player-fight score rows=%d want 0", rows)
					}
					if p.Title != m.name || p.NonRaidLabel != "Unlisted instance run" {
						t.Fatalf("listed pull: title=%q label=%q want %q, %q", p.Title, p.NonRaidLabel, m.name, "Unlisted instance run")
					}
					return
				}
				if len(was.pages) != len(now.pages) {
					t.Fatalf("pages=%d once listed, was %d", len(now.pages), len(was.pages))
				}
				for i := range was.pages {
					a, b := reflect.ValueOf(was.pages[i]), reflect.ValueOf(now.pages[i])
					for f := 0; f < a.NumField(); f++ {
						if a.Type().Field(f).IsExported() && !reflect.DeepEqual(a.Field(f).Interface(), b.Field(f).Interface()) {
							t.Errorf("page %d %s once listed: %v, was %v", i, a.Type().Field(f).Name, b.Field(f).Interface(), a.Field(f).Interface())
						}
					}
				}
				if !reflect.DeepEqual(was.pages, now.pages) {
					t.Fatal("pages differ once listed")
				}
				if !reflect.DeepEqual(was.nights, now.nights) {
					t.Fatalf("server build differs once listed:\nwas %+v\nnow %+v", was.nights, now.nights)
				}
				if !bytes.Equal(was.runs, now.runs) {
					t.Fatalf("worker analyses differ once listed:\nwas %s\nnow %s", was.runs, now.runs)
				}

				if how == trashOnly {
					return
				}
				full := readListing(t, smallRaidLog(t, m.id, m.name, 20, how), after)
				if len(full.nights) != 1 || full.nights[0].Kind != model.RunRaid || full.nights[0].Status != pipeline.StatusPublished {
					t.Fatalf("a 20-player listed raid: nights=%+v, want one published raid", full.kinds)
				}
				// After a header the open-world run keeps its map (1), as
				// before this change; the raid's own fights admit it.
				if len(full.pages) != 1 || how != pullOutdoor && full.pages[0].Title != m.name {
					t.Fatalf("a 20-player listed raid: pages=%d", len(full.pages))
				}
			})
		}
	}
}
