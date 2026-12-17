package pipeline

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// healerDriverShown: the scoring 1.10.5 healer drivers (answered Output,
// need-aware Activity) are rendered Why lines, not only diagnostics (D9,
// second opinion #7): they state a measure the 1.10.4 card never showed.
func healerDriverShown(in ExplainInput, name string, e partEvidence) bool {
	if in.Summary.Role != "healer" {
		return false
	}
	c := e.sum
	switch name {
	case "output":
		return len(e.external) == 0 && in.Config.Scoring.Healer.OutputMethod == cfg.OutputAnswered && c["team_answered"] > 0
	case "activity":
		return c["need_ms"] > 0 && c["need_ms"]-c["forced_idle_ms"] > 0
	}
	return false
}

// switchLines names every officer switch that changed a healer score on the
// counted pulls (D9, second opinion #8c): the team charge and Utility switch
// texts the engine stored, and each debuff whose dispels were switched off,
// by name when the log has it and by aura id.
func switchLines(in ExplainInput) []string {
	counted, _ := countedFights(in)
	var lines []string
	auras := map[int64]bool{}
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil || fs.Role != "healer" {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != "output" && p.Name != "utility" {
				continue
			}
			for _, s := range strings.SplitAfter(p.Evidence.Text, ". ") {
				if s = strings.TrimSpace(s); strings.HasSuffix(s, "turned off by officers.") && !slices.Contains(lines, s) {
					lines = append(lines, s)
				}
			}
			for k := range p.Evidence.Counts {
				if id, err := strconv.ParseInt(strings.TrimPrefix(k, "dispel_off_aura."), 10, 64); err == nil && strings.HasPrefix(k, "dispel_off_aura.") {
					auras[id] = true
				}
			}
		}
	}
	if len(auras) == 0 {
		return lines
	}
	ids := slices.Sorted(maps.Keys(auras))
	var names []string
	for _, id := range ids {
		names = append(names, debuffName(in, id))
	}
	text := names[0]
	if len(names) > 1 {
		text = strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	return append(lines, "Dispels of "+text+" turned off by officers.")
}

// debuffName is "Name (id)" when a counted pull logged the aura's name,
// else "debuff id".
func debuffName(in ExplainInput, id int64) string {
	for _, fs := range in.Night.Fights {
		for _, e := range in.Fights[fs.FightID].Events {
			if e.SpellID == id && e.SpellName != "" && (e.Kind == model.AuraApplied || e.Kind == model.AuraRemoved) {
				return e.SpellName + " (" + strconv.FormatInt(id, 10) + ")"
			}
		}
	}
	return "debuff " + strconv.FormatInt(id, 10)
}

// manaLine is the healer's mana line (scoring 1.10.5 section 13.5): always
// shown on a healer night with a mana part, no points. Recoveries drunk,
// the lowest and the last mana share, the dry time with a recovery ready,
// stock, and any signal officers switched off.
func manaLine(in ExplainInput) string {
	if in.Summary.Role == "healer" && score.ManaAllOff(in.Config) {
		return "Mana: every mana signal turned off by officers." // D9: no part, still named
	}
	counted, _ := countedFights(in)
	used := map[string]int64{}
	var seen, stockKnown bool
	var minPct, lastPct, readyMs int64
	var off string
	for _, fs := range in.Night.Fights {
		if counted[fs.FightID] == nil || fs.Role != "healer" {
			continue
		}
		for _, p := range fs.Parts {
			if p.Name != "mana" {
				continue
			}
			c := p.Evidence.Counts
			for _, r := range in.Config.Healers.ManaRecovery {
				used[r.ID] += c["used."+r.ID]
			}
			if _, ok := c["mana_min_pct"]; ok {
				if !seen || c["mana_min_pct"] < minPct {
					minPct = c["mana_min_pct"]
				}
				seen, lastPct = true, c["mana_last_pct"]
			}
			readyMs += c["dry_ready_ms"]
			stockKnown = stockKnown || c["stock_known"] == 1
			if strings.Contains(p.Evidence.Text, "turned off by officers") {
				off = strings.ToLower(p.Evidence.Text[:1]) + strings.TrimSuffix(p.Evidence.Text[1:], ".")
			}
		}
	}
	if !seen && off == "" && len(used) == 0 {
		return ""
	}
	var drunk []string
	for _, r := range in.Config.Healers.ManaRecovery {
		drunk = append(drunk, fmt.Sprintf("%d %s", used[r.ID], plural1(used[r.ID], r.Name)))
	}
	line := "Mana: " + strings.Join(drunk, ", ")
	if seen {
		line += fmt.Sprintf("; lowest %d%%, finished %d%%", minPct, lastPct)
	}
	if readyMs > 0 {
		line += fmt.Sprintf("; dry for %d s with a recovery ready", readyMs/int64(time.Second/time.Millisecond))
	}
	if !stockKnown {
		line += "; stock unknown"
	}
	if off != "" {
		line += "; " + off
	}
	return line + "."
}

func plural1(n int64, name string) string {
	if n == 1 {
		return name
	}
	return name + "s"
}
