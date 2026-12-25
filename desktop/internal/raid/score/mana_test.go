package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.10.5 section 13: mana management on healer rows. Synthetic
// fixtures copy the 16 Dec shapes: a healer dry at 1-5% with no potion
// (S1-S3), one at 1% who drank potions and runes (T), one never below half
// (B), a paladin with one potion and no rune (O).

const (
	majorManaPotion = 17531 // Restore Mana, as logged
	darkRune        = 27869
	flashHeal       = 2060
)

// manaFight: two priests (a, b) and a dps hurt to half at 101 s and never
// healed, so someone needs healing from 101 s to the end (59 s).
func manaFight() (f model.Fight, a, b, dps model.Actor) {
	f = utilityFight("PRIEST", "PRIEST")
	a, b, dps = f.Players[0], f.Players[1], f.Players[2]
	f.Events = append(f.Events, hurt(101000, f, dps, 5000))
	return f, a, b, dps
}

func hurt(at int64, f model.Fight, p model.Actor, hp int64) model.Event {
	e := mt.At(at).Src(model.Actor{ID: f.BossUnits[0]}).Dst(p).Damage(1000, -1).Build()
	e.InfoUnit, e.HP, e.HPMax = p.ID, model.Some(hp), model.Some(10000)
	return e
}

// manaAt: an advanced block of p's showing pct of his mana.
func manaAt(at int64, p model.Actor, pct int64) model.Event {
	e := mt.At(at).Src(p).Dst(p).Spell(900100, "Tick").Aura(model.AuraApplied, "BUFF").Power(pct*100, 10000, 0).Build()
	e.InfoUnit = p.ID
	return e
}

func castBy(at int64, p model.Actor, spell int64) model.Event {
	return model.Event{TimeMs: at, Kind: model.CastSuccess, Src: p, SpellID: spell}
}

func manaPart(t *testing.T, ns []model.NightScore, p model.Actor) model.Part {
	t.Helper()
	return part(t, playerScore(t, ns, p), "mana")
}

// manaConfig is the built-in 1.10.5 policy with the rescue keys set (the
// dry episode's minimum length is gcd_ms + death.rescue_reaction_ms).
func manaConfig(t *testing.T) cfg.Config {
	t.Helper()
	return config(t)
}

// MN1: dry from 120 s with a potion ready and none drunk: dry_recovery 0.
func TestManaDryNoRecovery(t *testing.T) {
	f, a, b, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 5), manaAt(140000, a, 1), manaAt(101000, b, 60))
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
	c := m.Evidence.Counts
	if !m.Tenths.Present || m.Tenths.V != 0 || c["dry_episodes"] != 1 || c["dry_opportunities"] != 1 || c["dry_credited"] != 0 {
		t.Fatalf("dry, nothing drunk: %+v", m)
	}
	if c["dry_ready_ms"] != 40000 || c["mana_min_pct"] != 1 || c["mana_last_pct"] != 1 || c["used.mana_potion"] != 0 || c["used.dark_rune"] != 0 || c["stock_known"] != 0 {
		t.Fatalf("mana evidence %v", c)
	}
	if bm := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), b); bm.Tenths.Present {
		t.Fatalf("never dry: no mana score, got %+v", bm)
	}
}

// MN3: dry at 1% with a potion and a rune drunk in the episode: 100.
func TestManaDryRecovered(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1), castBy(121000, a, majorManaPotion), castBy(121500, a, darkRune), manaAt(123000, a, 30))
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
	if c := m.Evidence.Counts; !m.Tenths.Present || m.Tenths.V != 1000 || c["dry_credited"] != 1 || c["used.mana_potion"] != 1 || c["used.dark_rune"] != 1 {
		t.Fatalf("recovered: %+v", m)
	}
	// A dip shorter than gcd_ms + rescue_reaction_ms (2.5 s) is no episode.
	g, a2, _, _ := manaFight()
	g.Events = append(g.Events, manaAt(101000, a2, 50), manaAt(120000, a2, 5), manaAt(122400, a2, 40))
	if m := manaPart(t, score.Score([]model.Fight{g}, nil, nil, manaConfig(t)), a2); m.Tenths.Present || m.Evidence.Counts["dry_episodes"] != 0 {
		t.Fatalf("a 2.4 s dip: %+v", m)
	}
}

