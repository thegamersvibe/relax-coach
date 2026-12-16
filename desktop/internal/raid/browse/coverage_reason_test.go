package browse

import (
	"bytes"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// The opted-in browse writer publishes only the night writer's closed reason
// list (model.KnownUnrankedReason), and never a reason on a ranked row.
func TestCoverageDetailReasonClosedListAndUnranked(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	encode := func(t *testing.T, n result.Input, detail bool) (Pack, error) {
		t.Helper()
		file, err := result.Encode(n) // the night file itself is written flag-off
		if err != nil {
			t.Fatal(err)
		}
		return Encode(Input{Config: activityConfig(t), IncludeCoverageDetail: detail, Result: n, NightFile: file, Engine: "test", DeathWindowMs: 10000})
	}
	ranked := func(t *testing.T, n result.Input) int {
		t.Helper()
		for i, s := range n.Scores {
			if s.Rank.Present && len(s.Fights) > 0 {
				return i
			}
		}
		t.Fatal("fixture has no ranked row")
		return -1
	}
	for _, reason := range model.UnrankedReasons() {
		n := r10Night(t)
		i := ranked(t, n)
		n.Scores[i].UnrankedReason = reason
		if pack, err := encode(t, n, true); err == nil || len(pack.Parts) != 0 {
			t.Fatalf("ranked row with reason %q published", reason)
		}
		if pack, err := encode(t, n, false); err != nil || bytes.Contains(pack.Parts[0].JSON, []byte("unrankedReason")) {
			t.Fatalf("flag off: %v", err)
		}
		n.Scores[i].Rank = model.Opt{}
		pack, err := encode(t, n, true)
		if err != nil || !bytes.Contains(pack.Parts[0].JSON, []byte(`"unrankedReason":"`+reason+`"`)) {
			t.Fatalf("unranked row with known reason %q refused or dropped: %v", reason, err)
		}
	}
	for _, reason := range []string{"bad", "Role varies", "role varies ", "core part not measured: armor", "Alia-Stone-PvP-EU is lone", strings.Repeat("x", 40)} {
		n := r10Night(t)
		i := ranked(t, n)
		n.Scores[i].Rank = model.Opt{}
		n.Scores[i].UnrankedReason = reason
		if pack, err := encode(t, n, true); err == nil || len(pack.Parts) != 0 {
			t.Fatalf("unknown reason %q published", reason)
		}
		if pack, err := encode(t, n, false); err != nil || bytes.Contains(pack.Parts[0].JSON, []byte("unrankedReason")) {
			t.Fatalf("flag off: %v", err)
		}
	}
}
