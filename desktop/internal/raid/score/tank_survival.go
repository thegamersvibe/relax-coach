package score

import (
	"math/big"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// W3 tank survival (15 Dec tank-judging plan B+1, B+3, B+7; D2 = a, 16 Dec):
// boss_avoided and boss_crit_crush, night-pooled observed-vs-expected against
// the per-boss melee cells, shrunk toward expected, scored on ratio_points
// (avoided O/E, crit+crush E/O) and written as the same night value into the
// mechanics part of every raid boss pull where he held the tank role and took
// a boss swing. Read only behind IncludeMeleeCells(MeleeCellsReady).

// MeleeCellsReady is the W3 release switch. Producers pass it to
// Night.IncludeMeleeCells, and the app fetches baseline-melee.json only while
// it is on. It stays false until a snapshot with melee cells is served and
// the site reads the two new mechanics measures; with it false no request is
// sent and night files keep main's bytes. Flipping it is the release step.
const MeleeCellsReady = false

// IncludeMeleeCells turns on W3 tank survival for a raid night whose rules
// carry melee cells and tank_survival. Off by default: a Night that never
// calls it, and Score, score tanks as before. Producers pass
// MeleeCellsReady. Call it before Fight.
func (n *Night) IncludeMeleeCells(on bool) { n.melee = on }

// w3Pull is a tank row whose totals wait for the night's survival value.
type w3Pull struct {
	i, row int
	f      model.Fight // without events
	parts  []partResult
	mech   mechanicsInput
}

// holdSurvival pools id's boss melee on f and keeps the row for Result when
// W3 is on, f is a raid boss pull, he holds the tank role and took a boss
// swing; otherwise nil (the row is final now).
func (n *Night) holdSurvival(f model.Fight, id, role string, parts []partResult, mech mechanicsInput) *w3Pull {
	c := n.c
	if !n.melee || n.runKind != model.RunRaid || !f.Boss || role != "tank" || c.Melee == nil || c.Scoring.TankSurvival == nil || !Counts(n.runKind, f, c) {
		return nil
	}
	t := bossMelee(f, id)
	if t.swings == 0 {
		return nil
	}
	n.survival[n.index[id]].add(t, survivalRate(c, f, id, role, cfg.MeleeMetricAvoided), survivalRate(c, f, id, role, cfg.MeleeMetricCritCrush))
	return &w3Pull{parts: slices.Clone(parts), mech: mech}
}

// survivalRate is the melee cell rate W3 pools id's boss melee on f against
// for metric; nil leaves the pull out of that measure (B+7).
func survivalRate(c cfg.Config, f model.Fight, id, role, metric string) *big.Rat {
	return meleeRate(c, f.EncounterID, survivalProfile(f, id, role), metric)
}

// SurvivalPooled reports whether W3 pools id's boss melee on f for metric:
// with the switch on (on is what the night passed to IncludeMeleeCells), a
// raid boss pull on his tank row with a melee cell for his profile. The
// tank's Why swing facts read the same pull set.
func SurvivalPooled(on bool, c cfg.Config, runKind model.RunKind, f model.Fight, id, role, metric string) bool {
	if !Counts(runKind, f, c) {
		return false
	}
	return on && runKind == model.RunRaid && f.Boss && role == "tank" && c.Scoring.TankSurvival != nil && survivalRate(c, f, id, role, metric) != nil
}

func meleeRate(c cfg.Config, encounter int64, profile, metric string) *big.Rat {
	v, ok := c.MeleeCell(encounter, profile, metric)
	if !ok {
		return nil
	}
	return decimal(v)
}

// survivalPoints is player i's night value per measure: nil when N/A (no
// expected event all night).
func (n *Night) survivalPoints(i int) (avoided, critCrush *big.Rat) {
	c := n.c
	x := decimal(c.Scoring.TankSurvival.ShrinkX)
	if s, ok := n.survival[i].avoided.shrunk(x); ok {
		avoided = ratioPoints(s, c)
	}
	if s, ok := n.survival[i].critCrush.shrunk(x); ok {
		critCrush = ratioPoints(div(integer(1), s), c)
	}
	return avoided, critCrush
}

// finishSurvival writes the night values into the held rows and adds the rows
// to the totals, once. With neither measure scored the row is left exactly as
// it was built (C1, 62.5 / 37.5).
func (n *Night) finishSurvival() {
	if n.finalized {
		return
	}
	n.finalized = true
	c := n.c
	for _, h := range n.w3 {
		fs := n.out[h.i].Fights[h.row]
		avoided, critCrush := n.survivalPoints(h.i)
		if avoided != nil || critCrush != nil {
			in := h.mech
			in.measures = slices.Clone(in.measures)
			applicable := []string{"deaths", "avoidable"}
			if avoided != nil {
				in.measures = append(in.measures, measure{"boss_avoided", avoided})
				applicable = append(applicable, "boss_avoided")
			}
			if critCrush != nil {
				in.measures = append(in.measures, measure{"boss_crit_crush", critCrush})
				applicable = append(applicable, "boss_crit_crush")
			}
			in.weights = survivalWeights(c.Scoring.TankSurvival.MechanicsWeights, applicable)
			parts := slices.Clone(h.parts)
			for k := range parts {
				if parts[k].Name == "mechanics" {
					parts[k] = in.part(c)
				}
			}
			// The final mechanics value can change the add-only decision.
			parts = recheckTankUtility(parts, c)
			fs.Parts = nil
			var coverage *big.Rat
			fs.Tenths, fs.Coverage, coverage = combine(parts, partWeights(fs.Role, c), c)
			for _, p := range parts {
				fs.Parts = append(fs.Parts, p.Part)
			}
			fs.UnrankedReason = coreReason(fs, c)
			n.out[h.i].Fights[h.row] = fs
			kept := &n.costRows[h.i][h.row]
			kept.fs, kept.parts, kept.mech, kept.coverage = fs, parts, in, coverage
			n.includeRow(h.i, h.f, fs, coverage)
			continue
		}
		_, _, coverage := combine(h.parts, partWeights(fs.Role, c), c)
		n.includeRow(h.i, h.f, fs, coverage)
	}
}

// survivalWeights is the tank_survival split over the applicable measures,
// scaled back to the full weight (a measure with no cell drops out, B+3).
func survivalWeights(weights map[string]float64, applicable []string) map[string]*big.Rat {
	all, sum := integer(0), integer(0)
	for name, w := range weights {
		all = add(all, decimal(w))
		if slices.Contains(applicable, name) {
			sum = add(sum, decimal(w))
		}
	}
	out := map[string]*big.Rat{}
	if sum.Sign() <= 0 {
		return out
	}
	for _, name := range applicable {
		out[name] = div(mul(decimal(weights[name]), all), sum)
	}
	return out
}

// meleeTally is one pull's boss melee at one player. Every boss swing is one
// roll: a miss (avoided when MISS, DODGE, PARRY or a full BLOCK) or a landed
// hit; critCrush counts landed hits with the crit or crushing flag, once.
type meleeTally struct {
	swings, avoided, landed, critCrush int64
}

// avoidedMiss lists the miss words that are an avoided boss swing. ABSORB and
// every other word is a swing he did not avoid (B+3).
var avoidedMiss = []string{"MISS", "DODGE", "PARRY", "BLOCK"}

// bossMelee counts the boss melee at player in f (boss units and the
// encounter's melee units): the landed stream only (never the SWING_DAMAGE
// source copy), swing misses only, adds excluded. A swing on his corpse
// (cfg.CorpseHits, the mask avoidable_hits and the aggro count use) is no
// roll: landed or missed, it is not his to avoid.
func bossMelee(f model.Fight, player string) meleeTally {
	var t meleeTally
	corpse := cfg.CorpseHits(f.Events)
	copies := model.AbsorbedSwingCopies(f.Events, corpse)
	for i, e := range f.Events {
		if copies[i] {
			continue
		}
		if e.Dst.ID != player || corpse[i] || !slices.Contains(f.BossUnits, e.Src.ID) && !slices.Contains(f.MeleeUnits, e.Src.ID) {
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
// (16 Dec Feral ruling). Others use their own spec.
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
