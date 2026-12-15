package pipeline

import (
	"maps"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 bear lookup, B5: the Why lines for a DRUID.feral player's output.
// A bear pull names the bear cell and the bear time; an unclear pull says no
// outside comparison was made. Evidence counts are what the engine writes on
// the output part (druid_form_bear_ms, _cat_ms, _unknown_ms).

func druidInput(t *testing.T, p model.Part, tenths int64) ExplainInput {
	in := dpsInput(t)
	f := in.Fights["f1"]
	f.Specs = map[string]string{"p": "DRUID.feral"}
	in.Fights["f1"] = f
	in.Night.Fights[0].Parts[0] = p
	in.Summary.Parts["output"] = rat(tenths)
	return in
}

func TestDruidForm_ExplainAndCounts(t *testing.T) {
	// 13 Dec 3484 shape: bear 58 s of 60 s, the bear cell applied.
	bear := part("output", 800, counts("compared_total", 120000, "compared_ms", 60000, "baseline_median_num", 1600, "baseline_median_den", 1, "measured.forever_dps", 1,
		"druid_form_bear_ms", 58000, "druid_form_cat_ms", 1000, "druid_form_unknown_ms", 1000))
	bear.Baseline, bear.BaselineEntries = "external:forever-logs:2026-12-01", model.Some(60)
	why, _ := explainShown(druidInput(t, bear, 800))
	want := "1.25× the forever-logs median for DRUID.bear on Old Gloomlurker (baseline n=60, 2026-12-01). Compared with bear tanks (Guardian) on this boss: in bear form 97% of the pull"
	if len(why) == 0 || !strings.HasSuffix(why[0], want) {
		t.Fatalf("bear line %q, want suffix %q", why, want)
	}

	// The same counts on a cat pull: the feral cell, today's line.
	cat := part("output", 800, counts("compared_total", 120000, "compared_ms", 60000, "baseline_median_num", 1600, "baseline_median_den", 1, "measured.forever_dps", 1,
		"druid_form_bear_ms", 1000, "druid_form_cat_ms", 58000, "druid_form_unknown_ms", 1000))
	cat.Baseline, cat.BaselineEntries = "external:forever-logs:2026-12-01", model.Some(60)
	why, _ = explainShown(druidInput(t, cat, 800))
	if len(why) == 0 || !strings.HasSuffix(why[0], "1.25× the forever-logs median for DRUID.feral on Old Gloomlurker (baseline n=60, 2026-12-01)") || strings.Contains(why[0], "bear") {
		t.Fatalf("cat line %q", why)
	}

	// 13 Dec 3483 shape: bear 52% / cat 46%, unclear. The role output stays;
	// the line says no outside comparison was made.
	role := dpsInput(t).Night.Fights[0].Parts[0]
	c := maps.Clone(role.Evidence.Counts)
	c["druid_form_bear_ms"], c["druid_form_cat_ms"], c["druid_form_unknown_ms"], c["druid_form_unclear"] = 31200, 27600, 1200, 1
	role.Evidence.Counts = c
	why, _ = explainShown(druidInput(t, role, 0))
	unclear := "Old Gloomlurker: Druid form unclear on this pull (bear 52%, cat 46%): no outside comparison"
	if len(why) == 0 || !strings.Contains(why[0], unclear) || !strings.Contains(why[0], "the same-role median boss damage") {
		t.Fatalf("unclear line %q, want %q after the role line", why, unclear)
	}

	// A conflicting pull (a form-only cast against the aura state) is unclear
	// whatever its form time.
	c = maps.Clone(c)
	c["druid_form_bear_ms"], c["druid_form_cat_ms"], c["druid_form_unknown_ms"], c["druid_form_unclear"] = 0, 60000, 0, 1
	role.Evidence.Counts = c
	why, _ = explainShown(druidInput(t, role, 0))
	if len(why) == 0 || !strings.Contains(why[0], "Old Gloomlurker: Druid form unclear on this pull (bear 0%, cat 100%): no outside comparison") {
		t.Fatalf("conflict line %q", why)
	}

	// Without form evidence (any other player) nothing changes.
	plain := dpsInput(t)
	got, _ := explainShown(plain)
	for _, line := range got {
		if strings.Contains(line, "Druid form") || strings.Contains(line, "bear") {
			t.Fatalf("non-druid line %q", line)
		}
	}
}
