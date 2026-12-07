package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// model.Event.Periodic/School carry json:"-" (raidworker criticalBytes parity),
// so any JSON round trip of a model.Event before the event writer would zero
// them in the uploaded event part. These tests pin that the production pack
// path (scoring parse -> raidPackCapture gob temp file -> browse LoadFight ->
// events writer) keeps both, and that a JSON round trip would be detected.

const (
	rtDotID, rtMendID, rtBoltID = 910001, 910002, 910003
	rtDotSchool                 = 0x20 // shadow
	rtMendSchool                = 0x08 // nature
	rtBoltSchool                = 0x04 // fire
)

func raidPeriodicSchoolLog(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(time.Duration(ms)*time.Millisecond), 3, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	member := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x514}
	boss := model.Actor{ID: "Creature-0-1-99-1-900042-000001", Name: "Training Colossus", Flags: 0xa48}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	line(1, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Training Instance"), fixture.Number(1))
	line(1000, "ENCOUNTER_START", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(99))
	line(2000, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
	damage := func(ms int64, name string, id int64, spell, school string) {
		f := append(fixture.Actor(member), fixture.Actor(boss)...)
		f = append(f, fixture.Number(id), fixture.Text(spell), fixture.Field(school))
		f = append(f, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		f = append(f, "100", "100", "-1", "32", "0", "0", "0", "0", "0", "0", "ST")
		line(ms, name, f...)
	}
	damage(3000, "SPELL_PERIODIC_DAMAGE", rtDotID, "Invented Rot", "0x20")
	damage(4000, "SPELL_DAMAGE", rtBoltID, "Invented Bolt", "0x4")
	h := append(fixture.Actor(member), fixture.Actor(member)...)
	h = append(h, fixture.Number(rtMendID), fixture.Text("Invented Mend"), fixture.Field("0x8"))
	h = append(h, fixture.Advanced(model.Event{InfoUnit: member.ID, HP: model.Some(900), HPMax: model.Some(1000)})...)
	h = append(h, "50", "50", "0", "0", "nil")
	line(5000, "SPELL_PERIODIC_HEAL", h...)
	line(61000, "ENCOUNTER_END", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	line(121000, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Training Outdoors"), fixture.Number(1))
	return raw.Bytes()
}

// The guard is real: a JSON round trip of model.Event drops both fields, so a
// passing end-to-end test below proves no JSON round trip sits on the path.
func TestRaidEventJSONRoundTripWouldZeroPeriodicSchool(t *testing.T) {
	in := model.Event{Kind: model.Damage, SpellID: rtDotID, Periodic: true, School: rtDotSchool}
	b, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out model.Event
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.Periodic || out.School != 0 || out.SpellID != rtDotID {
		t.Fatalf("json tag no longer drops the fields: %+v", out)
	}
}

// The desktop's only on-disk capture (gzip/gob temp file) keeps both fields.
func TestRaidPackCaptureKeepsPeriodicSchool(t *testing.T) {
	c := newRaidPackCapture()
	defer c.close()
	f := model.Fight{ID: "fight-a", StartMs: 1, Events: []model.Event{
		{Kind: model.Damage, SpellID: rtDotID, Periodic: true, School: rtDotSchool},
		{Kind: model.Damage, SpellID: rtBoltID, School: rtBoltSchool},
	}}
	c.add(f)
	got, err := c.load("fight-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Events) != 2 || !got.Events[0].Periodic || got.Events[0].School != rtDotSchool || got.Events[1].Periodic || got.Events[1].School != rtBoltSchool {
		t.Fatalf("capture lost periodic/school: %+v", got.Events)
	}
}

// End to end through readRaidPagesSelected (the page builder's production pack
// path) with the events writer registered as the release would register it.
func TestRaidPackEventPartKeepsPeriodicSchool(t *testing.T) {
	if err := raidBrowseExtras.Register(browse.Events{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raidBrowseExtras = browse.Registry{} })
	c := raidPrepConfig(t)
	pages, err := readRaidPagesSelected(bytes.NewReader(raidPeriodicSchoolLog(t)), nil, c, "", -1, true)
	if err != nil || len(pages) != 1 {
		t.Fatal(len(pages), err)
	}
	p := pages[0]
	if p.BrowseError != "" || len(p.BrowsePacks) == 0 {
		t.Fatalf("no pack: %q", p.BrowseError)
	}
	type row struct {
		periodic bool
		school   int
	}
	seen := map[int64]row{}
	parts := 0
	for _, pack := range p.BrowsePacks {
		for _, part := range pack.Parts {
			z, err := gzip.NewReader(bytes.NewReader(part.Gzip))
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(z)
			if err != nil {
				t.Fatal(err)
			}
			var v struct {
				Kind   string
				Spells [][]any
				Events map[string][]any
			}
			if json.Unmarshal(data, &v) != nil || v.Kind != "events" {
				continue
			}
			parts++
			for i, s := range v.Events["spell"] {
				if s == nil {
					continue
				}
				k, ok := s.(float64)
				if !ok || int(k) < 0 || int(k) >= len(v.Spells) || len(v.Spells[int(k)]) != 3 || len(v.Events["f"]) != len(v.Events["spell"]) {
					t.Fatalf("event part spell table does not match its rows: row %d spell %v of %d", i, s, len(v.Spells))
				}
				sp := v.Spells[int(k)]
				id := int64(sp[0].(float64))
				flags := int(v.Events["f"][i].(float64))
				seen[id] = row{flags&browse.EventFlagPeriodic != 0, int(sp[2].(float64))}
			}
		}
	}
	if parts == 0 {
		t.Fatal("no event part written")
	}
	want := map[int64]row{rtDotID: {true, rtDotSchool}, rtMendID: {true, rtMendSchool}, rtBoltID: {false, rtBoltSchool}}
	for id, w := range want {
		if got, ok := seen[id]; !ok || got != w {
			t.Fatalf("spell %d in event part: got %+v (present %v), want %+v", id, got, ok, w)
		}
	}
}
