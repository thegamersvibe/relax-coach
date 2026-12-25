package result

import (
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// ValidateFrame is the part of the night file's check that needs no scores:
// configVersion, roster identity and fight ids and outcomes. Encode runs it
// first; the find pass runs it alone, so it never names a night whose night
// file this refuses.
func ValidateFrame(in Input) error {
	_, _, err := validateFrame(in)
	return err
}

func validateFrame(in Input) (map[string]bool, map[string]model.Fight, error) {
	if strings.TrimSpace(in.ConfigVersion) == "" {
		return nil, nil, fmt.Errorf("result: missing configVersion")
	}
	if in.NightMode != "" && in.NightMode != "killsOnly" {
		return nil, nil, fmt.Errorf("result: unknown nightMode %q", in.NightMode)
	}
	names, ids := map[string]bool{}, map[string]bool{}
	for _, p := range in.Roster {
		if p.Name == "" || p.ID == "" || names[p.Name] || ids[p.ID] {
			return nil, nil, fmt.Errorf("result: missing or duplicate roster identity")
		}
		names[p.Name], ids[p.ID] = true, true
	}
	fights := map[string]model.Fight{}
	for _, f := range in.Fights {
		if _, ok := fights[f.ID]; ok || f.ID == "" {
			return nil, nil, fmt.Errorf("result: missing or duplicate fight id")
		}
		if f.Boss && !f.Partial && (f.EncounterID == 0 || !f.DurationMs.Present || !f.Success.Present) {
			return nil, nil, fmt.Errorf("result: complete boss missing encounterId, durationMs or outcome")
		}
		fights[f.ID] = f
		if f.Success.Present && f.Success.V != 0 && f.Success.V != 1 {
			return nil, nil, fmt.Errorf("result: unknown fight outcome")
		}
	}
	return ids, fights, nil
}

func validate(in Input) error {
	ids, fights, err := validateFrame(in)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, n := range in.Scores {
		// The caller's roster is the publication boundary. Extra scored actors do
		// not become file entries (the officer page makes the same projection).
		if !ids[n.PlayerID] {
			continue
		}
		if seen[n.PlayerID] {
			return fmt.Errorf("result: duplicate scored player")
		}
		seen[n.PlayerID] = true
		if err := validateTotal(n.Tenths, n.Coverage); err != nil {
			return err
		}
		if n.Rank.Present && (n.Rank.V < 1 || !n.Tenths.Present) {
			return fmt.Errorf("result: invalid rank")
		}
		// An opted-in raid night publishes unrankedReason: only the scorer's
		// closed, name-free list may be written, and only on an unranked row.
		if in.IncludeCoverageDetail && in.Kind == model.RunRaid && n.UnrankedReason != "" {
			if !model.KnownUnrankedReason(n.UnrankedReason) {
				return fmt.Errorf("result: unknown unranked reason")
			}
			if n.Rank.Present {
				return fmt.Errorf("result: unranked reason on a ranked row")
			}
		}
		seenFights := map[string]bool{}
		for _, f := range n.Fights {
			original, ok := fights[f.FightID]
			if !ok || seenFights[f.FightID] || f.PlayerID != n.PlayerID {
				return fmt.Errorf("result: invalid score fight reference")
			}
			seenFights[f.FightID] = true
			member := false
			for _, p := range original.Players {
				if p.ID == n.PlayerID {
					member = true
				}
			}
			if !member {
				return fmt.Errorf("result: scored player missing from fight")
			}
			if err := validateTotal(f.Tenths, f.Coverage); err != nil {
				return err
			}
			switch f.Role {
			case "", "tank", "healer", "dps":
			default:
				return fmt.Errorf("result: unknown role")
			}
			for _, flag := range f.Flags {
				switch flag {
				case "lowConfidenceFight", "partialFight", "uncalibratedSpec", "differentBuild":
				default:
					return fmt.Errorf("result: unknown or misplaced flag")
				}
			}
			parts := map[string]bool{}
			for _, p := range f.Parts {
				if parts[p.Name] {
					return fmt.Errorf("result: duplicate part")
				}
				parts[p.Name] = true
				if err := validatePart(p); err != nil {
					return err
				}
			}
		}
		// An opted-in writer checks the per-part reasons it would publish (D4).
		if in.IncludePartReasons {
			if err := reasonsOf(model.Actor{ID: n.PlayerID}, n, in, keptFights(in.Kind, in.Fights)).validate(); err != nil {
				return err
			}
		}
	}
	// 53-bit JSON integer ceiling, derived from the signed 63-bit integer limit.
	const maxSourceBytes = math.MaxInt64 >> 10
	if in.Source.Bytes < 0 || in.Source.Bytes > maxSourceBytes {
		return fmt.Errorf("result: sourceLog.bytes outside safe integer range")
	}
	if in.Source.SHA256 != "" && !lowerHash(in.Source.SHA256) {
		return fmt.Errorf("result: sourceLog.sha256 must be 64 lowercase hex characters")
	}
	return nil
}
func lowerHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func validateTotal(points model.Opt, coverage int) error {
	const tenthsPerPoint = 10
	if coverage < 0 || coverage > 100 || points.Present && (points.V < 0 || points.V > 100*tenthsPerPoint) {
		return fmt.Errorf("result: score or coverage outside range")
	}
	return nil
}

// Repeat the model-only publication contract, not the scoring algorithm. The
// application also calls score.Validate; this guards direct result consumers.
func validatePart(p model.Part) error {
	if p.NotBuilt && (p.Tenths.Present || p.Coverage != 0 || p.Provisional || p.Baseline != "") {
		return fmt.Errorf("result: not-built part has measured metadata")
	}
	switch p.Name {
	case "output", "activity", "mechanics", "utility", "preparation", "mana":
	default:
		return fmt.Errorf("result: unknown part")
	}
	if !p.Tenths.Present {
		return nil
	}
	if err := validateTotal(p.Tenths, p.Coverage); err != nil {
		return err
	}
	if p.Coverage == 0 {
		return fmt.Errorf("result: measured part has no coverage")
	}
	if strings.TrimSpace(p.Evidence.Text) == "" || p.Evidence.Counts == nil || utf8.RuneCountInString(p.Evidence.Text) > 200 || len(p.Evidence.AtMs) > 20 {
		return fmt.Errorf("result: missing or oversized part evidence")
	}
	if model.IsExternalBaseline(p.Baseline) != p.BaselineEntries.Present || p.BaselineEntries.Present && p.BaselineEntries.V < 1 {
		return fmt.Errorf("result: invalid baseline entries")
	}
	if p.Name == "output" || p.Name == "activity" {
		switch p.Baseline {
		case "own", "guild", "role":
		default:
			if p.Name != "output" || !model.IsExternalBaseline(p.Baseline) {
				return fmt.Errorf("result: measured output/activity needs a known baseline")
			}
		}
	} else if p.Baseline != "" || p.Provisional {
		return fmt.Errorf("result: baseline metadata on a part without a baseline")
	}
	return nil
}
