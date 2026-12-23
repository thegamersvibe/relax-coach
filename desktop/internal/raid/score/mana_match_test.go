package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D4 (review S2, second opinion #3 and #10): one recovery answers at most
// one dry episode and keeps its real cooldown; uses match eligible groups
// only; a known-empty bag gives no opportunity; ready time is the
// intersection of the episode with the recoveries' ready intervals.

// One potion just before mana came back, then dry again 0.6 s later: the
// potion answers the first episode only, and is on cooldown in the second.
func TestManaOneUseOneEpisode(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1), castBy(123900, a, majorManaPotion), manaAt(124000, a, 40), manaAt(124500, a, 1))
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
	c := m.Evidence.Counts
	if c["dry_episodes"] != 2 || c["used.mana_potion"] != 1 || c["dry_credited"] != 1 || c["dry_opportunities"] != 2 {
		t.Fatalf("one potion, two episodes: %v", c)
	}
}

// A known bag with no recovery in it: no opportunity, so no dry measure.
func TestManaKnownEmptyBagNoOpportunity(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1))
	bags := mt.Prep(a.Name, "", 60, 1, "test").Gear().Consumable("food", 2, 1).Clock(80, 90).Build()
	m := manaPart(t, score.Score([]model.Fight{f}, nil, []model.PrepReport{bags}, manaConfig(t)), a)
	if c := m.Evidence.Counts; c["stock_known"] != 1 || c["dry_opportunities"] != 0 || c["measured.dry_recovery"] != 0 {
		t.Fatalf("known-empty bag: %v", c)
	}
}

// Runes in the bag, no potion: drinking a potion does not answer the rune's
// opportunity.
func TestManaUseMatchesEligibleGroupOnly(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1), castBy(121000, a, majorManaPotion))
	bags := mt.Prep(a.Name, "", 60, 1, "test").Gear().Consumable("other", 20520, 3).Clock(80, 90).Build()
	m := manaPart(t, score.Score([]model.Fight{f}, nil, []model.PrepReport{bags}, manaConfig(t)), a)
	if c := m.Evidence.Counts; c["dry_opportunities"] != 1 || c["dry_credited"] != 0 {
		t.Fatalf("potion credited the rune's opportunity: %v", c)
	}
}

// Both recoveries used early in a 40 s episode: ready time is the 2 s until
// the second use, not the whole episode.
func TestManaReadyTimeIsIntersection(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1), castBy(121000, a, majorManaPotion), castBy(122000, a, darkRune))
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
	if c := m.Evidence.Counts; c["dry_ready_ms"] != 2000 {
		t.Fatalf("ready %d ms, want 2000: %v", c["dry_ready_ms"], c)
	}
}
