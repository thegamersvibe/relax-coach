package score

import (
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// AbsorbsReaderReady is the single release switch for the shield-absorb output
// (lane 12c). Producers pass it to Night.IncludeAbsorbEvidence (the night
// file's compared_absorbs_excluded count) and to browse.Input.IncludeAbsorbs
// (the fight-slice absorb fields). It stays false until the site reader for
// those fields is deployed; with it false, night files and packs keep main's
// bytes. Flipping this constant is the release step.
const AbsorbsReaderReady = false

// WarcraftLogsReaderReady is the release switch for snapshot cells attributed
// to warcraftlogs (cfg.ForeverSourceWarcraftLogs). Producers pass it to
// Night.IncludeWarcraftLogsBaseline. Such a cell writes the night baseline
// external:warcraft-logs:<date>, which the site's night reader refuses until it
// is taught it, so while this is false the cell is not applied at all and the
// row keeps the role method, exactly as if the snapshot had no such boss.
// Flipping it is the release step, after that site reader is deployed.
const WarcraftLogsReaderReady = false

// profile is the outside-cell profile (lookupProfile): f.Specs for every spec
// but DRUID.feral, whose cell follows his form ("" when unclear: no cell).
func foreverOutput(f model.Fight, v *playerView, c cfg.Config, absorbEvidence, warcraftLogs bool, profile string) (partResult, bool) {
	if v.outside != nil {
		return *v.outside, v.outside.Tenths.Present
	}
	p, ok := compareOutside(f, v, c, absorbEvidence, warcraftLogs, profile)
	v.outside = &p
	return p, ok
}

func compareOutside(f model.Fight, v *playerView, c cfg.Config, absorbEvidence, warcraftLogs bool, profile string) (partResult, bool) {
	// The snapshot's population is kills, never wipes or unknown outcomes.
	if !f.Boss || f.Success != model.Some(1) {
		return partResult{}, false
	}
	metric := "dps"
	if v.role == "healer" {
		metric = "hps"
	}
	cell, date, ok := c.ForeverCell(f.EncounterID, profile, metric)
	if !ok {
		return partResult{}, false
	}
	attribution := "external:forever-logs:"
	if c.ForeverSource(cell.BossID) == cfg.ForeverSourceWarcraftLogs {
		if !warcraftLogs {
			return partResult{}, false
		}
		attribution = "external:warcraft-logs:"
	}
	total, ms, saturated, absorbs := foreverCompared(f, v.actor.ID, cell.BossID, metric)
	if ms <= 0 {
		return partResult{}, false
	}
	rate := div(mul(integer(total), integer(int64(time.Second/time.Millisecond))), integer(ms))
	base := decimal(cell.Median)
	value := ratioPoints(div(rate, base), c)
	counts := map[string]int64{"compared_total": total, "compared_ms": ms}
	if saturated {
		counts["compared_total_saturated"] = 1
	}
	if metric == "hps" && absorbEvidence {
		// The external comparison never adds shield absorbs (their rule). Say so:
		// the caster's absorbs in the same window, left out of compared_total.
		// Behind the release switch: with it off the key is omitted (not 0), so
		// the night file and its content hash stay byte-identical to main.
		counts["compared_absorbs_excluded"] = absorbs
	}
	// The positive median remains exact for scoring. Evidence is int64-only;
	// saturate oversized components and mark them rather than silently wrapping.
	for key, component := range map[string]*big.Int{"baseline_median_num": base.Num(), "baseline_median_den": base.Denom()} {
		if component.IsInt64() {
			counts[key] = component.Int64()
		} else {
			counts[key] = math.MaxInt64
			counts[key+"_saturated"] = 1
		}
	}
	p := makePartExact("output", []measure{{"forever_" + metric, value}}, map[string]*big.Rat{"forever_" + metric: integer(100)}, counts, c)
	if !p.Tenths.Present {
		return partResult{}, false
	}
	p.Baseline = attribution + date
	p.BaselineEntries = model.Some(cell.Entries)
	p.specBaselineApplied = true
	return p, true
}

// foreverCompared is deliberately separate from role scoring. Standard damage
// includes adds; time is the whole fight, not alive/active time. Damage (dps)
// ends at the mapped boss's real death LINE, retaining the opening event and
// killing hit. Search only this fight's retained lines, up to one second after
// ENCOUNTER_END (EndMs), independently of the server duration. Without an
// eligible death line, use the complete encounter's duration for both the
// numerator and denominator. Healing (hps) ends when combat ends, never at a
// boss death: every heal row up to HealingCreditEndMs (inclusive, by time),
// over that same window's length.
// The total saturates at int64 max (reported) instead of wrapping on crafted amounts.
// For hps it also returns the shield absorbs credited to id as the caster in the
// same window: evidence only, never added to the compared total (saturating).
func foreverCompared(f model.Fight, id string, bossID int64, metric string) (int64, int64, bool, int64) {
	events := ordered(f.Events)
	end := f.StartMs + f.DurationMs.V
	deathLimit := f.EndMs + int64(time.Second/time.Millisecond)
	last := len(events)
	for i, e := range events {
		if e.TimeMs < f.StartMs || e.TimeMs > deathLimit || !e.IsDeath() {
			continue
		}
		pieces := strings.Split(e.Dst.ID, "-")
		if len(pieces) < 6 || pieces[0] != "Creature" && pieces[0] != "Vehicle" {
			continue
		}
		npc, err := strconv.ParseInt(pieces[5], 10, 64)
		if err == nil && npc == bossID {
			end, last = e.TimeMs, i+1
			break
		}
	}
	if metric == "hps" {
		end, last = HealingCreditEndMs(f), len(events)
	}
	players := map[string]bool{}
	for _, p := range f.Players {
		players[p.ID] = true
	}
	root := func(actor string) string {
		// Owners are normally flattened by fights; bound defensive chain traversal.
		for n := 0; n <= len(f.Owners); n++ {
			next := f.Owners[actor]
			if next == "" {
				return actor
			}
			actor = next
		}
		return "" // cycle cannot establish a player owner
	}
	total, saturated := int64(0), false
	add := func(v int64) { // effective amounts are never negative
		if v > math.MaxInt64-total {
			total, saturated = math.MaxInt64, true
		} else {
			total += v
		}
	}
	absorbs := int64(0)
	for _, e := range events[:last] {
		if metric == "hps" && e.Kind == model.Absorb && e.TimeMs >= f.StartMs && e.TimeMs <= end && root(e.Caster.ID) == id && e.Amount.Present {
			// A line without a logged amount adds nothing (browse skips it too).
			absorbs += min(max(int64(0), e.Amount.V), math.MaxInt64-absorbs)
		}
		if e.TimeMs < f.StartMs || e.TimeMs > end || root(e.Src.ID) != id {
			continue
		}
		if metric == "hps" {
			if e.Kind == model.Heal {
				add(effective(e.Amount, e.Overheal))
			}
		} else if e.Kind == model.Absorb && slices.Contains(f.BossUnits, e.Dst.ID) {
			// Standard damage includes adds, but only boss barriers count.
			add(effective(e.Amount, model.Opt{}))
		} else if e.Kind == model.Damage && e.Stream != model.SwingSource && e.Dst.ID != "" && e.Dst.Flags&0x10 == 0 && !players[root(e.Dst.ID)] {
			add(effective(e.Amount, e.Overkill))
		}
	}
	return total, end - f.StartMs, saturated, absorbs
}
