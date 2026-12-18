package pipeline

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// d32TwoAttempts is a dps night on one boss: pull 1 a 4:18 wipe where the
// player is 0/100 on Output, pull 2 a kill where they are 50/100.
func d32TwoAttempts(t *testing.T, died bool) ExplainInput {
	in := dpsInput(t)
	wipe := explainFight("w", false)
	wipe.StartMs, wipe.DurationMs = 1_000_000, model.Some(258_000)
	wipe.EndMs = wipe.StartMs + 258_000
	kill := explainFight("f1", true)
	kill.StartMs, kill.EndMs = 2_000_000, 2_060_000
	in.Fights = map[string]model.Fight{"w": wipe, "f1": kill}
	k := in.Night.Fights[0]
	k.Parts = append([]model.Part(nil), k.Parts...)
	k.Parts[0] = part("output", 500, counts("boss_damage", 3000, "fight_ms", 60000, "alive_ms", 60000, "measured.boss_damage", 1, "points_tenths.boss_damage", 500))
	w := in.Night.Fights[0]
	w.FightID = "w"
	in.Night.Fights = []model.FightScore{w, k}
	in.Summary.Parts["output"] = rat(250)
	in.Deaths = nil
	if died {
		in.Deaths = []DeathView{{Fight: "Old Gloomlurker", Player: "P1", KilledBy: "Shadow Bolt", Cause: "unavoidable", fightID: "w", timeMs: wipe.StartMs + 34_000}}
	}
	return in
}

func d32OutputLine(t *testing.T, in ExplainInput) string {
	why, _ := raiderCard(nil, in)
	for _, l := range why {
		if strings.HasPrefix(l, "Output ") {
			return l
		}
	}
	t.Fatalf("no Output line: %q", why)
	return ""
}

// COMPILED D32 (AST1106T should-fix): the example names the pull and its
// result, adds the player's death time when they died in it, and the
// bracketed points read as the night-wide gap.
func TestD32ExampleNamesThePullAndTheDeath(t *testing.T) {
	l := d32OutputLine(t, d32TwoAttempts(t, true))
	for _, want := range []string{
		"weighted points) across the night.",
		"Example: pull 1, Old Gloomlurker (wipe), 0.0/100.",
		"You died at 0:34 of 4:18.",
	} {
		if !strings.Contains(l, want) {
			t.Errorf("missing %q in %q", want, l)
		}
	}
	if strings.Contains(l, "(kill)") || strings.Contains(l, "pull 2") {
		t.Errorf("names the kill: %q", l)
	}
	if l := d32OutputLine(t, d32TwoAttempts(t, false)); strings.Contains(l, "You died") {
		t.Errorf("no death in that pull, but: %q", l)
	}
	// A one-pull card on the night's second boss pull: the prefix and the
	// example name the same pull.
	in := d32TwoAttempts(t, false)
	in.Night.Fights = in.Night.Fights[1:]
	why, _ := raiderCard(nil, in)
	for _, l := range why {
		if strings.Contains(l, "Example:") && (!strings.HasPrefix(l, "Pull 2: ") || !strings.Contains(l, "Example: pull 2, Old Gloomlurker (kill)")) {
			t.Errorf("one-pull card names two different pulls: %q", l)
		}
	}
}

// COMPILED D32 (T2): the death sentence on the example uses only a death from
// the example's own pull. Here the player lives through pull 1 (the wipe, the
// example) and dies in pull 2 (the kill); pull 1 stays the example and gets
// no death sentence.
func TestD32ExampleDeathIsFromTheExamplePull(t *testing.T) {
	in := d32TwoAttempts(t, false)
	kill := in.Fights["f1"]
	in.Deaths = []DeathView{{Fight: "Old Gloomlurker", Player: "P1", KilledBy: "Shadow Bolt", Cause: "unavoidable", fightID: "f1", timeMs: kill.StartMs + 50_000}}
	l := d32OutputLine(t, in)
	if !strings.Contains(l, "Example: pull 1, Old Gloomlurker (wipe), 0.0/100.") {
		t.Errorf("pull 1 is no longer the example: %q", l)
	}
	if strings.Contains(l, "You died") {
		t.Errorf("death from pull 2 told on pull 1's example: %q", l)
	}
}

// COMPILED D32 (N7): "of m:ss" is the fight's published length, not end minus
// start. The wipe publishes 4:18 but its end lies 5:00 after its start.
func TestD32ExampleUsesThePublishedFightLength(t *testing.T) {
	in := d32TwoAttempts(t, true)
	wipe := in.Fights["w"]
	wipe.EndMs = wipe.StartMs + 300_000
	in.Fights["w"] = wipe
	l := d32OutputLine(t, in)
	if !strings.Contains(l, "You died at 0:34 of 4:18.") {
		t.Errorf("want the published length 4:18: %q", l)
	}
	if strings.Contains(l, "of 5:00") {
		t.Errorf("used end minus start: %q", l)
	}
}
