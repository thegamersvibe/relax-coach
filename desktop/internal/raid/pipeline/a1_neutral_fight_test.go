package pipeline

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// T1.4: enabling the six encounters of rules 1.7.0 changes nothing for a
// fight with no mechanic events. For each new id, a kill with only boss
// swings at a tank-capable holder and invented player damage publishes the
// same night file with the six entries as without them, byte for byte once
// configVersion, contentHash and the two zero avoidable counts are masked:
// scores, parts, targets, tank, aggro, deaths and ids are unchanged. The
// counts are the plan's intended change: with an enabled mechanic for the
// player's role the avoidable measure is measured, and on a fight without a
// hit both counts are 0.
func TestA1NonMechanicFightIsByteIdentical(t *testing.T) {
	without := a1RulesWithout(t, a1NewIDs)
	before, err := cfg.LoadFS(without)
	if err != nil {
		t.Fatal(err)
	}
	after := testConfig(t)
	for _, id := range a1NewIDs {
		if _, ok := before.Encounter(id); ok {
			t.Fatalf("control config still enables %d", id)
		}
		if _, ok := after.Encounter(id); !ok {
			t.Fatalf("shipped config does not enable %d", id)
		}
		log := a1NeutralLog(t, id)
		b := a1Night(t, log, *before)
		a := a1Night(t, log, after)
		if id == 3342 || id == 3349 || id == 3490 {
			a = a1DropAdds(t, a)
		}
		if !bytes.Equal(a1Mask(t, a, true), a1Mask(t, b, false)) {
			t.Errorf("encounter %d: night file differs once the encounter is enabled", id)
		}
	}
}

var a1NewIDs = []int64{3341, 3342, 3349, 3487, 3490, 3491}

