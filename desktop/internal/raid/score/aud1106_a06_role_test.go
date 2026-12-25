package score_test

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The other helper is also capable. Only the one being judged joins the
// healer pool for that row. This gives each helper n/2 and the healer n-k.
func a06Pull(n, k int, role string) model.Fight {
	f := fixture(role, "healer", "dps", "tank", "dps", "healer")
	a, h, b, d := f.Players[0], f.Players[1], f.Players[2], f.Players[4]
	f.Classes = map[string]string{a.ID: "DRUID", h.ID: "DRUID", b.ID: "MAGE", d.ID: "WARRIOR"}
	for i := range n {
		at := int64(112000 + 1000*i)
		who := h
		if i < k {
			who = a
		}
		gone := mt.At(at+500).Src(d).Dst(d).Spell(rotAura, "Rot").Aura(model.AuraRemoved, "DEBUFF").Build()
		f.Events = append(f.Events, debuffOn(at, d, d, rotAura), gone, curedBy(at+500, who, d, 2782, rotAura), curedBy(at+500, b, d, 475, rotAura))
	}
	return f
}

func TestA06DoubleAndCap(t *testing.T) {
	c := config(t)
	// Same four full opportunities in both rows. One removal gives 25 vs 50.
	h := utilityFight("DRUID")
	p, d := h.Players[0], h.Players[1]
	for i := range 4 {
		h.Events = append(h.Events, debuffOn(112000+int64(i)*1000, d, d, rotAura))
	}
	h.Events = append(h.Events, curedBy(115500, p, d, 2782, rotAura))
	single := utilityPart(t, score.Score([]model.Fight{h}, nil, nil, c), p).Evidence.Counts["points_tenths.dispels"]
	if single != 250 {
		t.Fatal(single)
	}
	for _, role := range []string{"dps", "tank"} {
		for _, tc := range []struct {
			n, k int
			want int64
		}{{8, 1, 2 * single}, {8, 2, 1000}, {8, 7, 1000}, {6, 2, 1000}, {5, 2, 0}} {
			f := a06Pull(tc.n, tc.k, role)
			ns := score.Score([]model.Fight{f}, nil, nil, c)
			u := utilityPart(t, ns, f.Players[0])
			e := u.Evidence.Counts
			if e["dispels_done"] != int64(tc.k) || e["dispel_opportunity_hundredths"] != int64(tc.n*50) || e["points_tenths.dispels"] != tc.want {
				t.Errorf("%s %+v: %v", role, tc, e)
			}
			if tc.want == 1000 && (u.NotBuilt || u.Tenths != model.Some(1000) || u.Coverage != 100 || slices.Contains(playerScore(t, ns, f.Players[0]).Fights[0].ExcludedParts(), "utility")) {
				t.Errorf("full part: %+v", u)
			}
			if tc.want == 500 && (!u.NotBuilt || u.Tenths.Present || e["utility_not_counted.lowered"] != 1) {
				t.Errorf("weak measure should be evidence only: %+v", u)
			}
			if tc.want == 0 && (u.Tenths.Present || e["measured.dispels"] != 0) {
				t.Errorf("below minimum: %+v", u)
			}
		}
	}
}

func TestA06Policy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		factor, cap float64
		k           int
		want        int64
	}{{1.5, 100, 1, 375}, {2, 83, 2, 830}} {
		c := tunedScoring(t, func(doc map[string]any) {
			h := doc["healer"].(map[string]any)
			h["role_dispel_factor"] = tc.factor
			h["role_dispel_cap"] = tc.cap
		})
		f := a06Pull(8, tc.k, "dps")
		u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), f.Players[0])
		if u.Evidence.Counts["points_tenths.dispels"] != tc.want {
			t.Fatalf("override %+v: %+v", tc, u)
		}
	}
}

func TestA06NoPenalty(t *testing.T) {
	f := a06Pull(8, 3, "tank")
	c := config(t)
	ns := score.Score([]model.Fight{f}, nil, nil, c)
	b, d := f.Players[2], f.Players[4]
	u := utilityPart(t, ns, b)
	e := u.Evidence.Counts
	if e["dispel_opportunity_hundredths"] != 400 || e["dispels_done"] != 0 || e["utility_not_counted.lowered"] != 0 || e["measured.dispels"] != 0 || !u.NotBuilt || u.Tenths.Present {
		t.Errorf("late doses should not be a penalty: %+v", u)
	}
	if x := utilityPart(t, ns, d); !x.NotBuilt || x.Tenths.Present || x.Evidence.Counts["dispel_opportunity_hundredths"] != 0 {
		t.Error(x)
	}
	if bad := utilityOnlyAdds(ns, score.Score([]model.Fight{f}, nil, nil, utilityFullyOff(c)), b, d); len(bad) != 0 {
		t.Fatal(bad)
	}
}

