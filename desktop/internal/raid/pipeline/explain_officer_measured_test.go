package pipeline

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// gharalisInput is dpsInput on Gharalis (3345) under c with the given
// mechanics parts, one counted kill per part.
func gharalisInput(t *testing.T, c cfg.Config, mechanics ...model.Part) ExplainInput {
	t.Helper()
	in := dpsInput(t)
	in.Config = c
	in.Deaths = nil
	base := in.Night.Fights[0]
	in.Fights = map[string]model.Fight{}
	in.Night.Fights = nil
	for i, m := range mechanics {
		id := "f" + string(rune('1'+i))
		f := explainFight(id, true)
		f.EncounterID, f.StartMs = 3345, int64(i)*100000
		in.Fights[id] = f
		fs := base
		fs.FightID = id
		fs.Parts = append([]model.Part(nil), base.Parts...)
		fs.Parts[2] = m
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	in.Summary.Parts["mechanics"] = rat(800)
	return in
}

// buiden review blocker 2: EXPLAIN reads avoidable hits only from fights where
// avoidable damage was scored. Pull 1 has no max health: 6 admitted Rotting
// Spit hits, avoidable unmeasured (its evidence says the damage was not
// scored). Pull 2 has 4 charged carrier splashes: the whole loss. The fix is
// the carrier splash, and Rotting Spit is in no line. The retired Gharalis
// entry with Rotting Spit on the listed pair (spitOnWater) carries the
// officer weight.
func TestExplainAvoidableReadsOnlyMeasuredFights(t *testing.T) {
	spit := listedWater // spitOnWater
	in := gharalisInput(t, gharalisHosted(t, weightSection(spit, "0.5"), spitOnWater),
		part("mechanics", 1000, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 0,
			spellHits(spit), 6, spellDamage(spit), 75000, "avoidable_damage", 75000, "avoidable_max_health", 0)),
		part("mechanics", 600, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 600,
			"carrier_splash_hits", 4, "carrier_aura_1298627_hits", 4, "avoidable_damage", 0, "avoidable_max_health", 100000)),
	)
	why, next := explainShown(in)
	for _, l := range append(append([]string(nil), why...), next...) {
		if strings.Contains(l, "Rotting Spit") {
			t.Errorf("hits from a fight whose avoidable damage was not scored explained: %q", l)
		}
	}
	if len(next) == 0 || !hasPrefix(next, "Keep carrier splash off the raid: 4 carrier splash hits") {
		t.Errorf("next %q, want the carrier splash fix", next)
	}
}

// The driver takes the officer weight into account: 6 Rotting Spit hits at
// weight 0.5 charge like 3 against 4 carrier splash hits at weight 1, so the
// fix is the carrier splash. Built in (weight 1) the same counts pick Rotting
// Spit, as before. Both run on the retired Gharalis entry with Rotting Spit on
// the listed pair (spitOnWater), so the officer weight reaches it.
func TestExplainAvoidableDriverWeighsOfficerWeight(t *testing.T) {
	spit := listedWater // spitOnWater
	mech := part("mechanics", 700, counts("measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 700,
		spellHits(spit), 6, spellDamage(spit), 30000, "avoidable_damage", 30000, "avoidable_max_health", 100000,
		"carrier_splash_hits", 4, "carrier_aura_1298627_hits", 4))
	_, next := explainShown(gharalisInput(t, gharalisHosted(t, "", spitOnWater), mech))
	if !hasPrefix(next, "Move out of Rotting Spit: 6 hits") {
		t.Fatalf("control: built in, 6 hits beat 4 splashes: %q", next)
	}
	_, next = explainShown(gharalisInput(t, gharalisHosted(t, weightSection(spit, "0.5"), spitOnWater), mech))
	if !hasPrefix(next, "Keep carrier splash off the raid: 4 carrier splash hits") {
		t.Errorf("weight 0.5: next %q, want the carrier splash fix", next)
	}
}

func hasPrefix(lines []string, p string) bool {
	for _, l := range lines {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}
