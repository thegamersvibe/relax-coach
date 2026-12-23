package pipeline

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type actPull struct {
	kill bool
	c    []any
}

// actInput is a night whose pulls hold only an activity part.
func actInput(t *testing.T, role string, pulls ...actPull) ExplainInput {
	in := dpsInput(t)
	fs := in.Night.Fights[0]
	in.Night.Fights, in.Fights = nil, map[string]model.Fight{}
	for i, p := range pulls {
		id := fmt.Sprintf("a%d", i)
		in.Fights[id] = explainFight(id, p.kill)
		row := fs
		row.FightID, row.Role = id, role
		row.Parts = []model.Part{part("activity", 400, counts(p.c...))}
		in.Night.Fights = append(in.Night.Fights, row)
	}
	in.Summary.Role, in.Summary.ExcludedParts = role, nil
	for name := range in.Summary.Parts {
		delete(in.Summary.Parts, name)
	}
	in.Summary.Parts["activity"] = rat(400)
	return in
}

// cardLine is the player's stored Activity line: the last step before the
// night file, inside the site's line limit so nothing of it is cut.
func cardLine(t *testing.T, in ExplainInput) string {
	t.Helper()
	why, _ := raiderCard(nil, in)
	i := slices.IndexFunc(why, func(l string) bool { return strings.Contains(l, "Activity ") })
	if i < 0 {
		t.Fatalf("no activity line: %q", why)
	}
	if n := len(utf16.Encode([]rune(why[i]))); n > result.ExplainMaxLineUnits {
		t.Fatalf("%d UTF-16 units: %q", n, why[i])
	}
	return why[i]
}

// The stored why line names what Activity was really compared with: public
// players of the spec on that boss, the spec over all bosses, or our own raid,
// and on a wipe that the pull's own level was taken out.
func TestExplainSpecActivity(t *testing.T) {
	whole := func(active, num, den int, more ...any) []any {
		return append([]any{"active_ms", active, "fight_ms", 60000, "alive_ms", 60000, "baseline_active_num", num, "baseline_active_den", den}, more...)
	}
	spec := func(active, num, den int) []any {
		return whole(active, num, den, "spec_active_entries", 20, "spec_active_top_ppm", 900000)
	}
	pooled := func(c []any) []any { return append(c, "spec_active_pooled", 1) }
	role := func(active, num, den int) []any { return whole(active, num, den, "baseline_players", 4) }
	need := func(c []any, ms, active, dry int) []any {
		return append(c, "need_ms", ms, "need_active_ms", active, "forced_idle_ms", dry)
	}
	const (
		kill    = "Example: pull 1, Old Gloomlurker (kill), 40.0/100. Against "
		wipe    = "Example: pull 1, Old Gloomlurker (wipe), 40.0/100. Against "
		healing = "): active 40.0% of the time someone needed healing"
	)
	for name, tc := range map[string]struct {
		role  string
		pulls []actPull
		want  string
	}{
		"kill":        {"dps", []actPull{{true, spec(36000, 7, 10)}, {true, spec(36000, 8, 10)}}, kill + "public players of your spec on this boss."},
		"kill_pooled": {"dps", []actPull{{true, pooled(spec(36000, 7, 10))}}, kill + "public players of your spec over all bosses."},
		"kill_role":   {"dps", []actPull{{true, role(36000, 7, 10)}}, kill + "our own raid."},
		"wipe":        {"tank", []actPull{{false, spec(36000, 7, 10)}}, wipe + "public players of your spec on this boss, with the pull's own level taken out."},
		"wipe_pooled": {"dps", []actPull{{false, pooled(spec(36000, 7, 10))}}, wipe + "public players of your spec over all bosses, with the pull's own level taken out."},
		"wipe_role":   {"dps", []actPull{{false, role(36000, 7, 10)}}, wipe + "our own raid."},
		"healer":      {"healer", []actPull{{true, need(spec(36000, 3, 4), 50000, 20000, 0)}}, healing + " against 75.0% for public players of your spec on the boss"},
		"healer_pooled": {"healer", []actPull{{true, pooled(need(spec(36000, 3, 4), 50000, 20000, 0))}},
			healing + " against 75.0% for public players of your spec over all bosses"},
		"healer_wipe": {"healer", []actPull{{false, need(spec(36000, 3, 4), 50000, 20000, 0)}},
			healing + " against 75.0% for public players of your spec on the boss; wipes: the pull's own level taken out"},
		"healer_equal": {"healer", []actPull{{true, need(spec(36000, 2, 5), 50000, 20000, 0)}}, healing + " against 40.0% for public players of your spec on the boss"},
		"healer_role":  {"healer", []actPull{{true, need(role(36000, 1, 2), 50000, 20000, 0)}}, healing + " against 50.0% for our own raid"},
		"healer_dry": {"healer", []actPull{{true, need(spec(36000, 3, 4), 60000, 20000, 10000)}},
			healing + " (10 s dry with every mana recovery on cooldown left out) against 75.0% for public players of your spec on the boss"},
		"healer_mixed": {"healer", []actPull{{false, need(spec(36000, 3, 4), 50000, 20000, 0)}, {true, need(role(36000, 1, 2), 50000, 20000, 0)}},
			healing + " against 62.5% for public players of your spec on the boss (1 pull), our own raid (1); wipes: the pull's own level taken out"},
		"healer_all_dry": {"healer", []actPull{{false, need(spec(36000, 3, 4), 300000, 80000, 100000)}, {true, pooled(need(spec(36000, 3, 4), 50000, 20000, 0))}, {true, need(role(36000, 1, 2), 50000, 20000, 0)}},
			healing + " (100 s dry left out) against 70.8% for public players of your spec on the boss (1 pull), over all bosses (1), our own raid (1); wipes: the pull's own level taken out"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := cardLine(t, actInput(t, tc.role, tc.pulls...)); !strings.HasSuffix(got, tc.want) {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// Output against public players is named the same way, on the pull shown.
func TestExplainOutputSource(t *testing.T) {
	for baseline, want := range map[string]string{
		"external:warcraft-logs:2026-12-16": "public players of your spec on this boss.",
		"role":                              "our own raid.",
	} {
		in := dpsInput(t)
		p := part("output", 800, counts("compared_total", 120000, "compared_ms", 60000, "baseline_median_num", 1600, "baseline_median_den", 1, "baseline_damage_num", 1, "baseline_damage_den", 10, "measured.forever_dps", 1))
		p.Baseline = baseline
		in.Night.Fights[0].Parts[0] = p
		in.Summary.Parts["output"] = rat(800)
		why, _ := raiderCard(nil, in)
		if !slices.ContainsFunc(why, func(l string) bool {
			return strings.Contains(l, "Output ") && strings.Contains(l, "80.0/100. Against "+want)
		}) {
			t.Errorf("%s: %q", baseline, why)
		}
	}
}