func TestA06NeededOnly(t *testing.T) {
	for _, role := range []string{"healer", "dps", "tank"} {
		for _, kind := range []string{"valid", "off", "disabled", "buff", "outsider", "outside", "partial", "friendly", "dead"} {
			t.Run(role+"/"+kind, func(t *testing.T) {
				c := config(t)
				f := fixture(role, "dps", "tank", "healer")
				a, d := f.Players[0], f.Players[1]
				f.Classes = map[string]string{a.ID: "PRIEST"}
				src := d
				start := int64(112000)
				switch kind {
				case "off":
					c.Scoring.Healer.DispelOffAuras = []int64{rotAura}
				case "disabled":
					c.Scoring.Healer.UtilityOff = []string{"dispels"}
				case "outsider":
					d = model.Actor{ID: "outsider"}
					src = d
				case "outside":
					start = 161000
				case "partial":
					f.Partial = true
				case "friendly":
					src = f.Players[2]
				case "dead":
					f.Events = append(f.Events, mt.At(111000).Dst(a).Died(0).Build())
					start = 111100
				}
				for i := range 4 {
					at := start + int64(i)*100
					app, remove := debuffOn(at, src, d, rotAura), curedBy(at+10, a, d, 528, rotAura)
					if kind == "buff" {
						app.AuraType, remove.AuraType = "BUFF", "BUFF"
					}
					if kind == "dead" {
						remove.TimeMs = 124000
					}
					f.Events = append(f.Events, app, remove)
				}
				u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c), a)
				e := u.Evidence.Counts
				if kind == "valid" {
					if e["dispels_done"] != 4 || u.Tenths != model.Some(1000) {
						t.Error(u)
					}
					return
				}
				if e["dispels_done"] != 0 || e["dispel_opportunity_hundredths"] != 0 || u.Tenths.Present {
					t.Error(u)
				}
				if kind == "off" && e["dispel_auras_off"] != 1 || kind == "disabled" && e["utility_off.dispels"] != 1 {
					t.Error("missing switch evidence", u)
				}
			})
		}
	}
}

// Exercise the app's embedded rule directory and the worker's disk rules
// through their shared hosted loader. No local cache or external baseline.
func TestA06AppWorker(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err = json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{`{}`, `{"utility":{"dispels":false}}`, `{"utility":{"enabled":false}}`, `{"dispelDebuffs":[{"auraId":900001,"enabled":false}]}`} {
		doc["healer"] = json.RawMessage(section)
		rules, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var want model.Part
		for i, dir := range []string{"../../../raidrules/raid_rules", "../../../../rules/raid"} {
			c, err := cfg.LoadHostedFS(os.DirFS(dir), rules)
			if err != nil {
				t.Fatal(err)
			}
			f := a06Pull(8, 4, "dps")
			p := f.Players[0]
			f.Classes[p.ID] = "MAGE"
			for j, e := range f.Events {
				if e.Kind == model.Dispel && e.Src.ID == p.ID {
					f.Events[j].SpellID = 475
				}
			}
			u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, c.Snapshot()), p)
			if (section == "{}") != u.Tenths.Present || len(c.HostedHealerDropped()) != 0 {
				t.Errorf("%s %s: %+v", section, dir, u)
			}
			if i == 0 {
				want = u
			} else if !reflect.DeepEqual(u, want) {
				t.Errorf("worker %+v app %+v", u, want)
			}
		}
	}
}

func TestA06OnlyAdds(t *testing.T) {
	t.Parallel()
	for _, role := range []string{"dps", "tank", "healer"} {
		lifted, ranked, unranked := false, false, false
		for seed := range 32 {
			c := config(t)
			c.Scoring.Confidence.MinCoverage = []float64{.3, .6, .9, 1}[seed%4]
			var fs []model.Fight
			for j := range 3 {
				n := 6 + (seed+j)%11
				f := a06Pull(n, (seed*3+j*5)%(n+1), role)
				f.ID = fmt.Sprint(j)
				f.Partial = j == 2 && seed%3 == 0
				if j == 1 && seed%5 == 0 {
					f.OffTanks = map[string]bool{f.Players[0].ID: true}
				}
				fs = append(fs, f)
			}
			on, off := score.Score(fs, nil, nil, c), score.Score(fs, nil, nil, utilityFullyOff(c))
			if bad := utilityOnlyAdds(on, off, fs[0].Players...); len(bad) != 0 {
				t.Fatalf("%s %d: %v", role, seed, bad)
			}
			for i, x := range on {
				y := off[i]
				if x.Rank.Present != y.Rank.Present || x.UnrankedReason != y.UnrankedReason {
					t.Fatalf("%s %d eligibility", role, seed)
				}
				if x.Rank.Present {
					rank := int64(1)
					for _, other := range on {
						if other.Rank.Present && other.Tenths.V > x.Tenths.V {
							rank++
						}
					}
					if x.Rank.V != rank {
						t.Fatalf("rank %d want %d", x.Rank.V, rank)
					}
				}
				if x.PlayerID == fs[0].Players[0].ID {
					ranked = ranked || x.Rank.Present
					unranked = unranked || !x.Rank.Present
					lifted = lifted || x.Tenths.V > y.Tenths.V
				}
			}
		}
		if !lifted || !ranked || !unranked {
			t.Errorf("%s: no coverage of lift/ranked/unranked: %v/%v/%v", role, lifted, ranked, unranked)
		}
	}
}
