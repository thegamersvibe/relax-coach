package result

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Every name and encounter in this fixture is invented.
func example() Input {
	start := time.Date(2026, 12, 9, 0, 30, 0, 0, time.UTC).UnixMilli()
	name := "Élan-e\u0301-<Oak>&\u2028\u2029-PvP-EU"
	actor := model.Actor{ID: "Player-fixture-1", Name: name}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte("invented boss identity")))
	f := model.Fight{ID: id, Boss: true, Name: "Training Colossus", EncounterID: 42, InstanceID: 99, StartMs: start, EndMs: start + 60001, DurationMs: model.Some(60000), Success: model.Some(1), Players: []model.Actor{actor}, Roles: map[string]string{actor.ID: "dps"}, Classes: map[string]string{actor.ID: "MAGE"}, Specs: map[string]string{actor.ID: "MAGE.frost"}, Events: []model.Event{{TimeMs: start, OffsetH: 3, Raw: []string{"raw-event-sentinel"}}}}
	// The unmeasured roster member still has boss participation evidence.
	f.Players = append(f.Players, model.Actor{ID: "Player-fixture-2", Name: "Bram-Oak-Hill-PvP-EU"})
	part := model.Part{Name: "mechanics", Tenths: model.Some(870), Coverage: 75, Evidence: model.Evidence{Text: "One owned death was observed.", Counts: map[string]int64{"owned_deaths": 1}, AtMs: []int64{100}}}
	fs := model.FightScore{PlayerID: actor.ID, FightID: id, Role: "dps", Tenths: model.Some(870), Coverage: 59, Parts: []model.Part{part, {Name: "utility"}}}
	return Input{Kind: model.RunRaid, ConfigVersion: "1.5.0", InstanceID: model.Some(99), InstanceName: "Training Instance", Fights: []model.Fight{f}, Roster: []model.Actor{actor, {ID: "Player-fixture-2", Name: "Bram-Oak-Hill-PvP-EU"}}, Loggers: []string{name}, Scores: []model.NightScore{{PlayerID: actor.ID, Tenths: model.Some(870), Coverage: 59, Fights: []model.FightScore{fs}}}}
}

func decodeFile(t *testing.T, f File, err error) map[string]any {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	var v map[string]any
	if err := json.Unmarshal(f.Bytes, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func obj(v any) map[string]any { return v.(map[string]any) }

func TestProjectionNamesNullsAndNoEvents(t *testing.T) {
	in := example()
	f, err := Encode(in)
	v := decodeFile(t, f, err)
	if f.Name != "night-20261209-"+v["nightId"].(string)[:8]+".json" {
		t.Fatal(f.Name)
	}
	if v["formatVersion"] != float64(1) || v["kind"] != "raid" || v["gameBuild"] != nil {
		t.Fatal(v)
	}
	if !reflect.DeepEqual(obj(v["start"]), map[string]any{"timeMs": float64(in.Fights[0].StartMs), "offsetH": float64(3)}) {
		t.Fatal(v["start"])
	}
	player := obj(obj(v["players"])[in.Roster[0].Name])
	if player["class"] != "MAGE" || obj(player["night"])["rank"] != nil {
		t.Fatal(player)
	}
	pf := obj(obj(player["fights"])[in.Fights[0].ID])
	if pf["specId"] != "MAGE.frost" || pf["role"] != "dps" {
		t.Fatal(pf)
	}
	parts := obj(pf["parts"])
	if len(parts) != 5 || parts["utility"] != nil || parts["output"] != nil || obj(parts["mechanics"])["baseline"] != nil {
		t.Fatal(parts)
	}
	other := obj(obj(v["players"])[in.Roster[1].Name])
	if other["class"] != nil || obj(other["night"])["score"] != nil || obj(other["night"])["coverage"] != float64(0) {
		t.Fatal(other)
	}
	for _, absent := range []string{"sourceLog", "dataVersion", "softReserve", "overallCoverage", "provenance", "sourceLogCount"} {
		if _, ok := v[absent]; ok {
			t.Fatalf("invented %s", absent)
		}
	}
	for _, s := range []string{`"score":87.0`, `"coverage":0.59`, `"coverage":0.75`, `"coverage":0.00`, `"utility":null`} {
		if !bytes.Contains(f.Bytes, []byte(s)) {
			t.Fatalf("missing %s", s)
		}
	}
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			for k, v := range x {
				switch strings.ToLower(k) {
				case "events", "raw", "sitecharacterid", "sitename", "offset", "len":
					t.Fatalf("forbidden field %s", k)
				}
				walk(v)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	walk(v)
	if bytes.Contains(f.Bytes, []byte("raw-event-sentinel")) {
		t.Fatal("raw event leaked")
	}
	if !bytes.Contains(f.Bytes, []byte(in.Roster[0].Name)) {
		t.Fatal("name normalized or HTML escaped")
	}
	if !reflect.DeepEqual(v["assignments"], []any{}) || !reflect.DeepEqual(v["wipes"], []any{}) {
		t.Fatal("nil lists")
	}
}

func TestContentHashRawBytesAndDeterminism(t *testing.T) {
	in := example()
	a, err := Encode(in)
	v := decodeFile(t, a, err)
	b, err := Encode(in)
	if err != nil || !bytes.Equal(a.Bytes, b.Bytes) {
		t.Fatal("nondeterministic", err)
	}
	marker := []byte(`"contentHash":"`)
	at := bytes.Index(a.Bytes, marker) + len(marker)
	raw := bytes.Clone(a.Bytes)
	copy(raw[at:at+64], strings.Repeat("0", 64))
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != v["contentHash"] {
		t.Fatal("content hash did not hash zero-placeholder raw bytes")
	}
	in.ConfigVersion = "1.5.1"
	revised, err := Encode(in)
	r := decodeFile(t, revised, err)
	if revised.Name != a.Name || r["nightId"] != v["nightId"] || r["contentHash"] == v["contentHash"] {
		t.Fatal("revision identity")
	}
}

func TestNightIDCompleteBossesOnlyAndStartOrder(t *testing.T) {
	in := example()
	first := in.Fights[0]
	second := first
	second.ID = strings.Repeat("b", 64)
	second.StartMs += 120000
	partial := first
	partial.ID = first.ID + ":1"
	partial.Partial = true
	partial.StartMs += 70000
	pull := first
	pull.ID = first.ID + ":2"
	pull.Boss = false
	pull.StartMs += 80000
	in.Fights = []model.Fight{second, pull, partial, first}
	f, err := Encode(in)
	v := decodeFile(t, f, err)
	ids := []string{first.ID, second.ID}
	if ids[0] > ids[1] {
		ids[0], ids[1] = ids[1], ids[0]
	}
	want := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(ids, "\n"))))
	if v["nightId"] != want {
		t.Fatal(v["nightId"], want)
	}
	got := v["fights"].([]any)
	if obj(got[0])["id"] != first.ID || obj(got[3])["id"] != second.ID || in.Fights[0].ID != second.ID {
		t.Fatal("fight order or input mutated")
	}
	// IDs, not local clocks, scoring, or trash, define a night.
	in.Fights = []model.Fight{first, second}
	in.Fights[0].StartMs += 2000
	again, err := Encode(in)
	v2 := decodeFile(t, again, err)
	if v2["nightId"] != want {
		t.Fatal("clock affected identity")
	}
	in.Fights = []model.Fight{pull}
	in.Scores = nil
	trash, err := Encode(in)
	if !errors.Is(err, ErrNoBossFight) || trash.Name != "" || trash.Bytes != nil {
		t.Fatal("empty boss set must not produce a file", trash.Name, err)
	}
}