// a1RulesWithout is the shipped rules tree with the listed encounters
// removed from encounters-enabled.json.
func a1RulesWithout(t *testing.T, ids []int64) fs.FS {
	t.Helper()
	root := os.DirFS("../../../../rules/raid")
	m := fstest.MapFS{}
	entries, err := fs.ReadDir(root, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := fs.ReadFile(root, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		m[e.Name()] = &fstest.MapFile{Data: b}
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(m["encounters-enabled.json"].Data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	drop := map[string]bool{}
	for _, id := range ids {
		drop[strconv.FormatInt(id, 10)] = true
	}
	var kept []any
	for _, e := range doc["encounters"].([]any) {
		if !drop[e.(map[string]any)["id"].(json.Number).String()] {
			kept = append(kept, e)
		}
	}
	if len(kept) != len(doc["encounters"].([]any))-len(ids) {
		t.Fatalf("encounters-enabled.json: not every id of %v present", ids)
	}
	doc["encounters"] = kept
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	m["encounters-enabled.json"] = &fstest.MapFile{Data: b}
	return m
}

// a1NeutralLog: a 60 s kill of encounter id in its instance. The boss swings
// 20 times at a warrior holder; the holder and two damage dealers hit the
// boss with invented spells. No event carries a mechanic spell id.
func a1NeutralLog(t *testing.T, id int64) []byte {
	t.Helper()
	zone := fixture.Number(2981)
	if id >= 3400 {
		zone = fixture.Number(3052)
	}
	enc := fixture.Number(id)
	var b bytes.Buffer
	at := time.Date(2026, 1, 9, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	adv := func(unit model.Actor, hp, max int64) []fixture.Field {
		return fixture.Advanced(model.Event{InfoUnit: unit.ID, HP: model.Some(hp), HPMax: model.Some(max)})
	}
	nums := func(v ...int64) []fixture.Field {
		out := make([]fixture.Field, len(v))
		for i, n := range v {
			out[i] = fixture.Number(n)
		}
		return out
	}
	pair := func(src, dst model.Actor) []fixture.Field { return append(fixture.Actor(src), fixture.Actor(dst)...) }
	boss := model.Actor{ID: "Creature-0-0-0-0-900900-00000001", Name: "Synthetic Boss", Flags: 0xa48}
	cast := func(ms int64, src model.Actor, spell int64) {
		line(ms, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(src), fixture.Actor(model.Actor{})...), fixture.Number(spell), fixture.Text("Invented Class Cast"), "0x1")...)
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", zone, fixture.Text("Synthetic Raid"), "243")
	line(1000, "ENCOUNTER_START", enc, fixture.Text("Synthetic Boss"), "243", "20", zone)
	cast(1500, baseHolder, 71) // Defensive Stance
	cast(1600, baseDps, 75)
	cast(1600, baseDps2, 75)
	for i := int64(0); i < 20; i++ {
		ms := 2000 + i*2000
		f := append(pair(boss, baseHolder), adv(boss, 4000000, 5000000)...)
		line(ms, "SWING_DAMAGE_LANDED", append(f, nums(100, 100, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		f = append(pair(baseHolder, boss), adv(boss, 4000000, 5000000)...)
		line(ms+10, "SWING_DAMAGE_LANDED", append(f, nums(50, 50, -1, 1, 0, 0, 0, 0, 0, 0)...)...)
		for _, p := range []model.Actor{baseDps, baseDps2} {
			f := append(append(pair(p, boss), fixture.Number(900401), fixture.Text("Invented Shot"), "0x1"), adv(boss, 4000000, 5000000)...)
			line(ms+20, "SPELL_DAMAGE", append(append(f, nums(200, 200, -1, 1, 0, 0, 0, 0, 0, 0)...), "ST")...)
		}
	}
	line(60000, "UNIT_DIED", append(pair(model.Actor{}, boss), "0")...)
	line(61000, "ENCOUNTER_END", enc, fixture.Text("Synthetic Boss"), "243", "20", "1", "60000")
	line(200000, "ZONE_CHANGE", "0", fixture.Text("Synthetic Town"), "0")
	return b.Bytes()
}

func a1Night(t *testing.T, log []byte, c cfg.Config) []byte {
	t.Helper()
	ns, err := ReadPages(bytes.NewReader(log), nil, c, Options{Engine: "test", PackFormats: []int{}})
	if err != nil || len(ns) != 1 {
		t.Fatalf("pages=%d err=%v", len(ns), err)
	}
	return ns[0].NightFile.Bytes
}

// a1DropAdds takes out what a list of adds writes on a pull where nobody hit
// one (scoring 1.14.0): three fixed counts per Output and one card line. Each
// must be there with exactly that value.
func a1DropAdds(t *testing.T, raw []byte) []byte {
	t.Helper()
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for name, p := range doc["players"].(map[string]any) {
		for _, fight := range p.(map[string]any)["fights"].(map[string]any) {
			counts, ok := a1Path(fight, "parts", "output", "evidence", "counts").(map[string]any)
			if !ok || counts["boss_damage"] == nil {
				continue
			}
			for k, want := range map[string]string{"add_damage": "0", "add_weight_num": "1", "add_weight_den": "2"} {
				if v, ok := counts[k].(json.Number); !ok || v.String() != want {
					t.Fatalf("%s: %s = %v, want %s", name, k, counts[k], want)
				}
				delete(counts, k)
			}
			explain := p.(map[string]any)["explain"].(map[string]any)
			var kept []any
			for _, l := range explain["why"].([]any) {
				if !strings.Contains(l.(string), " damage to the boss and none to adds that had to die. ") {
					kept = append(kept, l)
				}
			}
			if len(kept) != len(explain["why"].([]any))-1 {
				t.Fatalf("%s: want one adds line in %v", name, explain["why"])
			}
			explain["why"] = kept
			seen++
		}
	}
	if seen == 0 {
		t.Fatal("no Output with a list")
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// a1Mask blanks configVersion and contentHash and, when enabled is true,
// removes avoidable_damage and avoidable_max_health from every player's
// parts.mechanics.evidence.counts after checking each is present and 0.
// When enabled is false neither key may appear anywhere. Nothing else is
// touched; the result is the canonical JSON encoding.
func a1Mask(t *testing.T, raw []byte, enabled bool) []byte {
	t.Helper()
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(maskVersion(t, raw)))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		t.Fatal(err)
	}
	keys := []string{"avoidable_damage", "avoidable_max_health"}
	if !enabled {
		for _, k := range keys {
			if bytes.Contains(raw, []byte(`"`+k+`"`)) {
				t.Fatalf("%s present without the encounter enabled", k)
			}
		}
	} else {
		players, _ := doc["players"].(map[string]any)
		if len(players) == 0 {
			t.Fatal("night file has no players")
		}
		for name, p := range players {
			fights, _ := p.(map[string]any)["fights"].(map[string]any)
			if len(fights) == 0 {
				t.Fatalf("%s: no fights", name)
			}
			for fid, fight := range fights {
				counts, ok := a1Path(fight, "parts", "mechanics", "evidence", "counts").(map[string]any)
				if !ok {
					t.Fatalf("%s %s: no mechanics evidence counts", name, fid)
				}
				for _, k := range keys {
					if v, ok := counts[k].(json.Number); !ok || v.String() != "0" {
						t.Fatalf("%s %s: %s = %v, want 0", name, fid, k, counts[k])
					}
					delete(counts, k)
				}
			}
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func a1Path(v any, keys ...string) any {
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = m[k]
	}
	return v
}
