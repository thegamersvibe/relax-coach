package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// D14: the surviving 1.10.5 mutants (review S5, second opinion mutation
// results), each pinned by a boundary or negative control.

// Review S5: the need-aware Activity denominator leaves forced idle out.
// a casts through every second of need he had mana for and none while dry
// with both recoveries on cooldown; b casts through all of it: equal.
func TestManaActivityLeavesForcedIdleOut(t *testing.T) {
	f, a, b, _ := manaFight()
	f.Events = append(f.Events, castBy(101000, a, majorManaPotion), castBy(101000, a, darkRune), manaAt(101000, a, 50), manaAt(120000, a, 5), manaAt(101000, b, 80))
	for at := int64(101000); at < 160000; at += 1500 {
		if at < 120000 {
			f.Events = append(f.Events, castBy(at, a, flashHeal))
		}
		f.Events = append(f.Events, castBy(at, b, flashHeal))
	}
	ns := score.Score([]model.Fight{f}, nil, nil, manaConfig(t))
	pa, pb := part(t, playerScore(t, ns, a), "activity"), part(t, playerScore(t, ns, b), "activity")
	if pa.Evidence.Counts["forced_idle_ms"] != 40000 || !pa.Tenths.Present || pa.Tenths != pb.Tenths {
		t.Fatalf("forced idle must leave the denominator: a %v %v, b %v", pa.Tenths, pa.Evidence.Counts, pb.Tenths)
	}
}

// Second opinion survivor 1: a swing-source duplicate line adds no debt.
func TestAnsweredHealingSkipsSwingSource(t *testing.T) {
	f := fixture("healer", "healer", "tank", "dps")
	a, tank := f.Players[0], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	dup := mt.At(111000).Src(boss).Dst(tank).Damage(5000, -1).Build()
	dup.Stream = model.SwingSource
	f.Events = append(f.Events, mt.At(111000).Src(boss).Dst(tank).Damage(5000, -1).Build(), dup, mt.At(111500).Src(a).Dst(tank).Heal(9000, 0).Build())
	if c := outputCounts(t, f, a); c["answered_effective"] != 5000 {
		t.Fatalf("answered %d, want 5000 (the duplicate line is not damage taken): %v", c["answered_effective"], c)
	}
}

// Second opinion survivor 2: a dry stretch of exactly gcd + reaction
// (2500 ms) is an episode.
func TestManaEpisodeMinimumIsInclusive(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 5), manaAt(122500, a, 50))
	if n := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a).Evidence.Counts["dry_episodes"]; n != 1 {
		t.Fatalf("a 2500 ms dry stretch: %d episodes, want 1", n)
	}
}

// Second opinion survivor 3: a recovery drunk within the reaction allowance
// before the episode answers it.
func TestManaRecoveryJustBeforeEpisodeCredits(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), castBy(119500, a, majorManaPotion), manaAt(120000, a, 5))
	if c := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a).Evidence.Counts; c["dry_credited"] != 1 {
		t.Fatalf("a potion 0.5 s before the episode: %v", c)
	}
}

// Second opinion survivor 4: wasted mana compares same-spec healers only.
func TestManaWastedSameSpecOnly(t *testing.T) {
	f, a, b, dps := manaFight()
	f.Specs = map[string]string{a.ID: "PRIEST.holy", b.ID: "PRIEST.discipline"}
	f.Events = append(f.Events, mt.At(102000).Src(a).Dst(dps).Heal(1000, 1000).Build(), mt.At(102000).Src(b).Dst(dps).Heal(1000, 100).Build(),
		manaAt(101000, b, 60), manaAt(101000, a, 50), manaAt(120000, a, 5), castBy(121000, a, majorManaPotion), mt.At(125000).Src(dps).Dst(dps).Died(0).Build())
	if c := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a).Evidence.Counts; c["measured.wasted_mana"] != 0 {
		t.Fatalf("a different-spec peer set the typical overheal: %v", c)
	}
}

// Second opinion survivor 5: a dispel after the application already ended
// (a later millisecond) claims nothing.
func TestUtilityStaleRemovalNoCredit(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, dps := f.Players[0], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	c := config(t)
	c.Scoring.Healer.UtilityMinOpportunities = 1
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		gone := mt.At(at+400).Src(boss).Dst(dps).Spell(rotAura, "Rot").Aura(model.AuraRemoved, "DEBUFF").Build()
		f.Events = append(f.Events, debuffOn(at, boss, dps, rotAura), gone, curedBy(at+900, a, dps, 528, rotAura))
	}
	if got := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), a).Evidence.Counts["dispels_done"]; got != 0 {
		t.Fatalf("stale removals credited: %d", got)
	}
}
