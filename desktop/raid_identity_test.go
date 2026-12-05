package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"io"
	"strings"
	"testing"
)

func identityConfig(t *testing.T) cfg.Config {
	t.Helper()
	c, err := cfg.Load("../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}
func identityEvents(talents ...[][3]int64) []model.Event {
	p := model.Actor{ID: "Player-0-00000001", Name: "SyntheticIdentity-Example", Flags: 0x514}
	var es []model.Event
	for i, ts := range talents {
		start := int64(1000 + i*100000)
		es = append(es, model.Event{TimeMs: start, Kind: model.EncounterStart, Enc: &model.Encounter{ID: int64(i + 1), GroupSize: 10, InstanceID: model.Some(99)}})
		if ts != nil {
			es = append(es, model.Event{TimeMs: start + 1, Kind: model.CombatantInfo, Info: &model.Combatant{PlayerID: p.ID, Talents: ts}})
		}
		es = append(es, model.Event{TimeMs: start + 2, Kind: model.CastSuccess, Src: p}, model.Event{TimeMs: start + 60000, Kind: model.EncounterEnd, Enc: &model.Encounter{ID: int64(i + 1), Success: model.Some(1), FightMs: model.Some(60000)}})
	}
	return es
}
func TestRaidTalentIdentity(t *testing.T) {
	c := identityConfig(t)
	for _, tc := range []struct {
		name        string
		talents     [][3]int64
		class, spec string
	}{
		{"clear tree", [][3]int64{{105941, 1, 31}, {105926, 2, 20}}, "WARRIOR", "WARRIOR.arms"},
		{"tie", [][3]int64{{105941, 1, 31}, {105926, 2, 31}}, "WARRIOR", ""},
		{"under31", [][3]int64{{105941, 1, 30}, {105926, 2, 21}}, "WARRIOR", ""},
		{"unknown node", [][3]int64{{105941, 1, 31}, {999999, 2, 1}}, "", ""},
		{"two trees", [][3]int64{{105941, 1, 31}, {105762, 2, 1}}, "", ""},
		{"no combatant", nil, "", ""},
		{"empty talents", [][3]int64{}, "", ""},
		{"duplicate node", [][3]int64{{105941, 1, 20}, {105941, 1, 20}}, "", ""},
		{"negative rank", [][3]int64{{105941, 1, 31}, {105926, 2, -1}}, "", ""},
	} {
		for _, detail := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "/index", true: "/detail"}[detail], func(t *testing.T) {
				p := raidFightParams(c)
				if detail {
					p.DetailsFor = func(model.Fight) bool { return true }
				}
				r, err := fights.Build(identityEvents(tc.talents), p)
				if err != nil {
					t.Fatal(err)
				}
				f := r.Runs[0].Fights[0]
				id := "Player-0-00000001"
				if f.Classes[id] != tc.class || f.Specs[id] != tc.spec {
					t.Fatalf("identity = %q/%q; want %q/%q", f.Classes[id], f.Specs[id], tc.class, tc.spec)
				}
				if f.Roles[id] != "" {
					t.Fatal("talent inference set role")
				}
			})
		}
	}
}
func TestRaidTalentStream(t *testing.T) {
	c := identityConfig(t)
	p := raidFightParams(c)
	p.DetailsFor = func(model.Fight) bool { return true }
	events := identityEvents([][3]int64{{105941, 1, 31}}, [][3]int64{{105926, 2, 31}}, nil)
	count := 0
	r, err := fights.Stream(strings.NewReader("synthetic"), func(r io.Reader, emit func(model.Event)) error {
		if _, err := io.Copy(io.Discard, r); err != nil {
			return err
		}
		for _, e := range events {
			emit(e)
		}
		return nil
	}, p, func(s fights.StreamedFight) error {
		want := []string{"WARRIOR.arms", "WARRIOR.fury", ""}[count]
		if s.Fight.Specs["Player-0-00000001"] != want {
			t.Fatalf("stream fight %d lost spec", count)
		}
		count++
		return nil
	})
	if err != nil || count != 3 {
		t.Fatalf("stream count=%d err=%v", count, err)
	}
	if r.Runs[0].Fights[0].Specs["Player-0-00000001"] != "WARRIOR.arms" {
		t.Fatal("returned metadata lost spec")
	}
}
func TestRaidTalentRespec(t *testing.T) {
	c := identityConfig(t)
	p := raidFightParams(c)
	p.DetailsFor = func(model.Fight) bool { return true }
	r, err := fights.Build(identityEvents([][3]int64{{105941, 1, 31}}, [][3]int64{{105926, 2, 31}}, nil), p)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"WARRIOR.arms", "WARRIOR.fury", ""} {
		if got := r.Runs[0].Fights[i].Specs["Player-0-00000001"]; got != want {
			t.Fatalf("fight %d got %q want %q", i, got, want)
		}
	}
}
