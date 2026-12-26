package pipeline

import (
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// twoPullGharalis is the review's two-pull probe on Gharalis (3345) under c:
// pull 1 scores avoidable in full (points_tenths.avoidable 1000) with 6
// Rotting Spit hits of spitDamage; pull 2 loses avoidable points
// (points_tenths.avoidable 700) to 2 Boiling Water hits. The evidence keys
// follow c's spell ids (c must carry the retired Rotting Spit).
func twoPullGharalis(t *testing.T, c cfg.Config, spitDamage int) ExplainInput {
	t.Helper()
	spit, water := gharalisSpell(t, c, "Rotting Spit"), gharalisSpell(t, c, "Boiling Water")
	in := dpsInput(t)
	in.Config = c
	in.Deaths = nil
	base := in.Night.Fights[0]
	mech := []model.Part{
		part("mechanics", 1000, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 1000,
			spellHits(spit), 6, spellDamage(spit), spitDamage, "avoidable_damage", spitDamage, "avoidable_max_health", 200000)),
		part("mechanics", 850, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 700,
			spellHits(water), 2, spellDamage(water), 60000, "avoidable_damage", 60000, "avoidable_max_health", 200000)),
	}
	in.Fights = map[string]model.Fight{}
	in.Night.Fights = nil
	for i, m := range mech {
		id := []string{"f1", "f2"}[i]
		f := explainFight(id, true)
		f.EncounterID, f.Name, f.StartMs = 3345, "Gharalis", int64(i)*100000
		in.Fights[id] = f
		fs := base
		fs.FightID = id
		fs.Parts = append([]model.Part(nil), base.Parts...)
		fs.Parts[2] = m
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	in.Summary.Parts["mechanics"] = rat(850)
	return in
}

// baseTwoPullNext is the probe's Next-raid advice on the release base
// (b7db30cd), built-in rules, apart from the figure, which is the stated
// price (dpsInput): the fix comes from the pull that lost avoidable points.
var baseTwoPullNext = []string{"Move out of Boiling Water: 2 hits (−4.0 points)"}

// baseTwoPullMechanics is the probe's Mechanics Why line on the release base,
// with D27's applied figure: the factual tally counts every measured pull's hits.
const baseTwoPullMechanics = "Mechanics 85.0 (−1.3): avoidable: 2 hits of Boiling Water, 6 hits of Rotting Spit (15% of max health taken)"

// Review round 3 blocker 1: a pull whose avoidable damage cost no points never
// drives the fix. Built in, the advice is the release base's, byte for byte,
// whether the lossless pull's Rotting Spit hits did damage or none.
func TestExplainAvoidableFixOnlyFromPullsThatLostPoints(t *testing.T) {
	for _, dmg := range []int{60, 0} {
		why, next := explainShown(twoPullGharalis(t, retiredConfig(t), dmg))
		if !slices.Equal(next, baseTwoPullNext) {
			t.Errorf("built in, spit damage %d: next %q, want %q (the release base)", dmg, next, baseTwoPullNext)
		}
		if !slices.Contains(why, baseTwoPullMechanics) {
			t.Errorf("built in, spit damage %d: why %q, want the factual tally %q", dmg, why, baseTwoPullMechanics)
		}
	}
	// With the fix ranked by damage (review r4 blocker 1) only a lossless
	// pull whose ability did more damage tells the rules apart: 6 Rotting
	// Spit hits of 200000 in the pull that lost nothing still drive nothing.
	if _, next := explainShown(twoPullGharalis(t, retiredConfig(t), 200000)); !slices.Equal(next, baseTwoPullNext) {
		t.Errorf("built in, lossless spit damage 200000: next %q, want %q", next, baseTwoPullNext)
	}
}

