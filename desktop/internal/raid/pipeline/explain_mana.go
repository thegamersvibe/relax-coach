package pipeline

import (
	"fmt"
	"strings"
	"time"
)

// manaLine is the healer's mana line (scoring 1.10.5 section 13.5): always
// shown on a healer night with a mana part, no points. Recoveries drunk,
// the lowest and the last mana share, the dry time with a recovery ready,
// stock, and any signal officers switched off.
func manaLine(in ExplainInput) string {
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
