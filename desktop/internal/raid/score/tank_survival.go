package score

import (
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// W3 tank survival (15 Dec tank-judging plan B+3 and B+7): the counting and
// observed-vs-expected layer. Scoring these into points waits on the melee
// cells and their points rule; nothing here is read by Score yet.

// meleeTally is one pull's boss melee at one player. Every boss swing is one
// roll: a miss (avoided when MISS, DODGE, PARRY or a full BLOCK) or a landed
// hit; critCrush counts landed hits with the crit or crushing flag, once.
type meleeTally struct {
	swings, avoided, landed, critCrush int64
}

// avoidedMiss lists the miss words that are an avoided boss swing. ABSORB and
// every other word is a swing he did not avoid (B+3).
var avoidedMiss = []string{"MISS", "DODGE", "PARRY", "BLOCK"}

// bossMelee counts the boss-unit melee at player in f: the landed stream only
// (never the SWING_DAMAGE source copy), swing misses only, adds excluded.
func bossMelee(f model.Fight, player string) meleeTally {
	var t meleeTally
	for _, e := range f.Events {
		if e.Dst.ID != player || !slices.Contains(f.BossUnits, e.Src.ID) {
			continue
		}
		switch {
		case e.Kind == model.Missed && e.Sub == model.SubSwingMissed:
			t.swings++
			if slices.Contains(avoidedMiss, e.MissType) {
				t.avoided++
			}
		case e.Kind == model.Damage && e.Stream == model.SwingLanded:
			t.swings++
			t.landed++
			if e.Crit || e.Crushing {
				t.critCrush++
			}
		}
	}
	return t
}

// measurePool is one measure's night pool: o observed events, e expected
// events (each pull's denominator times its boss cell's median rate) and d
// the denominator over the same pulls.
type measurePool struct {
	o, d int64
	e    *big.Rat
}

func (p *measurePool) add(o, d int64, rate *big.Rat) {
	if rate == nil {
		return // no cell for this pull's boss: the pull leaves O and E (B+7)
	}
	if p.e == nil {
		p.e = integer(0)
	}
	p.o += o
	p.d += d
	p.e = add(p.e, mul(integer(d), rate))
}

// ratio is the raw O/E; E = 0 is N/A, never 0 or 1.
func (p measurePool) ratio() (*big.Rat, bool) {
	if p.e == nil || p.e.Sign() <= 0 {
		return nil, false
	}
	return div(integer(p.o), p.e), true
}

// k is the shrink in expected-count units: (1 - p) / X^2 with p = E / D, the
// night's expected rate. X must be positive and k must be positive (k = 0
// would be the raw ratio, no shrink).
func (p measurePool) k(x *big.Rat) (*big.Rat, bool) {
	if p.e == nil || p.e.Sign() <= 0 || p.d <= 0 || x == nil || x.Sign() <= 0 {
		return nil, false
	}
	k := div(sub(integer(1), div(p.e, integer(p.d))), mul(x, x))
	if k.Sign() <= 0 {
		return nil, false
	}
	return k, true
}

// shrunk is (O + k) / (E + k): few expected events keep him near 1, many let
// his own O/E show (option 3, ruled 15 Dec).
func (p measurePool) shrunk(x *big.Rat) (*big.Rat, bool) {
	k, ok := p.k(x)
	if !ok {
		return nil, false
	}
	return div(add(integer(p.o), k), add(p.e, k)), true
}

// survivalPool is a tank's night: avoided over all boss swings, crit +
// crushing over landed boss hits. A nil rate is a missing cell for that
// measure on that pull.
type survivalPool struct {
	avoided, critCrush measurePool
}

func (p *survivalPool) add(t meleeTally, avoidedRate, critCrushRate *big.Rat) {
	p.avoided.add(t.avoided, t.swings, avoidedRate)
	p.critCrush.add(t.critCrush, t.landed, critCrushRate)
}

// survivalProfile is the profile of id's melee cell on f: none unless he
// holds the tank role there (boss melee held, the raid role rule). A druid
// tank, DRUID.feral or DRUID.bear, uses the bear cell whatever his form time:
// the role comes from the boss melee he held, not from his spec label
// (hermes 16 Dec, RESULT-T2 item 1 = a). Others use their own spec.
func survivalProfile(f model.Fight, id, role string) string {
	if role != "tank" {
		return ""
	}
	switch p := f.Specs[id]; p {
	case "DRUID.feral", "DRUID.bear":
		return "DRUID.bear"
	default:
		return p
	}
}