// The same probe under an officer policy (Rotting Spit at weight 0.5, so its
// 6 hits would weigh 3 against Boiling Water's 2): the lossless pull still
// drives nothing. The retired Gharalis entry with Rotting Spit on the listed
// pair (spitOnWater) carries the officer weight.
func TestExplainAvoidableOfficerFixOnlyFromPullsThatLostPoints(t *testing.T) {
	c := gharalisHosted(t, weightSection(listedWater, "0.5"), spitOnWater)
	if w, _ := c.AvoidableAdjustment(3345, gharalisSpell(t, c, "Rotting Spit")); w != 0.5 {
		t.Fatalf("control: Rotting Spit weight %v, want 0.5", w)
	}
	for _, dmg := range []int{60, 0} {
		_, next := explainShown(twoPullGharalis(t, c, dmg))
		if avoid := avoidableAdvice(next); len(avoid) != 1 || !strings.HasPrefix(avoid[0], "Move out of Boiling Water: 2 hits") {
			t.Errorf("officer policy, spit damage %d: avoidable advice %q, want Move out of Boiling Water: 2 hits", dmg, avoid)
		}
	}
	// Rotting Spit's 200000 at weight 0.5 (100000) outweighs Boiling Water's
	// 60000, but it was taken in the pull that lost nothing.
	_, next := explainShown(twoPullGharalis(t, c, 200000))
	if avoid := avoidableAdvice(next); len(avoid) != 1 || !strings.HasPrefix(avoid[0], "Move out of Boiling Water: 2 hits") {
		t.Errorf("officer policy, lossless spit damage 200000: avoidable advice %q, want Move out of Boiling Water: 2 hits", avoid)
	}
}

// A night whose only avoidable pull lost no avoidable points never names an
// ability or the carrier splash, under the built-in rules and under an
// officer policy, even when another mechanic (deaths) lost points. Built in
// runs on the retired Gharalis entry, the officer policy on it with Rotting
// Spit on the listed pair (spitOnWater).
func TestExplainAvoidableLosslessPullNamesNothing(t *testing.T) {
	section := weightSection(listedWater, "0.5")
	for name, c := range map[string]cfg.Config{"built in": retiredConfig(t), "officer": gharalisHosted(t, section, spitOnWater)} {
		spit := gharalisSpell(t, c, "Rotting Spit")
		if w, note := c.AvoidableAdjustment(3345, spit); name == "officer" && (w != 0.5 || note != "weight 0.5 set by officers") {
			t.Fatalf("officer: Rotting Spit weight %v %q, want 0.5 applied", w, note)
		}
		in := twoPullGharalis(t, c, 60)
		in.Night.Fights = in.Night.Fights[:1]
		delete(in.Fights, "f2")
		in.Night.Fights[0].Parts[2] = part("mechanics", 600, counts("owned_deaths", 1, "measured.deaths", 1, "points_tenths.deaths", 600,
			"measured.avoidable", 1, "points_tenths.avoidable", 1000,
			spellHits(spit), 6, spellDamage(spit), 60, "avoidable_damage", 60, "avoidable_max_health", 200000,
			"carrier_splash_hits", 3, "carrier_aura_1298627_hits", 3))
		in.Summary.Parts["mechanics"] = rat(600)
		why, next := explainShown(in)
		if avoid := avoidableAdvice(next); len(avoid) > 0 {
			t.Errorf("%s: a pull that lost no avoidable points drives %q", name, avoid)
		}
		if !slices.ContainsFunc(why, func(l string) bool { return strings.Contains(l, "6 hits of Rotting Spit") }) {
			t.Errorf("%s: control: the factual tally still lists the hits: %q", name, why)
		}
	}
}

// avoidableAdvice is the avoidable fixes among the Next-raid lines.
func avoidableAdvice(next []string) []string {
	var out []string
	for _, l := range next {
		if strings.HasPrefix(l, "Move out of ") || strings.HasPrefix(l, "Keep carrier splash") {
			out = append(out, l)
		}
	}
	return out
}

// The carrier splash obeys the same rule: 3 charged splashes on the pull that
// lost nothing never outweigh the 2 Boiling Water hits of the pull that lost
// points, built in or under an officer policy. Built in runs on the retired
// Gharalis entry (its carrier holds aura 1298627), the officer policy on it
// with Rotting Spit on the listed pair (spitOnWater).
func TestExplainAvoidableLosslessSplashNeverDrives(t *testing.T) {
	section := weightSection(listedWater, "0.5")
	for name, c := range map[string]cfg.Config{"built in": retiredConfig(t), "officer": gharalisHosted(t, section, spitOnWater)} {
		in := twoPullGharalis(t, c, 60)
		in.Cost = prices{spell: map[int64]int64{water: 40, retiredSpit: 40}, splash: 60}.cost // dearer, so only the pull rule keeps it out
		in.Night.Fights[0].Parts[2].Evidence.Counts["carrier_splash_hits"] = 3
		in.Night.Fights[0].Parts[2].Evidence.Counts["carrier_aura_1298627_hits"] = 3
		_, next := explainShown(in)
		if avoid := avoidableAdvice(next); len(avoid) != 1 || !strings.HasPrefix(avoid[0], "Move out of Boiling Water: 2 hits") {
			t.Errorf("%s: avoidable advice %q, want Move out of Boiling Water: 2 hits", name, avoid)
		}
	}
}
