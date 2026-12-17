package score_test

import (
	"encoding/json"
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"math"
	"slices"
	"testing"
)

func evidenceCheck(ns []model.NightScore, c cfg.Config) error {
	quantize := func(v float64) int64 {
		return int64(math.Round(math.Max(0, math.Min(100, math.Round(v / *c.Scoring.RoundingStep)**c.Scoring.RoundingStep)) * 10))
	}
	ratio := func(r float64) float64 {
		ps := c.Scoring.RatioPoints
		if r <= ps[0].Ratio {
			return ps[0].Score
		}
		for i := 1; i < len(ps); i++ {
			if r <= ps[i].Ratio {
				a, b := ps[i-1], ps[i]
				return a.Score + (b.Score-a.Score)*(r-a.Ratio)/(b.Ratio-a.Ratio)
			}
		}
		return ps[len(ps)-1].Score
	}
	for _, n := range ns {
		if n.Tenths.Present && (n.Tenths.V < 0 || n.Tenths.V > 1000) {
			return fmt.Errorf("night bounds")
		}
		for _, f := range n.Fights {
			var fw cfg.PartWeights
			switch f.Role {
			case "dps":
				fw = c.Scoring.Weights.DPS
			case "healer":
				fw = c.Scoring.Weights.Healer
			case "tank":
				fw = c.Scoring.Weights.Tank
			}
			weights := map[string]float64{"output": fw.Output, "activity": fw.Activity, "mechanics": fw.Mechanics, "utility": fw.Utility, "preparation": fw.Preparation, "mana": fw.Mana}
			fightSum, fightWeight, available := 0.0, 0.0, 0.0
			for _, p := range f.Parts {
				x := p.Evidence.Counts
				raw := map[string]float64{}
				value := func(k string) float64 { return float64(x[k]) }
				if x["measured.boss_damage"] == 1 {
					raw["boss_damage"] = ratio(value("boss_damage") / value("fight_ms") / (value("baseline_damage_num") / value("baseline_damage_den")))
				}
				if x["measured.active_time"] == 1 {
					raw["active_time"] = ratio(value("active_ms") / value("fight_ms") / (value("baseline_active_num") / value("baseline_active_den")))
				}
				if x["measured.healer_team"] == 1 {
					raw["healer_team"] = c.Scoring.CountStartScore
					if x["unhealed_deaths"] > 0 {
						raw["healer_team"] = c.Scoring.Healer.UnhealedTeamScore
					}
				}
				if x["measured.healer_individual"] == 1 {
					raw["healer_individual"] = ratio(value("low_health_effective") * value("baseline_players") / value("team_low_health_effective"))
				}
				if x["measured.deaths"] == 1 {
					raw["deaths"] = c.Scoring.CountStartScore - c.Scoring.CountPenalties["owned_death"]*value("death_severity_num")/value("death_severity_den")
				}
				if x["measured.boss_swings"] == 1 {
					raw["boss_swings"] = c.Scoring.CountStartScore - c.Scoring.CountPenalties["boss_swing_taken"]*value("boss_swings_taken")
				}
				if x["measured.stock"] == 1 {
					raw["stock"] = 0
					if x["potion_count"] > 0 {
						raw["stock"] += 50
					}
					if x["food_count"] > 0 {
						raw["stock"] += 50
					}
				}
				if x["measured.bag_gear"] == 1 {
					raw["bag_gear"] = c.Scoring.CountStartScore - c.Scoring.CountPenalties["better_item_in_bags"]*value("better_gear_slots")
				}
				inner := c.Scoring.MeasureWeights[p.Name]
				if p.Name == "mechanics" && f.Role == "tank" && inner["boss_swings"] > 0 {
					// 1.9.11 C1: boss_swings never applies to a tank; the
					// other measures are scaled back to the full weight.
					all, applicable := 0.0, 0.0
					for key, v := range inner {
						all += v
						if key != "boss_swings" {
							applicable += v
						}
					}
					scaled := map[string]float64{}
					for key, v := range inner {
						if key != "boss_swings" {
							scaled[key] = v * all / applicable
						}
					}
					inner = scaled
				}
				if p.Name == "output" && f.Role == "healer" {
					inner = map[string]float64{"healer_team": c.Scoring.Healer.TeamShare * 100, "healer_individual": c.Scoring.Healer.IndividualShare * 100}
				}
				// An unmeasured enchants measure (no readable gear snapshot)
				// leaves the denominator of its part and of the fight, unless
				// the rules configure no missing_prep_item penalty.
				share := 1.0
				if _, ok := c.Scoring.CountPenalties["missing_prep_item"]; ok && p.Name == "preparation" && x["measured.enchants"] == 0 {
					share = (100 - inner["enchants"]) / 100
				}
				// 1.9.11 C2: a part with no role peer on the pull leaves the
				// denominator; a lone healer's output keeps its team half.
				if x["no_role_peer"] == 1 {
					share = 0
				}
				// 1.10.5 section 13: need time under the low-confidence length
				// leaves healer Activity out; an unscored mana part leaves too.
				if x["need_short"] == 1 || p.Name == "mana" && !p.Tenths.Present {
					share = 0
				}
				if p.Name == "output" && f.Role == "healer" && x["baseline_players"] <= 1 && x["measured.healer_team"] == 1 {
					share = inner["healer_team"] / (inner["healer_team"] + inner["healer_individual"])
				}
				if len(inner) > 0 || slices.Contains(c.Scoring.CoreParts[f.Role], p.Name) {
					available += weights[p.Name] * share
				}
				sum, w := 0.0, 0.0
				for key, v := range raw {
					expected := quantize(v)
					if x["points_tenths."+key] != expected {
						return fmt.Errorf("raw evidence %s: got %d want %d", key, x["points_tenths."+key], expected)
					}
					w += inner[key]
					sum += math.Max(0, math.Min(100, v)) * inner[key]
				}
				if p.Tenths.Present {
					if w == 0 || p.Coverage != int(math.Floor(w/share)) {
						return fmt.Errorf("part coverage")
					}
					want := quantize(sum / w)
					if p.Name == "output" && f.Role == "healer" && x["unhealed_deaths"] > 0 {
						want = min(want, quantize(c.Scoring.Healer.UnhealedOutputCap))
					}
					if p.Tenths.V != want {
						return fmt.Errorf("part recomputation %s: got %d want %d", p.Name, p.Tenths.V, want)
					}
					weight := weights[p.Name] * w / 100
					fightWeight += weight
					fightSum += weight * float64(p.Tenths.V) / 10
				}
				if len(p.Evidence.Text) > 200 || len(p.Evidence.AtMs) > 20 {
					return fmt.Errorf("evidence bound")
				}
			}
			if f.Coverage != int(math.Floor(fightWeight*100/available)) {
				return fmt.Errorf("fight coverage")
			}
			if f.Tenths.Present && f.Tenths.V != quantize(fightSum/fightWeight) {
				return fmt.Errorf("fight recomputation")
			}
		}
	}
	return nil
}
func TestEvidenceRecomputationAndAuraEdge(t *testing.T) {
	c := lowHealthConfig(t)
	for _, f := range []model.Fight{healingFixture(), fixture("dps", "dps", "tank", "tank"), fixture("healer"), fixture("tank")} {
		var rs []model.PrepReport
		for _, a := range f.Players {
			rs = append(rs, stock(a))
		}
		ns := score.Score([]model.Fight{f}, nil, rs, c)
		if err := evidenceCheck(ns, c); err != nil {
			t.Fatal(err)
		}
		before, _ := json.Marshal(ns)
		f.Events = append(f.Events, model.Event{TimeMs: f.EndMs, Kind: model.AuraRemoved, Src: f.Players[0]})
		after, _ := json.Marshal(score.Score([]model.Fight{f}, nil, rs, c))
		if string(before) != string(after) {
			t.Fatal("aura edge changed scores")
		}
		f.Events[len(f.Events)-1].TimeMs++
		after, _ = json.Marshal(score.Score([]model.Fight{f}, nil, rs, c))
		if string(before) != string(after) {
			t.Fatal("aura past edge changed scores")
		}
	}
}
func TestCoverageWeightedNight(t *testing.T) {
	for _, spread := range []bool{false, true} {
		t.Run(fmt.Sprintf("wide_spread=%v", spread), func(t *testing.T) {
			c := config(t)
			if spread {
				// The seed's scores round to the same tenth even with floored
				// weights after normalization. A wider score spread distinguishes
				// exact coverage from displayed 63/23 weights without a rank gate.
				c = tunedScoring(t, func(m map[string]any) {
					for _, point := range m["ratio_points"].([]any) {
						point.(map[string]any)["score"] = 0
					}
				})
			}
			// Exact and floored weights must stay apart (63.3/23.3 vs 63/23):
			// keep the enchants quarter in the denominator for this pin.
			c = enchantWeightOnUsed(c)
			a := fixture("tank", "tank")
			a.ID = "high"
			b := fixture("tank")
			b.ID = "low"
			ns := score.Score([]model.Fight{a, b}, nil, nil, c)
			n := playerScore(t, ns, a.Players[0])
			// Exact coverage is 51.875/75 and 21.875/45 (tank mechanics at
			// .625, 1.9.11 C1; the lone tank's output and activity leave his
			// denominator, C2).
			x, y := n.Fights[0], n.Fights[1]
			wx, wy := 51.875/75, 21.875/45
			want := int64(math.Round((float64(x.Tenths.V)*wx + float64(y.Tenths.V)*wy) / (wx + wy)))
			if n.Tenths != model.Some(want) || n.Coverage != 58 {
				t.Fatalf("night coverage weighting got %v/%d want %d/58", n.Tenths, n.Coverage, want)
			}
		})
	}
}
