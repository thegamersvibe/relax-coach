package pipeline

import (
	"math/big"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Owner ruling (1.9.8): a line that is made up or explains itself is not
// worth showing. Every shown line states a log fact with its reference (an
// ability, a count, a time or a fight) and its consequence (points or the
// outcome); otherwise it is not shown.

// filler matches the kinds of line the ruling drops: a full or bare score
// restated, "not built" / "not measured" / "not tracked" filler, the "no
// concrete fix" line, and unknown causes or killers.
var filler = regexp.MustCompile(`not built|not measured|not tracked|No concrete fix|Nothing measured|unknown|no part comparison|no charged deaths|no hits|none ready|no first death|^No wipes|^[A-Z][a-z]+ \d+\.\d(: |$)`)

var (
	partLine  = regexp.MustCompile(`^(Output|Activity|Mechanics|Preparation) \d+\.\d \(−\d+\.\d\): .*\d`)
	wipesFact = regexp.MustCompile(`^Wipes: \d+ of \d+ counted boss fights were wipes \(\d+ (\w+ )?(short )?at [0-9./]+ of a kill.*; before the coverage factor\)$`)
	fixLine   = regexp.MustCompile(`^[A-Z][^:]+: .*\d.* \(−\d+\.\d (of the −\d+\.\d )?points on (Output|Activity|Mechanics|Preparation)\)$`)
)

func explainVariants(t *testing.T) map[string]ExplainInput {
	v := map[string]ExplainInput{"dps": dpsInput(t)}
	in := dpsInput(t)
	delete(in.Summary.Parts, "output")
	in.Night.Fights[0].Parts[0] = model.Part{Name: "output", Evidence: model.Evidence{Counts: counts("boss_damage", 3000, "fight_ms", 60000, "alive_ms", 30000, "baseline_players", 1)}}
	v["unmeasured output"] = in
	in = dpsInput(t)
	in.Night.Fights[0].Parts[0].Evidence.Counts["alive_ms"] = 60000
	in.Night.Fights[0].Parts[0].Evidence.Counts["boss_damage"] = 7200
	in.Night.Fights[0].Parts[1].Evidence.Counts["active_ms"] = 31000
	in.Night.Fights[0].Parts[2].Evidence.Counts["owned_deaths"] = 0
	in.Summary.Parts["output"], in.Summary.Parts["mechanics"] = rat(800), rat(1000)
	in.Deaths = nil
	v["at or above the reference"] = in
	in = dpsInput(t)
	in.Deaths = []DeathView{{KilledBy: "unknown", Cause: "unknown"}}
	v["unknown killer"] = in
	in = dpsInput(t)
	in.Night.Fights[0].Parts[2] = part("mechanics", 300, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000, "measured.avoidable", 1, "points_tenths.avoidable", 0, "avoidable_damage", 9000, "avoidable_max_health", 10000))
	in.Summary.Parts["mechanics"] = rat(300)
	in.Deaths = nil
	in.Avoidable = map[string]AvoidHits{"Boiling Water": {Hits: 3, Damage: 9000}}
	in.DamageTaken = 50000
	v["avoidable"] = in
	v["lone tank (1.9.11 C2)"] = noPeerInput(t, "tank", "output", "activity")
	return v
}

func TestExplainNeverShowsFillerLines(t *testing.T) {
	for name, in := range explainVariants(t) {
		why, next := explainShown(in)
		for _, l := range append(why, next...) {
			if filler.MatchString(l) {
				t.Errorf("%s: filler line shown: %q", name, l)
			}
		}
	}
	in := dpsInput(t)
	in.Summary = score.NightSummary{}
	if why, next := explainShown(in); why != nil || next != nil {
		t.Errorf("no scored fights: want no block, got %q / %q", why, next)
	}
	wipes := []WipeView{
		{Number: 1, Fight: "Gharalis", Duration: "40s"},
		{Number: 2, Fight: "Gharalis", Duration: "41s", HasFirst: true, First: DeathView{Time: "20:01:02.000", Player: "P3", KilledBy: "unknown", Cause: "unknown"}},
	}
	for _, s := range []RaidSummaryView{RaidSummary(RaidSummaryInput{}), RaidSummary(RaidSummaryInput{Wipes: wipes, Labelled: true})} {
		for _, l := range append(append(append([]string{}, s.WipeCauses...), s.Avoidable...), s.Usage...) {
			if filler.MatchString(l) {
				t.Errorf("filler summary line shown: %q", l)
			}
		}
	}
}

