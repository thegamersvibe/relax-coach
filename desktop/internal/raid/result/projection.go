package result

import (
	"fmt"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func optional(v model.Opt) any {
	if !v.Present {
		return nil
	}
	return v.V
}
func text(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func points(v model.Opt) any {
	if !v.Present {
		return nil
	}
	return decimal{v.V, 10}
}
func stringsArray(values []string) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		out = append(out, v)
	}
	return out
}
func timePair(f model.Fight, runOffset int8) object {
	offset := int(runOffset)
	if len(f.Events) > 0 {
		offset = int(f.Events[0].OffsetH)
	}
	return object{"timeMs": f.StartMs, "offsetH": offset}
}
func fightObject(f model.Fight, runOffset int8) object {
	kind := "pull"
	var encounter, duration, outcome any
	if f.Boss {
		kind = "boss"
		if f.EncounterID != 0 {
			encounter = f.EncounterID
		}
		duration = optional(f.DurationMs)
		if f.Success.Present {
			if f.Success.V == 1 {
				outcome = "kill"
			} else if f.Success.V == 0 {
				outcome = "wipe"
			}
		}
	} else {
		duration = f.EndMs - f.StartMs
	}
	name := f.Name
	if name == "" {
		name = "Unnamed fight"
		if f.EncounterID != 0 {
			name = fmt.Sprintf("Encounter %d", f.EncounterID)
		}
	}
	return object{"id": f.ID, "type": kind, "name": name, "encounterId": encounter, "start": timePair(f, runOffset), "durationMs": duration, "outcome": outcome, "partial": f.Partial}
}
func evidenceObject(e model.Evidence) object {
	counts := object{}
	for k, v := range e.Counts {
		counts[k] = v
	}
	times := make([]any, 0, len(e.AtMs))
	for _, v := range e.AtMs {
		times = append(times, v)
	}
	return object{"text": e.Text, "counts": counts, "atMs": times}
}
func partObject(p model.Part, includeSpecs bool) any {
	if !p.Tenths.Present {
		return nil
	}
	out := object{"score": points(p.Tenths), "coverage": decimal{int64(p.Coverage), 100}, "baseline": text(p.Baseline), "provisional": p.Provisional, "evidence": evidenceObject(p.Evidence)}
	if includeSpecs && p.BaselineEntries.Present {
		out["baselineEntries"] = p.BaselineEntries.V
	}
	return out
}

// The reader also closes the vocabulary of both excludedParts arrays to the
// five base parts, with or without the mana gate (COMPILED D21): a mana part
// that is not built stays visible as parts.mana: null and in the Why line.
func (in Input) publishedParts(parts []string) []string {
	if in.Kind == model.RunRaid {
		for i, name := range parts {
			if name == "mana" {
				return append(parts[:i], parts[i+1:]...)
			}
		}
	}
	return parts
}

func playerFight(f model.Fight, p model.Actor, s model.FightScore, in Input) object {
	parts := object{"output": nil, "activity": nil, "mechanics": nil, "utility": nil, "preparation": nil}
	for _, part := range s.Parts {
		if part.Name == "mana" && in.Kind == model.RunRaid && !in.IncludeMana {
			continue
		}
		parts[part.Name] = partObject(part, in.IncludeSpecs)
	}
	role := s.Role
	if role == "" {
		role = f.Roles[p.ID]
	}
	flags := append([]string{}, s.Flags...)
	if f.Partial {
		found := false
		for _, flag := range flags {
			if flag == "partialFight" {
				found = true
			}
		}
		if !found {
			flags = append(flags, "partialFight")
		}
	}
	row := object{"specId": text(f.Specs[p.ID]), "role": text(role), "score": points(s.Tenths), "coverage": decimal{int64(s.Coverage), 100}, "flags": stringsArray(flags), "parts": parts}
	if excluded := in.publishedParts(s.ExcludedParts()); in.IncludeCoverageDetail && len(excluded) > 0 {
		row["excludedParts"] = stringsArray(excluded)
	}
	return row
}
func playerObject(p model.Actor, in Input, fights []model.Fight) object {
	var s model.NightScore
	for _, n := range in.Scores {
		if n.PlayerID == p.ID {
			s = n
			break
		}
	}
	var class any
	classConflict := false
	classPriority := 0
	rows := object{}
	for _, f := range fights {
		for _, member := range f.Players {
			if member.ID != p.ID {
				continue
			}
			c, priority := f.Classes[p.ID], 0
			if talent := f.TalentClasses[p.ID]; talent != "" {
				c, priority = talent, 1
			}
			if c != "" && priority >= classPriority {
				if priority > classPriority {
					class, classConflict = nil, false
				}
				classConflict = classConflict || class != nil && class != c
				class, classPriority = c, priority
			}
			var fs model.FightScore
			for _, v := range s.Fights {
				if v.FightID == f.ID {
					fs = v
					break
				}
			}
			rows[f.ID] = playerFight(f, p, fs, in)
			break
		}
	}
	if classConflict {
		class = nil
	}
	total := object{"score": points(s.Tenths), "coverage": decimal{int64(s.Coverage), 100}}
	key := "night"
	if in.Kind == model.RunRaid {
		total["rank"] = optional(s.Rank)
		if in.IncludeCoverageDetail && s.UnrankedReason != "" {
			total["unrankedReason"] = s.UnrankedReason
		}
	} else {
		key = "run"
	}
	player := object{"class": class, "flags": nightFlags(s), key: total, "fights": rows, "deaths": []any{}}
	if excluded := in.publishedParts(s.ExcludedParts()); in.IncludeCoverageDetail && len(excluded) > 0 {
		player["excludedParts"] = stringsArray(excluded)
	}
	if in.IncludePartReasons {
		r := reasonsOf(p, s, in, fights)
		if len(r.entries) > 0 {
			entries := make([]any, 0, len(r.entries))
			for _, e := range r.entries {
				entries = append(entries, e.object())
			}
			player["partReasons"] = entries
		}
		if r.noRankCause != "" {
			total["noRankCause"] = r.noRankCause
		}
	}
	if in.Kind == model.RunRaid && in.IncludeBreakdown {
		player["breakdown"] = in.Breakdowns[p.ID].object(s)
	}
	// Trimmed to the site reader's caps; omitted when no line is left.
	if e := in.Explain[p.ID]; in.Kind == model.RunRaid {
		why, next := capExplainLines(e.Why), capExplainLines(e.Next)
		if len(why)+len(next) > 0 {
			player["explain"] = object{"why": stringsArray(why), "next": stringsArray(next)}
		}
	}
	return player
}

func nightFlags(s model.NightScore) []any {
	present := map[string]bool{}
	for _, f := range s.Fights {
		// A missing fight score contributes no points to the night score. Read
		// the scorer's decision; do not infer eligibility from coverage or rank.
		if !f.Tenths.Present {
			continue
		}
		for _, flag := range f.Flags {
			present[flag] = true
		}
	}
	flags := []any{}
	// Flags-table order. newAt60 is unmeasured in phase one; the remaining
	// flags are fight-only. Never promote them or change the per-fight rows.
	for _, flag := range []string{"uncalibratedSpec", "differentBuild"} {
		if present[flag] {
			flags = append(flags, flag)
		}
	}
	return flags
}