func TestFightUnknownsAndDungeonShape(t *testing.T) {
	in := example()
	in.Build = "1.2.3.456"
	// Unknown/partial fields are still published alongside a complete boss.
	complete := in.Fights[0]
	complete.ID = strings.Repeat("c", 64)
	complete.StartMs += 120000
	in.Fights = append(in.Fights, complete)
	in.Fights[0].DurationMs = model.Opt{}
	in.Fights[0].Success = model.Opt{}
	in.Fights[0].Partial = true
	in.Fights[0].Specs = nil
	in.Fights[0].Roles = nil
	in.Scores = nil
	in.InstanceName = ""
	in.InstanceID = model.Opt{}
	f, err := Encode(in)
	v := decodeFile(t, f, err)
	fight := obj(v["fights"].([]any)[0])
	if fight["durationMs"] != nil || fight["outcome"] != nil || v["gameBuild"] != in.Build || obj(v["raid"])["name"] != nil || obj(v["raid"])["instanceId"] != nil {
		t.Fatal(v)
	}
	pf := obj(obj(obj(obj(v["players"])[in.Roster[0].Name])["fights"])[in.Fights[0].ID])
	if pf["role"] != nil || pf["specId"] != nil || pf["score"] != nil {
		t.Fatal(pf)
	}
	in.Kind = model.RunDungeon
	in.Partial = true
	in.InstanceID = model.Some(99)
	in.InstanceName = "Training Instance"
	in.Fights[0].Boss = false
	f, err = Encode(in)
	v = decodeFile(t, f, err)
	if !strings.HasPrefix(f.Name, "dungeon-") || v["kind"] != "dungeon" || v["partial"] != true || v["instanceId"] != float64(99) {
		t.Fatal(v)
	}
	for _, k := range []string{"raid", "wipes", "assignments"} {
		if _, ok := v[k]; ok {
			t.Fatal(k)
		}
	}
	player := obj(obj(v["players"])[in.Roster[0].Name])
	if _, ok := player["night"]; ok {
		t.Fatal("night in dungeon")
	}
	if _, ok := obj(player["run"])["rank"]; ok {
		t.Fatal("dungeon rank")
	}
	fight = obj(v["fights"].([]any)[0])
	if fight["durationMs"] != float64(60001) || fight["encounterId"] != nil || fight["outcome"] != nil {
		t.Fatal(fight)
	}
}
