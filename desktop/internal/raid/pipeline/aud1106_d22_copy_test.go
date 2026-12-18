package pipeline

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// d22HealerInput is a healer night: pull 1 (Old Gloomlurker, a kill) has
// 41 s dry with a recovery ready; pull 2 (Ancient of Decay, a wipe) has 90 s.
func d22HealerInput(t *testing.T) ExplainInput {
	in := dpsInput(t)
	mana := manaHealerInput(t).Night.Fights[0].Parts[1]
	fs := &in.Night.Fights[0]
	fs.Role = "healer"
	fs.Parts = append(fs.Parts, mana)
	in.Summary.Role = "healer"
	in.Summary.Parts["mana"] = rat(0)
	in.Summary.ExcludedParts = nil

	f2 := explainFight("f2", false)
	f2.Name = "Ancient of Decay"
	in.Fights["f2"] = f2
	fs2 := *fs
	fs2.FightID = "f2"
	fs2.Parts = append([]model.Part(nil), fs.Parts...)
	m2 := mana
	m2.Evidence.Counts = map[string]int64{}
	for k, v := range mana.Evidence.Counts {
		m2.Evidence.Counts[k] = v
	}
	m2.Evidence.Counts["dry_ready_ms"] = 90000
	fs2.Parts[len(fs2.Parts)-1] = m2
	in.Night.Fights = append(in.Night.Fights, fs2)
	return in
}

func d22Lines(roster []model.Actor, in ExplainInput) ([]string, []string, string) {
	why, next := raiderCard(roster, in)
	return why, next, strings.Join(append(append([]string{}, why...), next...), "\n")
}

// COMPILED D22 (REVIEW-A10 finding 4): three copy fixes in raiderCard.
func TestD22CardCopy(t *testing.T) {
	t.Run("mana line off when the night role's mana weight is 0", func(t *testing.T) {
		in := manaHealerInput(t)
		in.Summary.Role = "dps"
		delete(in.Summary.Parts, "mana")
		if w := roleWeights("dps", in.Config)["mana"]; w != 0 {
			t.Fatalf("dps mana weight %v", w)
		}
		_, _, all := d22Lines(nil, in)
		if strings.Contains(all, "Mana: ") || strings.Contains(all, "Managing mana") {
			t.Errorf("mana line on a dps night:\n%s", all)
		}
	})
	t.Run("recovery names the pull with the largest dry time", func(t *testing.T) {
		_, next, all := d22Lines(nil, d22HealerInput(t))
		found := false
		for _, l := range next {
			if strings.Contains(l, "use a mana recovery") {
				found = true
				if !strings.HasPrefix(l, "On Ancient of Decay,") || !strings.Contains(l, "90 s dry") {
					t.Errorf("recovery not on the largest dry pull: %q", l)
				}
			}
		}
		if !found {
			t.Fatalf("no recovery action:\n%s", all)
		}
	})
	t.Run("wipes cut, stock unknown stripped", func(t *testing.T) {
		why, _, all := d22Lines(nil, d22HealerInput(t))
		wipes := false
		for _, l := range why {
			if strings.HasPrefix(l, "Wipes: ") {
				wipes = true
				if strings.Contains(l, " (") {
					t.Errorf("wipes line not cut: %q", l)
				}
			}
		}
		if !wipes {
			t.Errorf("no wipes line:\n%s", all)
		}
		if !strings.Contains(all, "Managing mana") || strings.Contains(all, "stock unknown") {
			t.Errorf("mana line missing or says stock unknown:\n%s", all)
		}
	})
	t.Run("tank night lines say on some pulls", func(t *testing.T) {
		in := dpsInput(t)
		in.Night.Fights[0].Role = "tank"
		in.Night.Fights[0].Flags = []string{model.FlagOffTank}
		in.Night.Fights[0].Parts[0].Evidence.Counts[score.NoRolePeer] = 1
		in.Summary.Role = "tank"
		_, _, all := d22Lines(nil, in)
		if strings.Contains(all, "on this pull") {
			t.Errorf("night card says on this pull:\n%s", all)
		}
		for _, want := range []string{"Off-tanking adds: Output and Activity not scored on some pulls", "no other tank on some pulls to compare with"} {
			if !strings.Contains(all, want) {
				t.Errorf("missing %q:\n%s", want, all)
			}
		}
	})
}

// COMPILED D22b (REVIEW-A10 finding 4, 14:36Z line): a healer's Next is
// largest first; the recovery action goes in by its gap, not at the end.
func TestD22bHealerNextLargestFirst(t *testing.T) {
	in := d22HealerInput(t)
	for i := range in.Night.Fights {
		in.Night.Fights[i].Parts[4] = part("preparation", 0, counts("enchant_missing.back", 1, "measured.enchants", 1, "points_tenths.enchants", 0))
	}
	in.Summary.Parts["preparation"] = rat(0)
	_, next, all := d22Lines(nil, in)
	if len(next) < 2 {
		t.Fatalf("want a prepare and a recovery action:\n%s", all)
	}
	if !strings.Contains(next[0], "use a mana recovery") {
		t.Errorf("recovery (largest gap) is not first: %q", next)
	}
}
