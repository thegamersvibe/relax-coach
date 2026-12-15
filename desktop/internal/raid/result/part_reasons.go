package result

import (
	"fmt"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// PartReasonsReady is the production reader-readiness switch for the optional
// per-part reasons (players[name].partReasons and players[name].night.
// noRankCause, 1.9.12 D1/D2). Every production night writer reads it, as it
// reads CoverageDetailReady. It stays off until the strict site reader that
// accepts both keys is deployed; with it off the night file is byte-identical
// to the file without the keys.
const PartReasonsReady = false

// The closed lists of the per-part reasons. A new value needs a spec, both
// validators and the site parity test.
const (
	PartReasonPartOutput   = "output"
	PartReasonFormUnclear  = "form_unclear"
	NoRankCauseFormUnclear = "form_unclear"
)

// PartReasonParts, PartReasonReasons and NoRankCauses return the closed lists,
// each in a fresh slice.
func PartReasonParts() []string   { return []string{PartReasonPartOutput} }
func PartReasonReasons() []string { return []string{PartReasonFormUnclear} }
func NoRankCauses() []string      { return []string{NoRankCauseFormUnclear} }

// partReason is one partReasons entry: the player's output part on that fight
// is not applicable for unclear druid form (model.Part.OutputNotApplicable).
// The ms values are the part's druid_form_* evidence counts, copied as-is.
type partReason struct {
	fightID, part, reason    string
	bearMs, catMs, unknownMs int64
}

func (r partReason) object() object {
	return object{"fightId": r.fightID, "part": r.part, "reason": r.reason, "bearMs": r.bearMs, "catMs": r.catMs, "unknownMs": r.unknownMs}
}

// playerReasons is what the writer would publish for one player, plus the
// facts the D4 checks read: the night's unrankedReason and, for each fight row
// the player has in the file, whether its parts.output is non-null.
type playerReasons struct {
	entries        []partReason
	noRankCause    string
	unrankedReason string
	outputs        map[string]bool // fight id -> parts.output is non-null
}

// reasonsOf derives the player's partReasons and noRankCause from the scorer's
// result, for the fights the file keeps and in their order. A fight gets an
// entry only when the player has a row there and his output part is not
// applicable. noRankCause follows model.NightScore.OutputFormUnclearOnEveryPull
// and is written only beside a written unrankedReason (raid, coverage detail).
func reasonsOf(p model.Actor, s model.NightScore, in Input, fights []model.Fight) playerReasons {
	out := playerReasons{unrankedReason: s.UnrankedReason, outputs: map[string]bool{}}
	for _, f := range fights {
		if !slices.ContainsFunc(f.Players, func(a model.Actor) bool { return a.ID == p.ID }) {
			continue
		}
		var fs model.FightScore
		for _, v := range s.Fights {
			if v.FightID == f.ID {
				fs = v
				break
			}
		}
		out.outputs[f.ID] = false
		for _, part := range fs.Parts {
			if part.Name != "output" {
				continue
			}
			out.outputs[f.ID] = part.Tenths.Present
			if part.OutputNotApplicable() {
				c := part.Evidence.Counts
				out.entries = append(out.entries, partReason{fightID: f.ID, part: PartReasonPartOutput, reason: PartReasonFormUnclear, bearMs: c["druid_form_bear_ms"], catMs: c["druid_form_cat_ms"], unknownMs: c["druid_form_unknown_ms"]})
			}
		}
	}
	if in.Kind == model.RunRaid && in.IncludeCoverageDetail && s.UnrankedReason != "" && s.OutputFormUnclearOnEveryPull() {
		out.noRankCause = NoRankCauseFormUnclear
	}
	return out
}

// validate is the D4 writer check: an opted-in writer refuses anything else
// before publication.
func (r playerReasons) validate() error {
	seen := map[[2]string]bool{}
	reasons := map[string]bool{}
	for _, e := range r.entries {
		if !slices.Contains(PartReasonParts(), e.part) || !slices.Contains(PartReasonReasons(), e.reason) {
			return fmt.Errorf("result: unknown part reason")
		}
		if e.bearMs < 0 || e.catMs < 0 || e.unknownMs < 0 {
			return fmt.Errorf("result: negative part reason time")
		}
		key := [2]string{e.fightID, e.part}
		if seen[key] {
			return fmt.Errorf("result: duplicate part reason")
		}
		seen[key] = true
		if nonNull, ok := r.outputs[e.fightID]; !ok || nonNull {
			return fmt.Errorf("result: part reason on a fight without a null output")
		}
		reasons[e.fightID] = true
	}
	if r.noRankCause == "" {
		return nil
	}
	if !slices.Contains(NoRankCauses(), r.noRankCause) {
		return fmt.Errorf("result: unknown no-rank cause")
	}
	if r.unrankedReason != model.CorePartReason("output") {
		return fmt.Errorf("result: no-rank cause without the output core reason")
	}
	for id, nonNull := range r.outputs {
		if !reasons[id] && nonNull {
			return fmt.Errorf("result: no-rank cause beside a scored output")
		}
	}
	return nil
}
