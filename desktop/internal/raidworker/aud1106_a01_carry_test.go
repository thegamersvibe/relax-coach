package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// The app and publish paths use pipeline; the worker source pass builds its
// own fights.Params. Both have to see a hosted-only spell, including for a
// player who did not participate in the first pull.
func TestA01HostedCarryAppAndWorker(t *testing.T) {
	doc, err := os.ReadFile("../raid/cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err = json.Unmarshal(doc, &settings); err != nil {
		t.Fatal(err)
	}
	for _, v := range settings["roles"].(map[string]any) {
		v.(map[string]any)["flask"] = map[string]any{"required": true, "only": []int{900101}}
	}
	doc, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := cfg.LoadHostedFS(os.DirFS("../../../rules/raid"), doc)
	if err != nil {
		t.Fatal(err)
	}
	c := loaded.Snapshot()
	// Add a second participant to the second boss only.
	p := model.Actor{ID: "Player-999-FA001ABD", Name: "Latecomer-TestRealm", Flags: 0x514}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	raw := syntheticLog(t, true, true)
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	insert := func(needle string, ms int, name string, fields ...fixture.Field) {
		pos := bytes.LastIndex(raw, []byte(needle))
		if pos < 0 {
			t.Fatal(needle)
		}
		pos = bytes.LastIndexByte(raw[:pos], '\n') + 1
		var b bytes.Buffer
		b.Write(raw[:pos])
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, fields...); err != nil {
			t.Fatal(err)
		}
		b.Write(raw[pos:])
		raw = b.Bytes()
	}
	fields := append(fixture.Actor(p), fixture.Actor(p)...)
	insert("ENCOUNTER_START", 180000, "SPELL_AURA_APPLIED", append(fields, "900101", fixture.Text("Synthetic flask"), "0x1", "BUFF")...)
	insert("COMBATANT_INFO", 181001, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24), Auras: []model.Aura{{CasterID: p.ID, SpellID: 71, Stacks: 1}}})...)
	insert("SPELL_CAST_SUCCESS", 209000, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(p), fixture.Actor(boss)...), "20569", fixture.Text("Practice Attack"), "0x1")...)
	insert("SWING_DAMAGE_LANDED", 210500, "SWING_DAMAGE_LANDED", append(append(fixture.Actor(boss), fixture.Actor(p)...), "1000", "1000", "-1", "1", "0", "0", "0", "0", "0", "0")...)
	check := func(name string, data []byte) {
		t.Helper()
		if !bytes.Contains(data, []byte(`"prep_items_met":1`)) || bytes.Count(data, []byte(`"prep_items_met"`)) != 1 || bytes.Contains(data, []byte(`"prep_missing.flask"`)) {
			t.Errorf("%s: late participant missing flask credit (%d measured)", name, bytes.Count(data, []byte(`"prep_items_met"`)))
		}
	}
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil || len(runs) != 1 {
		t.Fatalf("analyze: %d %v", len(runs), err)
	}
	check("source", runs[0].Night.Bytes)
	pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
	if err != nil || len(pages) != 1 {
		t.Fatalf("pages: %d %v", len(pages), err)
	}
	check("app", pages[0].NightFile.Bytes)
	nights, err := pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{})
	if err != nil || len(nights) != 1 {
		t.Fatalf("build: %d %v", len(nights), err)
	}
	check("publish", nights[0].File.Bytes)
	// Index-only consumers must not depend on the scoring catalogue.
	var want []pipeline.NightRef
	var scope any
	for _, ruleset := range []cfg.Config{rules(t), c} {
		refs, err := pipeline.NightIDs(bytes.NewReader(raw), ruleset, pipeline.Options{})
		if err != nil || len(refs) != 1 || refs[0].ID != runs[0].NightID {
			t.Fatalf("night ids %v %v", refs, err)
		}
		got, _, err := pipeline.PrepScope(bytes.NewReader(raw), ruleset, pipeline.Options{}, []string{refs[0].ID})
		if err != nil {
			t.Fatal(err)
		}
		if want != nil && (!reflect.DeepEqual(want, refs) || !reflect.DeepEqual(scope, got)) {
			t.Fatal("changed index or prep scope")
		}
		want, scope = refs, got
	}
}
