package score

import (
	"math"
	"math/big"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Evidence counts of an activity part judged against the public middle player
// of the same spec on the same boss (scoring 1.11.0). The part keeps the
// label "role" and no baseline entries: the site's night reader takes an
// outside label on output only and refuses the whole night otherwise.
const (
	SpecActiveEntries = "spec_active_entries" // players behind the number
	SpecActivePooled  = "spec_active_pooled"  // 1: the spec's number over all bosses
	SpecActiveTopPPM  = "spec_active_top_ppm" // the share worth 100 on this pull
)

// specTopGap is the least distance from the middle to the share worth 100.
// Specs whose middle and top tenth almost touch would otherwise turn a
// second of casting into many points.
var specTopGap = big.NewRat(5, 100)

const (
	ppm = 1_000_000
	// maxSafeCount is the largest whole number the site reads exactly.
	maxSafeCount = math.MaxInt64 >> 10 // 2^53-1
)

// needAware reports a healer judged over the time someone needed healing.
func needAware(v *playerView, c cfg.Config) bool {
	return v.role == "healer" && v.mana != nil && v.mana.hpKnown && !manaOff(c, manaCapacity)
}

// activityShare is the share activity measures for v and the metric public
// numbers for it carry; nil when it cannot be measured.
func activityShare(v *playerView, c cfg.Config) (*big.Rat, string) {
	if needAware(v, c) {
		return v.mana.capacity(v.activityKnown, c), cfg.MetricActivityNeed
	}
	if !v.activityKnown || v.fightMs <= 0 {
		return nil, cfg.MetricActivity
	}
	return div(integer(v.activeMs), integer(v.fightMs)), cfg.MetricActivity
}

// specStanding is a player's share beside the public numbers for it.
type specStanding struct {
	share, middle, top *big.Rat
	cell               cfg.ForeverCell
}

// standing finds v's public numbers on this boss. A feral druid with role
// tank on the pull is a bear: by role, not by form time, so it holds on wipes.
// With no time alive only an own action counts, not a buff that falls off.
func standing(f model.Fight, v *playerView, c cfg.Config, warcraftLogs bool) (specStanding, bool) {
	if !v.observed || v.aliveMs <= 0 && !v.engaged || v.offTank {
		return specStanding{}, false
	}
	share, metric := activityShare(v, c)
	if share == nil {
		return specStanding{}, false
	}
	profile := f.Specs[v.actor.ID]
	if profile == "DRUID.feral" && v.role == "tank" {
		profile = "DRUID.bear"
	}
	if noTankNumber(v, profile, c) {
		return specStanding{}, false
	}
	cell, _, ok := c.ForeverCell(f.EncounterID, profile, metric)
	if !ok || cell.P90 == nil || !warcraftLogs && c.ForeverSource(cell.BossID) == cfg.ForeverSourceWarcraftLogs {
		return specStanding{}, false
	}
	middle, top := decimal(cell.Median), decimal(*cell.P90)
	if floor := add(middle, specTopGap); top.Cmp(floor) < 0 {
		top = floor
	}
	if whole := integer(1); top.Cmp(whole) > 0 {
		top = whole // nobody can be active for more than the whole pull
	}
	return specStanding{share, middle, top, cell}, true
}

// specPoints is the role curve of share / middle up to the middle, then a
// straight line to the curve's best score at top.
func specPoints(share, middle, top *big.Rat, c cfg.Config) *big.Rat {
	if len(c.Scoring.RatioPoints) == 0 {
		return nil
	}
	mid, best := ratioPoints(integer(1), c), decimal(c.Scoring.RatioPoints[len(c.Scoring.RatioPoints)-1].Score)
	if share.Cmp(top) >= 0 {
		return best
	}
	if share.Cmp(middle) <= 0 {
		return ratioPoints(div(share, middle), c)
	}
	return add(mid, mul(div(sub(share, middle), sub(top, middle)), sub(best, mid)))
}

// specActivity judges v's activity on a raid boss pull against the middle
// player of his spec on that boss. Public numbers cover kills only, so on a
// wipe the pull's own level is taken out first: the median of share / middle
// over the players of his role who have a public number, himself included.
// ok is false when today's role rule has to judge him: no usable number, too
// few such players on a wipe, no raid boss pull with a known outcome, or
// rules that do not ask for it (activity_by_spec).
func specActivity(f model.Fight, v *playerView, all map[string]*playerView, c cfg.Config, warcraftLogs, raid bool) (partResult, bool) {
	if !c.Scoring.ActivityBySpec || !raid || !f.Boss || !f.Success.Present {
		return partResult{}, false
	}
	// Seen acting and dead within the first millisecond, he keeps his own
	// zero here; as a comparison for the others he does not count.
	own, ok := standing(f, v, c, warcraftLogs)
	if !ok {
		return partResult{}, false
	}
	counts := map[string]int64{}
	level, provisional := integer(1), false
	if f.Success.V != 1 {
		var levels []*big.Rat
		for _, p := range all {
			if p.role != v.role || p != v && p.aliveMs <= 0 {
				continue
			}
			if s, ok := standing(f, p, c, warcraftLogs); ok {
				levels = append(levels, div(s.share, s.middle))
			}
		}
		if len(levels) < c.Scoring.Confidence.MinMeasurablePlayers {
			return partResult{}, false
		}
		if level = median(levels); level.Sign() <= 0 {
			return partResult{}, false
		}
		counts["baseline_players"] = int64(len(levels))
		provisional = len(levels) < c.Scoring.Confidence.MinBaselinePlayers
	}
	value := specPoints(div(own.share, level), own.middle, own.top, c)
	counts["baseline_active_num"], counts["baseline_active_den"] = safeFraction(mul(own.middle, level))
	counts[SpecActiveEntries] = own.cell.Entries
	counts[SpecActiveTopPPM] = inPPM(mul(own.top, level))
	if own.cell.Pooled != nil && *own.cell.Pooled {
		counts[SpecActivePooled] = 1
	}
	p := makePart("activity", []measure{{"active_time", value}}, c.Scoring.MeasureWeights["activity"], counts, c)
	if !p.Tenths.Present {
		return partResult{}, false
	}
	p.Baseline, p.Provisional = "role", provisional
	return p, true
}

// safeFraction is r as evidence: exact when both numbers are safe whole
// numbers, else in millionths. Scoring never reads it back.
func safeFraction(r *big.Rat) (int64, int64) {
	limit := big.NewInt(maxSafeCount)
	if r.Num().Cmp(limit) <= 0 && r.Denom().Cmp(limit) <= 0 {
		return r.Num().Int64(), r.Denom().Int64()
	}
	return inPPM(r), ppm
}

// inPPM is a positive share in millionths, rounded half up, kept between 1
// and maxSafeCount.
func inPPM(r *big.Rat) int64 {
	x := add(mul(r, integer(ppm)), big.NewRat(1, 2))
	q := new(big.Int).Quo(x.Num(), x.Denom())
	if q.Cmp(big.NewInt(maxSafeCount)) > 0 {
		return maxSafeCount
	}
	return max(int64(1), q.Int64())
}
