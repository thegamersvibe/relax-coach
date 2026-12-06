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

// Allocate synthetic points across the real tab nodes without impossible ranks.
func identityTalents(t *testing.T, c cfg.Config, totals ...int64) [][3]int64 {
	t.Helper()
	var out [][3]int64
	for i, total := range totals {
		for _, node := range c.TalentNodes.Trees["1117"].Tabs[i].Nodes {
			rank := min(total, c.TalentNodes.MaxRanks[node])
			if rank > 0 {
				out = append(out, [3]int64{node, 1, rank})
				total -= rank
			}
		}
		if total != 0 {
			t.Fatal("synthetic tab cannot hold requested points")
		}
	}
	return out
}

func TestRaidTalentIdentity(t *testing.T) {
	c := identityConfig(t)
	for _, tc := range []struct {
		name        string
		talents     [][3]int64
		class, spec string
	}{
		{"clear tree", identityTalents(t, c, 31, 20, 0), "WARRIOR", "WARRIOR.arms"},
		{"tie", identityTalents(t, c, 25, 25, 0), "WARRIOR", ""},
		{"under31", identityTalents(t, c, 30, 21, 0), "WARRIOR", ""},
		{"unknown node", [][3]int64{{105941, 1, 1}, {999999, 2, 1}}, "", ""},
		{"two trees", [][3]int64{{105941, 1, 1}, {105762, 2, 1}}, "", ""},
		{"no combatant", nil, "", ""},
		{"empty talents", [][3]int64{}, "", ""},
		{"duplicate node", [][3]int64{{105941, 1, 1}, {105941, 1, 1}}, "", ""},
		{"negative rank", [][3]int64{{105941, 1, 1}, {105926, 2, -1}}, "", ""},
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
	events := identityEvents(identityTalents(t, c, 31, 0, 0), identityTalents(t, c, 0, 31, 0), nil)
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
	r, err := fights.Build(identityEvents(identityTalents(t, c, 31, 0, 0), identityTalents(t, c, 0, 31, 0), nil), p)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"WARRIOR.arms", "WARRIOR.fury", ""} {
		if got := r.Runs[0].Fights[i].Specs["Player-0-00000001"]; got != want {
			t.Fatalf("fight %d got %q want %q", i, got, want)
		}
	}
}