func TestExplainEveryLineHasAFactAndAConsequence(t *testing.T) {
	for name, in := range explainVariants(t) {
		why, next := explainShown(in)
		for _, l := range why {
			if !partLine.MatchString(l) && !wipesFact.MatchString(l) && !noPeerLine.MatchString(l) {
				t.Errorf("%s: why line without a fact and its points: %q", name, l)
			}
		}
		for _, l := range next {
			if !fixLine.MatchString(l) {
				t.Errorf("%s: fix without a fact and its points: %q", name, l)
			}
		}
	}
}

// The dps example: utility (not built) and preparation (full score) are not
// shown, and generic coaching is not a fix.
func TestExplainShowsOnlyPartsThatLostPoints(t *testing.T) {
	why, next := explainShown(dpsInput(t))
	want := []string{
		"Output 0.0 (−27.7): 0.50× the same-role median boss damage, pooled over 1 boss pull (own boss damage ÷ role median rate × pull length; trash excluded; 4 same-role peers); alive 50% of those pulls, time dead counts as zero",
		"Mechanics 60.0 (−6.3): 1 death charged to you (your own deaths in counted boss pulls: 1; killing blows: Shadow Bolt (1))",
	}
	if !reflect.DeepEqual(why, want) {
		t.Fatalf("why:\n%s", strings.Join(why, "\n"))
	}
	// Activity equals the role median pooled over the night: no fact explains
	// its per-pull loss, so it is not shown. Staying alive and dying less are
	// outcomes, not fixes (factcheck rule 1).
	if next != nil {
		t.Fatalf("next:\n%s", strings.Join(next, "\n"))
	}
}

// A player with nothing factual to say gets no line: "nothing to explain"
// is a placeholder, not a fact (factcheck rule 1).
func TestExplainNoFactNoLine(t *testing.T) {
	in := dpsInput(t)
	for k := range in.Summary.Parts {
		in.Summary.Parts[k] = big.NewRat(100, 1)
	}
	perfectNight(&in) // the night and pulls agree with the summary (COMPILED D27)
	why, next := explainShown(in)
	if why != nil || next != nil {
		t.Fatalf("nothing to explain: %q / %q", why, next)
	}
}

// "Unavoidable or one-shot" is shown only with its evidence: the killing
// ability and its amount against the player's max health. An unknown cause
// or killer is never shown, and a wipe with no first death is not listed.
func TestRaidSummaryUnavoidableOnlyWithEvidence(t *testing.T) {
	first := DeathView{Time: "20:01:02.000", Player: "P3", KilledBy: "Shadow Bolt", Cause: model.CauseUnavoidable, killAmount: 18000, killMaxHP: 12000}
	bare := first
	bare.killAmount, bare.killMaxHP = 0, 0
	unknown := DeathView{Time: "20:02:00.000", Player: "P4", KilledBy: "unknown", Cause: "unknown"}
	wipes := []WipeView{
		{Number: 1, Fight: "Old Gloomlurker", Duration: "1m2s", HasFirst: true, First: first},
		{Number: 2, Fight: "Old Gloomlurker", Duration: "1m3s", HasFirst: true, First: bare},
		{Number: 3, Fight: "Old Gloomlurker", Duration: "1m4s", HasFirst: true, First: unknown},
		{Number: 4, Fight: "Gharalis", Duration: "40s"},
	}
	s := RaidSummary(RaidSummaryInput{Wipes: wipes})
	want := []string{
		"Wipe 1 · Old Gloomlurker · 1m2s: first death P3 at 20:01:02.000, killing blow Shadow Bolt for 18000 damage, 150% of max health (unavoidable or one-shot)",
		"Wipe 2 · Old Gloomlurker · 1m3s: first death P3 at 20:01:02.000, killing blow Shadow Bolt",
		"Wipe 3 · Old Gloomlurker · 1m4s: first death P4 at 20:02:00.000",
	}
	if !reflect.DeepEqual(s.WipeCauses, want) {
		t.Fatalf("wipes:\n%s", strings.Join(s.WipeCauses, "\n"))
	}
	if s.Usage != nil || s.Avoidable != nil {
		t.Fatalf("untracked usage or unmeasured avoidable shown: %q / %q", s.Usage, s.Avoidable)
	}
}

// explainShown is the rendered Why lines preceded by the parts' night
// diagnostics (not rendered, read by the fix ranking), so the driver facts
// stay pinned by the tests that read them.
func explainShown(in ExplainInput) ([]string, []string) {
	why, next, diag := explainPlayer(in)
	return append(diag, why...), next
}