// MN4 + MN11: never dry: no mana part, and the fight score is the old
// five-part score exactly (25/25/20/20/10).
func TestManaAbsentRenormalises(t *testing.T) {
	f, a, b, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 53), manaAt(101000, b, 60))
	c := manaConfig(t)
	got := playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), a)
	if w := c.Scoring.Weights.Healer; w.Output != 22.5 || w.Activity != 22.5 || w.Mechanics != 18 || w.Utility != 18 || w.Preparation != 9 || w.Mana != 10 {
		t.Fatalf("healer weights %+v", w)
	}
	old := c
	old.Scoring.Weights.Healer = cfg.PartWeights{Output: 25, Activity: 25, Mechanics: 20, Utility: 20, Preparation: 10}
	want := playerScore(t, score.Score([]model.Fight{f}, nil, nil, old), a)
	if got.Fights[0].Tenths != want.Fights[0].Tenths || got.Fights[0].Coverage != want.Fights[0].Coverage {
		t.Fatalf("mana absent: %v@%d, old weights %v@%d", got.Fights[0].Tenths, got.Fights[0].Coverage, want.Fights[0].Tenths, want.Fights[0].Coverage)
	}
}

// MN5: one potion, no rune. No bag report: stock unknown, one opportunity,
// credited. A bag report with Dark Runes makes the free rune a second
// opportunity: 50.
func TestManaStockRule(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 2), castBy(121000, a, majorManaPotion), manaAt(123000, a, 25))
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), a)
	if c := m.Evidence.Counts; m.Tenths.V != 1000 || c["dry_opportunities"] != 1 || c["stock_known"] != 0 {
		t.Fatalf("stock unknown: %+v", m)
	}
	bags := mt.Prep(a.Name, "", 60, 1, "test").Gear().Consumable("potion", 13444, 2).Consumable("other", 20520, 3).Clock(80, 90).Build()
	m = manaPart(t, score.Score([]model.Fight{f}, nil, []model.PrepReport{bags}, manaConfig(t)), a)
	if c := m.Evidence.Counts; m.Tenths.V != 500 || c["dry_opportunities"] != 2 || c["dry_credited"] != 1 || c["stock_known"] != 1 {
		t.Fatalf("runes in bags: %+v", m)
	}
}

// MN7: need-aware Activity. Casting while nobody needs healing earns
// nothing; need under 45 s leaves Activity out (not 0).
func TestManaNeedAwareActivity(t *testing.T) {
	f, a, b, dps := manaFight()
	heal := mt.At(151000).Src(b).Dst(dps).Heal(5000, 0).Build()
	heal.InfoUnit, heal.HP, heal.HPMax = dps.ID, model.Some(10000), model.Some(10000)
	f.Events = append(f.Events, heal)
	for at := int64(101000); at < 151000; at += 3000 {
		f.Events = append(f.Events, castBy(at, a, flashHeal), castBy(at, b, flashHeal))
	}
	c := manaConfig(t)
	act := part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), a), "activity")
	if n := act.Evidence.Counts; n["need_ms"] != 50000 || n["need_active_ms"] == 0 || n["forced_idle_ms"] != 0 {
		t.Fatalf("need-aware activity %v", n)
	}
	quiet := f
	quiet.Events = append(append([]model.Event{}, f.Events...), castBy(153000, a, flashHeal), castBy(156000, a, flashHeal))
	again := part(t, playerScore(t, score.Score([]model.Fight{quiet}, nil, nil, c), a), "activity")
	if again.Evidence.Counts["need_active_ms"] != act.Evidence.Counts["need_active_ms"] || again.Tenths != act.Tenths {
		t.Fatalf("quiet casts counted: %v vs %v", again.Evidence.Counts, act.Evidence.Counts)
	}
	short, a3, _, d3 := manaFight()
	h := mt.At(130000).Src(a3).Dst(d3).Heal(5000, 0).Build()
	h.InfoUnit, h.HP, h.HPMax = d3.ID, model.Some(10000), model.Some(10000)
	short.Events = append(short.Events, h)
	if act := part(t, playerScore(t, score.Score([]model.Fight{short}, nil, nil, c), a3), "activity"); act.Tenths.Present || act.Evidence.Counts["need_ms"] != 29000 {
		t.Fatalf("29 s of need: %+v", act)
	}
	off := c
	off.Scoring.Healer.ManaOff = []string{"capacity"}
	if act := part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, off), a), "activity"); !act.Tenths.Present || act.Evidence.Counts["need_ms"] != 0 || act.Evidence.Counts["active_ms"] == 0 {
		t.Fatalf("capacity off: %+v", act)
	}
}

