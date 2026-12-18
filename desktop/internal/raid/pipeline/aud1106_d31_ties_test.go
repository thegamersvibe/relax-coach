package pipeline

import (
	"math/big"
	"slices"
	"strings"
	"testing"
)

// COMPILED D31 (mani N3): the two card tie-breaks hold through D27's figures.

// Equal dry times: the first qualifying pull wins (recoveryAction's `>`).
func TestD31RecoveryEqualDryFirstPullWins(t *testing.T) {
	in := d22HealerInput(t)
	last := len(in.Night.Fights[0].Parts) - 1
	dry := in.Night.Fights[0].Parts[last].Evidence.Counts["dry_ready_ms"]
	in.Night.Fights[1].Parts[last].Evidence.Counts["dry_ready_ms"] = dry
	_, next, all := d22Lines(nil, in)
	found := false
	for _, l := range next {
		if strings.Contains(l, "use a mana recovery") {
			found = true
			if !strings.HasPrefix(l, "On Old Gloomlurker,") {
				t.Errorf("equal dry times: want the first pull, got %q", l)
			}
		}
	}
	if !found {
		t.Fatalf("no recovery action:\n%s", all)
	}
}

// Equal gaps: the existing action keeps its place (insertByGap's `<`).
func TestD31InsertByGapEqualKeepsOrder(t *testing.T) {
	prep := "Before the first pull, enchant back (−7.0 points on Preparation)"
	if got := insertByGap([]string{prep}, "R", big.NewRat(7, 1)); !slices.Equal(got, []string{prep, "R"}) {
		t.Errorf("equal gap: %q", got)
	}
	if got := insertByGap([]string{prep}, "R", big.NewRat(71, 10)); !slices.Equal(got, []string{"R", prep}) {
		t.Errorf("larger gap (control): %q", got)
	}
}
