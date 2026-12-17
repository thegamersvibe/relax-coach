package pipeline

import (
	"slices"
	"strings"
	"testing"
)

// Scoring 1.10.5 section 12.5 (KO8): with the officers' Kills only rule on,
// the Why lines read the kills alone: no "Wipes:" line, and one line names
// the rule and the kills counted.
func TestExplainKillsOnlyLine(t *testing.T) {
	in := dpsInput(t)
	in.Config.Scoring.Night.KillsOnly = true
	in.Config.Scoring.Night.TrashShare, in.Config.Scoring.Night.WipeWeight, in.Config.Scoring.Night.FarmWipeWeight = 0, 0, 0
	in.Config.Scoring.Night.ProgressRule = "off"
	in.Fights["f1"] = explainFight("f1", false) // a wipe
	for _, id := range []string{"k1", "k2"} {
		fs := in.Night.Fights[0]
		fs.FightID = id
		in.Fights[id] = explainFight(id, true)
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	why, _ := explainShown(in)
	if slices.ContainsFunc(why, func(l string) bool { return strings.HasPrefix(l, "Wipes:") }) {
		t.Fatalf("a wipes line under kills only: %q", why)
	}
	want := "Kills only (officer rule): 2 boss kills counted; wipes and trash are not in this score."
	if !slices.Contains(why, want) {
		t.Fatalf("no kills-only line: %q", why)
	}
	in.Config = dpsInput(t).Config
	why, _ = explainShown(in)
	if slices.ContainsFunc(why, func(l string) bool { return strings.HasPrefix(l, "Kills only") }) {
		t.Fatalf("kills-only line with the mode off: %q", why)
	}
}
