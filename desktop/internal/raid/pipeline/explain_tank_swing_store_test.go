package pipeline

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The stored swing facts (AvoidTally.Swings, counted per pull and target
// while the pull holds its events): kept apart per target, kept and dropped
// per pull by Without, and read without change by every Why.

var swingTankB = modeltest.Player("Quorvel-TestRealm")

func factsText(sf *swingFacts) string {
	if sf == nil {
		return "<none>"
	}
	return fmt.Sprintf("swings=%d landed=%d avoided=%v crits=%d crushing=%d partlyBlocked=%d hitTotal=%s",
		sf.swings, sf.landed, sf.avoided, sf.crits, sf.crushing, sf.partlyBlocked, sf.hitTotal)
}

// swingsText is the stored facts as text: fight id -> unit id -> facts.
func swingsText(s map[string]map[string]*swingFacts) map[string]map[string]string {
	out := map[string]map[string]string{}
	for fid, units := range s {
		out[fid] = map[string]string{}
		for uid, sf := range units {
			out[fid][uid] = factsText(sf)
		}
	}
	return out
}

func swingPull(id string, swings []swing) model.Fight {
	f := explainFight(id, true)
	f.Players = []model.Actor{swingTank, swingTankB}
	f.BossUnits = []string{swingBoss.ID}
	f.Events = swingEvents(swings)
	return f
}

// Two tanks on one pull (a tank swap): each keeps his own swings, misses
// and hits; nothing of one is credited to the other.
func TestTankSwingFactsPerTarget(t *testing.T) {
	a, b := swingTank, swingTankB
	f := swingPull("f1", []swing{
		{src: swingBoss, dst: a, miss: "DODGE"},
		{src: swingBoss, dst: b, miss: "PARRY"},
		{src: swingBoss, dst: a, amount: 100, crit: true},
		{src: swingBoss, dst: b, amount: 80, blocked: 20, crushing: true},
		{src: swingBoss, dst: a, miss: "DODGE"},
		{src: swingBoss, dst: b, miss: "MISS"},
		{src: swingBoss, dst: a, amount: 50, absorbed: 10},
		{src: swingBoss, dst: b, miss: "ABSORB"},
	})
	var tally AvoidTally
	tally.Add(f, testConfig(t))
	got := swingsText(tally.Swings)
	want := map[string]map[string]string{"f1": {
		a.ID: "swings=4 landed=2 avoided=map[DODGE:2] crits=1 crushing=0 partlyBlocked=0 hitTotal=160",
		b.ID: "swings=4 landed=1 avoided=map[MISS:1 PARRY:1] crits=0 crushing=1 partlyBlocked=1 hitTotal=100",
	}}
	if !maps.EqualFunc(got, want, maps.Equal) {
		t.Fatalf("stored facts = %v\nwant %v", got, want)
	}
}

// A pull dropped after the fact: Without keeps the counted pull's swing
// facts, leaves out the dropped pull's, and leaves the source tally as it
// was.
func TestTankSwingFactsWithoutDroppedPull(t *testing.T) {
	var tally AvoidTally
	tally.Add(swingPull("f1", []swing{
		{src: swingBoss, dst: swingTank, miss: "PARRY"},
		{src: swingBoss, dst: swingTank, amount: 90},
	}), testConfig(t))
	tally.Add(swingPull("f2", []swing{
		{src: swingBoss, dst: swingTank, miss: "DODGE"},
		{src: swingBoss, dst: swingTank, amount: 70, crit: true},
		{src: swingBoss, dst: swingTank, amount: 70, crit: true},
	}), testConfig(t))
	before := swingsText(tally.Swings)
	if ids := slices.Sorted(maps.Keys(before)); !slices.Equal(ids, []string{"f1", "f2"}) {
		t.Fatalf("fixture: stored pulls %q", ids)
	}

	out := tally.Without([]model.DroppedPull{{FightID: "f2"}})
	got := swingsText(out.Swings)
	want := map[string]map[string]string{"f1": {
		swingTank.ID: "swings=2 landed=1 avoided=map[PARRY:1] crits=0 crushing=0 partlyBlocked=0 hitTotal=90",
	}}
	if !maps.EqualFunc(got, want, maps.Equal) {
		t.Fatalf("counted facts = %v\nwant %v", got, want)
	}
	if after := swingsText(tally.Swings); !maps.EqualFunc(after, before, maps.Equal) {
		t.Fatalf("source tally changed by Without:\n%v\nwas %v", after, before)
	}
}

// The facts are shared by every Why that reads them: explaining the same
// input twice from the same stored facts gives the same lines.
func TestTankSwingWhyRepeatedGather(t *testing.T) {
	in := swingInput(t, "tank", "tank", map[string][]swing{"f1": {
		{src: swingBoss, dst: swingTank, miss: "DODGE"},
		{src: swingBoss, dst: swingTank, amount: 100, crit: true},
		{src: swingBoss, dst: swingTank, amount: 60, blocked: 40},
	}})
	var tally AvoidTally
	for _, f := range in.Fights {
		tally.Add(f, in.Config)
	}
	in.Swings = tally.Swings
	first, _ := ExplainPlayer(in)
	second, _ := ExplainPlayer(in)
	want := []string{
		"Avoided 1 of 3 boss swings (33.3%): dodge 1",
		"1 crit and 0 crushing blows from 2 boss hits",
		"Boss hits averaged 100 damage before absorbs and blocks; 1 of 2 partly blocked",
	}
	if got := tankLines(first); !slices.Equal(got, want) {
		t.Fatalf("first why = %q\nwant %q", got, want)
	}
	if got := tankLines(second); !slices.Equal(got, want) {
		t.Fatalf("second why from the same facts = %q\nwant %q", got, want)
	}
}