// MN8: out of mana with every recovery on cooldown: those seconds are
// forced idle, out of the denominator, and no dry opportunity.
func TestManaForcedIdle(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, castBy(101000, a, majorManaPotion), castBy(101000, a, darkRune), manaAt(101000, a, 50), manaAt(120000, a, 5))
	ns := score.Score([]model.Fight{f}, nil, nil, manaConfig(t))
	act := part(t, playerScore(t, ns, a), "activity")
	if n := act.Evidence.Counts; n["need_ms"] != 59000 || n["forced_idle_ms"] != 40000 {
		t.Fatalf("forced idle %v", n)
	}
	if m := manaPart(t, ns, a); m.Tenths.Present || m.Evidence.Counts["dry_episodes"] != 1 || m.Evidence.Counts["dry_opportunities"] != 0 {
		t.Fatalf("nothing free: %+v", m)
	}
}

// MN9: wasted mana counts only when it mattered (a dry episode with a
// death in it) and against a same-spec peer on the pull.
func TestManaWastedMana(t *testing.T) {
	f, a, b, dps := manaFight()
	f.Specs = map[string]string{a.ID: "PRIEST.holy", b.ID: "PRIEST.holy"}
	f.Events = append(f.Events, mt.At(102000).Src(a).Dst(dps).Heal(1000, 1000).Build(), mt.At(102000).Src(b).Dst(dps).Heal(1000, 100).Build())
	f.Events = append(f.Events, manaAt(101000, b, 60), manaAt(101000, a, 50))
	c := manaConfig(t)
	if m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, c), a); m.Evidence.Counts["measured.wasted_mana"] != 0 {
		t.Fatalf("no dry episode: %+v", m)
	}
	f.Events = append(f.Events, manaAt(120000, a, 5), castBy(121000, a, majorManaPotion), mt.At(125000).Src(dps).Dst(dps).Died(0).Build())
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, c), a)
	if m.Evidence.Counts["measured.wasted_mana"] != 1 || m.Evidence.Counts["points_tenths.wasted_mana"] >= 700 || m.Evidence.Counts["overheal_typical_pct"] != 10 {
		t.Fatalf("wasted mana that mattered: %v", m.Evidence.Counts)
	}
}

// 13.6: officers' switches; an off measure is excluded and named.
func TestManaSwitches(t *testing.T) {
	f, a, _, _ := manaFight()
	f.Events = append(f.Events, manaAt(101000, a, 50), manaAt(120000, a, 1))
	c := manaConfig(t)
	c.Scoring.Healer.ManaOff = []string{"dry_recovery", "wasted_mana"}
	m := manaPart(t, score.Score([]model.Fight{f}, nil, nil, c), a)
	if m.Tenths.Present || m.Evidence.Counts["mana_off.dry_recovery"] != 1 || m.Evidence.Text != "Dry recovery and wasted mana turned off by officers." {
		t.Fatalf("mana off: %+v", m)
	}
}

// Non-healer rows carry no mana part.
func TestManaHealerRowsOnly(t *testing.T) {
	f, _, _, dps := manaFight()
	for _, p := range playerScore(t, score.Score([]model.Fight{f}, nil, nil, manaConfig(t)), dps).Fights[0].Parts {
		if p.Name == "mana" {
			t.Fatal("a dps row has a mana part")
		}
	}
}

// activity1104 pins the 1.10.4 healer Activity (mana capacity switched off,
// scoring 1.10.5 section 13.6) for tests whose subject is not Activity.
func activity1104(c cfg.Config) cfg.Config {
	c.Scoring.Healer.ManaOff = []string{"capacity"}
	return c
}
