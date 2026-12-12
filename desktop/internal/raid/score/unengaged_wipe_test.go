package score_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.8.0 (E4): a boss wipe that fewer than half of the players present
// engaged in (observed: an own action inside the pull) is dropped from the
// night, at any length. Kills are never dropped. The drop is recorded, never
// hidden: Night.Dropped lists each one with its observed and present counts.

// engaged keeps the own actions of the first n players only; the others are
// present in the pull but never act.
func engaged(f model.Fight, n int) model.Fight {
	keep := map[string]bool{}
	for _, p := range f.Players[:n] {
		keep[p.ID] = true
	}
	var events []model.Event
	for _, e := range f.Events {
		if e.Src.ID == "" || keep[e.Src.ID] {
			events = append(events, e)
		}
	}
	f.Events = events
	return f
}

func wipe(f model.Fight, id string) model.Fight {
	f.ID = strings.Repeat(id, 64)
	f.Success = model.Some(0)
	return f
}

func dropNight(fights []model.Fight, c cfg.Config) ([]model.NightScore, []model.DroppedPull) {
	n := score.NewNight(model.RunRaid, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	return n.Result(), n.Dropped()
}

func fightRows(ns []model.NightScore, id string) int {
	rows := 0
	for _, n := range ns {
		for _, fs := range n.Fights {
			if fs.FightID == id {
				rows++
			}
		}
	}
	return rows
}

func TestUnengagedWipeIsDroppedAtAnyLength(t *testing.T) {
	c := config(t)
	kill := fixture("tank", "tank", "dps", "dps", "dps", "healer", "healer")
	empty := wipe(engaged(fixture("tank", "tank", "dps", "dps", "dps", "healer", "healer"), 3), "e") // 3 of 7, 60 s
	got, dropped := dropNight([]model.Fight{kill, empty}, c)
	if rows := fightRows(got, empty.ID); rows != 0 {
		t.Fatalf("dropped wipe kept %d fight rows", rows)
	}
	want := []model.DroppedPull{{FightID: empty.ID, EncounterID: 7, StartMs: empty.StartMs, DurationMs: model.Some(60000), Observed: 3, Present: 7}}
	if !reflect.DeepEqual(dropped, want) {
		t.Fatalf("dropped evidence %+v, want %+v", dropped, want)
	}
	// The night equals the kill alone: the empty pull adds no weight.
	alone, none := dropNight([]model.Fight{kill}, c)
	if len(none) != 0 {
		t.Fatalf("kill-only night dropped %+v", none)
	}
	for i := range got {
		if got[i].Tenths != alone[i].Tenths || got[i].Coverage != alone[i].Coverage || got[i].Rank != alone[i].Rank {
			t.Fatalf("night moved by a dropped pull: %+v vs %+v", got[i], alone[i])
		}
	}
}

// A short wipe that everyone fought is a real pull: kept, with the existing
// low-confidence weight (the 29.6 s pull of the Hyjal night).
func TestShortWipeFoughtByEveryoneIsKept(t *testing.T) {
	c := config(t)
	f := wipe(fixture("dps", "dps", "dps", "dps"), "s")
	f.DurationMs = model.Some(29000)
	got, dropped := dropNight([]model.Fight{f}, c)
	if len(dropped) != 0 || fightRows(got, f.ID) != 4 {
		t.Fatalf("short engaged wipe dropped: %+v", dropped)
	}
	for _, fs := range got[0].Fights {
		if !fs.Tenths.Present {
			t.Fatalf("kept short wipe unscored: %+v", fs)
		}
	}
}

func TestKillIsNeverDropped(t *testing.T) {
	c := config(t)
	f := engaged(fixture("dps", "dps", "dps", "dps", "dps"), 1)
	got, dropped := dropNight([]model.Fight{f}, c)
	if len(dropped) != 0 || fightRows(got, f.ID) != 5 {
		t.Fatalf("kill dropped: %+v", dropped)
	}
}

// Exactly half observed is kept; one fewer than half is dropped. The
// threshold is the rules value scoring.night.drop_wipe_observed_below.
func TestUnengagedWipeThresholdIsStrictlyBelow(t *testing.T) {
	c := config(t)
	if c.Scoring.Night.DropWipeObservedBelow != 0.5 {
		t.Fatalf("shipped drop_wipe_observed_below = %v, want 0.5", c.Scoring.Night.DropWipeObservedBelow)
	}
	half := wipe(engaged(fixture("dps", "dps", "dps", "dps"), 2), "h")
	_, dropped := dropNight([]model.Fight{half}, c)
	if len(dropped) != 0 {
		t.Fatalf("half observed dropped: %+v", dropped)
	}
	below := wipe(engaged(fixture("dps", "dps", "dps", "dps"), 1), "b")
	_, dropped = dropNight([]model.Fight{below}, c)
	if len(dropped) != 1 || dropped[0].Observed != 1 || dropped[0].Present != 4 {
		t.Fatalf("one of four not dropped: %+v", dropped)
	}
	c.Scoring.Night.DropWipeObservedBelow = 0.75
	_, dropped = dropNight([]model.Fight{half}, c)
	if len(dropped) != 1 {
		t.Fatalf("threshold 0.75 kept two of four: %+v", dropped)
	}
}

func TestUnengagedWipeDropSwitchesOffAtZero(t *testing.T) {
	c := config(t)
	c.Scoring.Night.DropWipeObservedBelow = 0
	f := wipe(engaged(fixture("dps", "dps", "dps", "dps"), 0), "z")
	got, dropped := dropNight([]model.Fight{f}, c)
	if len(dropped) != 0 || fightRows(got, f.ID) != 4 {
		t.Fatalf("switched-off rule dropped: %+v", dropped)
	}
}

// Only an outcome logged as a wipe is dropped: an unknown outcome is kept.
func TestUnknownOutcomeIsNotDropped(t *testing.T) {
	c := config(t)
	f := engaged(fixture("dps", "dps", "dps", "dps"), 1)
	f.Success = model.Opt{}
	_, dropped := dropNight([]model.Fight{f}, c)
	if len(dropped) != 0 {
		t.Fatalf("unknown outcome dropped: %+v", dropped)
	}
}

// E4 is a raid-night rule: a dungeon run keeps every pull.
func TestDungeonWipeIsNotDropped(t *testing.T) {
	c := config(t)
	f := wipe(engaged(fixture("dps", "dps", "dps", "dps"), 1), "d")
	n := score.NewNight(model.RunDungeon, []model.Fight{f}, nil, c)
	n.Fight(f, nil)
	if len(n.Dropped()) != 0 || fightRows(n.Result(), f.ID) != 4 {
		t.Fatalf("dungeon wipe dropped: %+v", n.Dropped())
	}
}

// Engagement counts active actions, not source presence (1.9.8 factcheck):
// an aura falling off, a resource tick or a periodic self-heal names the
// player as the source without the player doing anything in the pull. Only
// a cast, an attack, a heal on someone else, an interrupt or a dispel counts.
func TestPassiveSourcePresenceIsNotEngagement(t *testing.T) {
	c := config(t)
	kill := fixture("tank", "tank", "dps", "dps", "dps", "healer", "healer")
	f := wipe(engaged(fixture("tank", "tank", "dps", "dps", "dps", "healer", "healer"), 3), "p") // 3 of 7 act
	at := f.StartMs + 1000
	for _, p := range f.Players[3:] {
		f.Events = append(f.Events,
			model.Event{TimeMs: at, Kind: model.AuraRemoved, Src: p, Dst: p, SpellID: 1, SpellName: "Drink"},
			model.Event{TimeMs: at, Kind: model.Energize, Src: p, Dst: p, SpellID: 2, SpellName: "Mana Regeneration"},
			model.Event{TimeMs: at, Kind: model.Heal, Periodic: true, Src: p, Dst: p, SpellID: 3, SpellName: "Regrowth", Amount: model.Some(10)},
		)
	}
	_, dropped := dropNight([]model.Fight{kill, f}, c)
	if len(dropped) != 1 || dropped[0].FightID != f.ID || dropped[0].Observed != 3 || dropped[0].Present != 7 {
		t.Fatalf("passive presence counted as engagement: %+v", dropped)
	}
	// One active action each (a cast) makes the same four players engaged.
	for _, p := range f.Players[3:] {
		f.Events = append(f.Events, model.Event{TimeMs: at, Kind: model.CastSuccess, Src: p, Dst: p, SpellID: 4, SpellName: "Power Word: Fortitude"})
	}
	if _, dropped := dropNight([]model.Fight{kill, f}, c); len(dropped) != 0 {
		t.Fatalf("active casts not counted: %+v", dropped)
	}
}
