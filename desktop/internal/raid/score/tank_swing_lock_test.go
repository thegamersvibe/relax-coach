package score_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Tank judging B (TB8, regression lock): boss melee is never avoidable
// damage, and the new parser fields (blocked, crushing) are facts only: they
// never move a score.
func TestBossMeleeNeverAvoidableAndFactsUnscored(t *testing.T) {
	c := config(t)
	base := fixture("tank", "tank", "dps", "healer")
	boss := mt.Creature("Training Colossus", 42)
	withSwings := func(facts bool) model.Fight {
		f := base
		f.Events = append([]model.Event(nil), base.Events...)
		for i := int64(0); i < 40; i++ {
			b := mt.At(111000+i*500).Src(boss).Dst(f.Players[0]).Damage(900, -1).Landed()
			if facts && i%3 == 0 {
				b.Crushing().Blocked(150)
			}
			f.Events = append(f.Events, b.Build())
			f.Events = append(f.Events, mt.At(111100+i*500).Src(boss).Dst(f.Players[0]).Miss("PARRY").Sub(model.SubSwingMissed).Build())
		}
		return f
	}
	plain, facts := withSwings(false), withSwings(true)
	got := score.Score([]model.Fight{facts}, nil, nil, c)
	if !reflect.DeepEqual(score.Score([]model.Fight{plain}, nil, nil, c), got) {
		t.Fatal("blocked/crushing moved a score")
	}
	tank := playerScore(t, got, facts.Players[0])
	none := playerScore(t, score.Score([]model.Fight{base}, nil, nil, c), base.Players[0])
	mech, mechNone := part(t, tank, "mechanics"), part(t, none, "mechanics")
	for k := range mech.Evidence.Counts {
		if strings.HasPrefix(k, "avoidable") {
			t.Fatalf("boss melee counted as avoidable: %s=%d", k, mech.Evidence.Counts[k])
		}
	}
	if mech.Tenths != mechNone.Tenths || mech.Evidence.Counts["measured.avoidable"] != mechNone.Evidence.Counts["measured.avoidable"] {
		t.Fatalf("boss melee moved the tank's mechanics: %v vs %v", mech.Tenths, mechNone.Tenths)
	}
	if mech.Evidence.Counts["boss_swings_taken"] != 40 {
		t.Fatalf("fixture: boss_swings_taken=%d", mech.Evidence.Counts["boss_swings_taken"])
	}
}
