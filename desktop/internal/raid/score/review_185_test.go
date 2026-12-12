package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A periodic miss is a DoT or HoT tick that missed: like a periodic damage or
// heal tick it lands without the player doing anything in the pull, so it is
// source presence, not engagement (E4). A direct miss is an attack and counts.
func TestPeriodicMissIsNotEngagement(t *testing.T) {
	c := config(t)
	kill := fixture("tank", "tank", "dps", "dps", "dps", "healer", "healer")
	f := wipe(engaged(fixture("tank", "tank", "dps", "dps", "dps", "healer", "healer"), 3), "q") // 3 of 7 act
	at := f.StartMs + 1000
	var boss model.Actor
	for _, e := range kill.Events {
		if e.Kind == model.Damage {
			boss = e.Dst
			break
		}
	}
	passive := f.Events
	for _, p := range f.Players[3:] {
		f.Events = append(f.Events, model.Event{TimeMs: at, Kind: model.Missed, Periodic: true, Src: p, Dst: boss, SpellID: 5, SpellName: "Invented Dot", MissType: "MISS"})
	}
	_, dropped := dropNight([]model.Fight{kill, f}, c)
	if len(dropped) != 1 || dropped[0].FightID != f.ID || dropped[0].Observed != 3 || dropped[0].Present != 7 {
		t.Fatalf("periodic misses counted as engagement: %+v", dropped)
	}
	// The same misses as direct attacks make the four players engaged.
	f.Events = passive
	for _, p := range f.Players[3:] {
		f.Events = append(f.Events, model.Event{TimeMs: at, Kind: model.Missed, Src: p, Dst: boss, SpellID: 5, SpellName: "Invented Strike", MissType: "MISS"})
	}
	if _, dropped := dropNight([]model.Fight{kill, f}, c); len(dropped) != 0 {
		t.Fatalf("direct misses not counted: %+v", dropped)
	}
}

// corelessPull is a boss wipe of ms milliseconds in which every player only
// casts: each is engaged (E4 keeps the pull), but no fight measures output,
// the dps core part, so the night is scored coreless.
func corelessPull(id string, ms int64) model.Fight {
	f := at(fixture("dps", "dps", "dps", "dps", "dps"), 0, id, 0)
	f.DurationMs = model.Some(ms)
	f.EndMs = f.StartMs + ms
	f.Events = nil
	for _, p := range f.Players {
		f.Events = append(f.Events, model.Event{TimeMs: f.StartMs + ms/2, Kind: model.CastSuccess, Src: p})
	}
	return f
}

// The coreless branch reads coverage at the coverage weight too (E3 ruling):
// a boss pull shorter than min_coverage_pull_ms gives a coreless player no
// coverage, as it gives none to a player with core evidence. A pull of
// exactly min_coverage_pull_ms counts.
func TestCorelessShortPullCarriesNoCoverage(t *testing.T) {
	c := config(t)
	ms := c.Scoring.Night.MinCoveragePullMs
	short := e3Night(t, c, corelessPull("s", ms-1))
	if short.UnrankedReason != model.CorePartReason("output") {
		t.Fatalf("fixture is not coreless: reason %q", short.UnrankedReason)
	}
	if short.Coverage != 0 || short.Rank.Present {
		t.Fatalf("a %d ms coreless pull gave coverage %d rank %v", ms-1, short.Coverage, short.Rank)
	}
	full := e3Night(t, c, corelessPull("f", ms))
	if full.UnrankedReason != model.CorePartReason("output") || full.Coverage == 0 {
		t.Fatalf("a %d ms coreless pull: coverage %d reason %q", ms, full.Coverage, full.UnrankedReason)
	}
	// The score weight stays: both nights keep the same score.
	if short.Tenths != full.Tenths {
		t.Fatalf("score moved with the coverage weight: %v vs %v", short.Tenths, full.Tenths)
	}
}
