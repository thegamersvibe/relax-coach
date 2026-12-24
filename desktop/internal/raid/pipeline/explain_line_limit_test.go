package pipeline

import (
	"strings"
	"testing"
)

// A Why line names whom the player was compared with, whole, also when it
// would pass the site's 240 characters: the boss name gives way, then the
// note on his death. (cardLine refuses a line over the limit.)
func TestExplainLineLimitKeepsComparison(t *testing.T) {
	pull := []any{"active_ms", 24000, "fight_ms", 60000, "alive_ms", 60000, "baseline_active_num", 7, "baseline_active_den", 10, "spec_active_entries", 20, "spec_active_top_ppm", 900000, "spec_active_pooled", 1}
	const against = " Against public players of your spec over all bosses, with the pull's own level taken out."
	const died = " You died at 0:30 of 1:00."
	for _, tc := range []struct {
		name        string
		dead        bool
		whole, note bool
	}{
		{"Old Gloomlurker", false, true, false},
		{"Old Gloomlurker", true, true, true},
		{strings.Repeat("x", 45), false, true, false},
		{strings.Repeat("x", 45), true, true, false},
		{strings.Repeat("x", 60), false, false, false},
		{strings.Repeat("x", 60), true, false, false},
		{strings.Repeat("\U0001F409", 40), false, false, false}, // two units each
		{strings.Repeat("x", 300), true, false, false},
	} {
		in := actInput(t, "tank", actPull{false, pull})
		f := in.Fights["a0"]
		f.Name = tc.name
		in.Fights["a0"], in.Deaths = f, nil
		if tc.dead {
			in.Deaths = []DeathView{{fightID: f.ID, timeMs: f.StartMs + 30000}}
		}
		got := cardLine(t, in)
		if !strings.Contains(got, " (wipe), 40.0/100."+against) {
			t.Errorf("%d letters: the comparison is cut: %q", len([]rune(tc.name)), got)
		}
		if strings.Contains(got, tc.name+" (wipe)") != tc.whole || !tc.whole && !strings.Contains(got, string([]rune(tc.name)[:20])) || !tc.whole && !strings.Contains(got, "… (wipe)") {
			t.Errorf("%d letters: boss name: %q", len([]rune(tc.name)), got)
		}
		if strings.HasSuffix(got, died) != tc.note || !tc.note && !strings.HasSuffix(got, against) {
			t.Errorf("%d letters: note on the death, want %v: %q", len([]rune(tc.name)), tc.note, got)
		}
	}
}

// The longest healer comparison keeps its end with three-digit pull counts.
func TestExplainLineLimitMixedNight(t *testing.T) {
	need := []any{"active_ms", 24000, "fight_ms", 60000, "alive_ms", 60000, "baseline_active_num", 7, "baseline_active_den", 10, "need_ms", 300000, "need_active_ms", 80000, "forced_idle_ms", 100000}
	spec := append(need[:len(need):len(need)], "spec_active_entries", 20, "spec_active_top_ppm", 900000)
	var pulls []actPull
	for range 100 {
		pulls = append(pulls, actPull{false, spec}, actPull{false, append(spec[:len(spec):len(spec)], "spec_active_pooled", 1)}, actPull{true, need})
	}
	got := cardLine(t, actInput(t, "healer", pulls...))
	const want = "on the boss (100 pulls), over all bosses (100), our own raid (100); wipes: own level taken out"
	if !strings.HasSuffix(got, want) {
		t.Fatalf("\n got %q\nwant %q", got, want)
	}
}
