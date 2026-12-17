package pipeline

import (
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// manaHealerInput: a healer night with one pull, dry for 41 s with nothing
// drunk (the 16 Dec S2 shape) and need-aware Activity.
func manaHealerInput(t *testing.T) ExplainInput {
	in := dpsInput(t)
	fs := in.Night.Fights[0]
	fs.Role = "healer"
	fs.Parts = []model.Part{
		part("activity", 400, counts("active_ms", 40000, "fight_ms", 60000, "alive_ms", 60000, "need_ms", 50000, "need_active_ms", 20000, "forced_idle_ms", 0, "baseline_active_num", 4, "baseline_active_den", 5, "baseline_players", 3, "measured.active_time", 1, "points_tenths.active_time", 400)),
		part("mana", 0, counts("dry_episodes", 1, "dry_opportunities", 1, "dry_credited", 0, "dry_ready_ms", 41000, "mana_min_pct", 1, "mana_last_pct", 8, "used.mana_potion", 0, "used.dark_rune", 0, "stock_known", 0, "measured.dry_recovery", 1, "points_tenths.dry_recovery", 0)),
	}
	in.Night.Fights = []model.FightScore{fs}
	in.Summary.Role = "healer"
	in.Summary.Parts = map[string]*big.Rat{"activity": rat(400), "mana": rat(0)}
	in.Summary.ExcludedParts = nil
	return in
}

// Scoring 1.10.5 section 13.5 and 13.2: the mana line is always shown on a
// healer night, and need-aware Activity names the time someone needed
// healing.
func TestExplainManaLine(t *testing.T) {
	why, _ := explainShown(manaHealerInput(t))
	want := "Mana: 0 mana potions, 0 Dark Runes; lowest 1%, finished 8%; dry for 41 s with a recovery ready; stock unknown."
	if !slices.Contains(why, want) {
		t.Fatalf("no mana line: %q", why)
	}
	if !slices.ContainsFunc(why, func(l string) bool {
		return strings.HasPrefix(l, "Activity ") && strings.Contains(l, "active 40.0% of the time someone needed healing")
	}) {
		t.Fatalf("no need-aware activity driver: %q", why)
	}
	dps, _ := explainShown(dpsInput(t))
	if slices.ContainsFunc(dps, func(l string) bool { return strings.HasPrefix(l, "Mana:") }) {
		t.Fatalf("a mana line on a dps night: %q", dps)
	}
}
