package pipeline

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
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

func activityLine(t *testing.T, in ExplainInput) string {
	t.Helper()
	why, _ := explainShown(in)
	i := slices.IndexFunc(why, func(l string) bool { return strings.HasPrefix(l, "Activity ") })
	if i < 0 {
		t.Fatalf("no activity line: %q", why)
	}
	if n := len(utf16.Encode([]rune(why[i]))); n > 256 {
		t.Fatalf("%d UTF-16 units: %q", n, why[i])
	}
	_, driver, _ := strings.Cut(why[i], ": ")
	return driver
}

// The why line names what Activity was really compared with.
func TestExplainSpecActivity(t *testing.T) {
	whole := func(active, num, den int, more ...any) []any {
		return append([]any{"active_ms", active, "fight_ms", 60000, "alive_ms", 60000, "baseline_active_num", num, "baseline_active_den", den}, more...)
	}
	spec := func(active, num, den int) []any {
		return whole(active, num, den, "spec_active_entries", 20, "spec_active_top_ppm", 900000)
	}
	role := func(active, num, den int) []any { return whole(active, num, den, "baseline_players", 4) }
	need := func(c []any, ms, active int) []any {
		return append(c, "need_ms", ms, "need_active_ms", active, "forced_idle_ms", 0)
	}
	const pull = " of the pull (casts, global cooldowns and melee) against "
	for name, tc := range map[string]struct {
		role  string
		pulls []actPull
		want  string
	}{
		"kills": {"dps", []actPull{{true, spec(36000, 7, 10)}, {true, spec(36000, 8, 10)}},
			"active 60.0%" + pull + "75.0% for the middle player of his spec on these bosses (Warcraft Logs)"},
		"kills_and_wipes": {"dps", []actPull{{true, spec(36000, 7, 10)}, {false, spec(36000, 8, 10)}},
			"active 60.0%" + pull + "75.0% for the middle player of his spec on these bosses (Warcraft Logs), wipes adjusted to our raid"},
		"mixed": {"dps", []actPull{{true, spec(36000, 7, 10)}, {false, spec(36000, 8, 10)}, {true, role(36000, 9, 10)}},
			"active 60.0%" + pull + "80.0% weighted by pull length: the middle player of his spec on 2 pulls (Warcraft Logs, wipes adjusted to our raid), a role median of our raid on 1 pull"},
		"role_only": {"dps", []actPull{{true, role(36000, 7, 10)}},
			"active 60.0%" + pull + "a role median of 70.0% weighted by pull length"},
		"healer": {"healer", []actPull{{true, need(spec(36000, 3, 4), 50000, 20000)}},
			"active 40.0% of the time someone needed healing against 75.0% for the middle player of his spec on these bosses (Warcraft Logs)"},
		"healer_mixed": {"healer", []actPull{{false, need(spec(36000, 3, 4), 50000, 20000)}, {true, need(role(36000, 1, 2), 50000, 20000)}},
			"active 40.0% of the time someone needed healing against 62.5% weighted by that time: the middle player of his spec on 1 pull (Warcraft Logs, wipes adjusted to our raid), a role median of our raid on 1 pull"},
		"healer_mixed_dry": {"healer", []actPull{{false, append(whole(36000, 3, 4, "spec_active_entries", 20), "need_ms", 300000, "need_active_ms", 80000, "forced_idle_ms", 100000)}, {true, need(role(36000, 1, 2), 50000, 20000)}},
			"active 40.0% of the time someone needed healing (100 s dry left out) against 70.0%: the middle player of his spec on 1 pull (Warcraft Logs, wipes adjusted to our raid), a role median of our raid on 1 pull"},
		"healer_role_only": {"healer", []actPull{{true, need(role(36000, 1, 2), 50000, 20000)}},
			"active 40.0% of the time someone needed healing"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := activityLine(t, actInput(t, tc.role, tc.pulls...)); got != tc.want {
				t.Fatalf("\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}
