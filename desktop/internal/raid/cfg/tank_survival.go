package cfg

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// TankSurvivalMeasures are the tank's mechanics measures under W3 (B+1 of the
// 15 Dec tank-judging plan), comma-separated in a fixed order.
const TankSurvivalMeasures = "deaths,avoidable,boss_avoided,boss_crit_crush"

// TankSurvivalPolicy (scoring.json "tank_survival") is the W3 tank mechanics
// split: MechanicsWeights replaces measure_weights.mechanics for a tank on a
// raid pull and names exactly TankSurvivalMeasures, summing to 100. ShrinkX is
// the relative-error bar X of the shrink toward expected: k = (1 - p) / X^2 in
// expected-count units, p the night's expected rate (B+7, ruled 15 Dec).
type TankSurvivalPolicy struct {
	MechanicsWeights map[string]float64 `json:"mechanics_weights"`
	ShrinkX          float64            `json:"shrink_x"`
	// MinCellKills is the fewest kills a melee cell needs to be used (B+3:
	// n < 15 in the cell is a missing cell).
	MinCellKills int `json:"min_cell_kills"`
}

func (p *TankSurvivalPolicy) clone() *TankSurvivalPolicy {
	if p == nil {
		return nil
	}
	out := *p
	out.MechanicsWeights = maps.Clone(p.MechanicsWeights)
	return &out
}

func (p *TankSurvivalPolicy) validate() error {
	if p == nil {
		return nil
	}
	if !(p.ShrinkX > 0 && p.ShrinkX <= 1) {
		return fmt.Errorf("tank_survival.shrink_x: must be above 0 and at most 1")
	}
	if p.MinCellKills < 1 {
		return fmt.Errorf("tank_survival.min_cell_kills: must be at least 1")
	}
	want := strings.Split(TankSurvivalMeasures, ",")
	if !slices.Equal(slices.Sorted(maps.Keys(p.MechanicsWeights)), slices.Sorted(slices.Values(want))) {
		return fmt.Errorf("tank_survival.mechanics_weights: expected exactly %s", TankSurvivalMeasures)
	}
	sum := 0.0
	for _, name := range want {
		w := p.MechanicsWeights[name]
		if w < 0 { // with a sum of 100 none can exceed 100
			return fmt.Errorf("tank_survival.mechanics_weights.%s: must not be negative", name)
		}
		sum += w
	}
	if math.Abs(sum-100) > 1e-9 {
		return fmt.Errorf("tank_survival.mechanics_weights: must sum to 100")
	}
	return nil
}
