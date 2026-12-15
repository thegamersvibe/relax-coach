package result

import (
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
// Red scaffold: the writer emits nothing yet.
func reasonsOf(p model.Actor, s model.NightScore, in Input, fights []model.Fight) playerReasons {
	return playerReasons{}
}

// validate is the D4 writer check: an opted-in writer refuses anything else
// before publication.
func (r playerReasons) validate() error {
	return nil
}
