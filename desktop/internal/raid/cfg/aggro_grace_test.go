package cfg_test

import (
	"math"
	"reflect"
	"strings"
	"testing"
)

// death.aggro_tank_death_grace_ms is a strict positive integer rules value,
// required, seeded at 5000 with its ruling in the source note.
func TestAggroTankDeathGraceConfig(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value any
		valid bool
	}{
		{-1, false}, {0, false}, {1, true}, {5000, true},
		{int64(math.MaxInt64), true}, {uint64(math.MaxInt64) + 1, false},
		{nil, false}, {1.5, false}, {"1", false}, {true, false},
	} {
		t.Run(nameValue(tc.value), func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "scoring.json", func(d map[string]any) { setScoringValue(d, "death.aggro_tank_death_grace_ms", tc.value) })
			if !tc.valid {
				refusedField(t, dir, "scoring.json", "death.aggro_tank_death_grace_ms")
				return
			}
			got := reflect.ValueOf(load(t, dir).Scoring.Death).FieldByName("AggroTankDeathGraceMs")
			if !got.IsValid() || got.Kind() != reflect.Int64 || nameValue(got.Int()) != nameValue(tc.value) {
				t.Fatalf("aggro_tank_death_grace_ms did not preserve %v as int64", tc.value)
			}
		})
	}
	t.Run("required", func(t *testing.T) {
		dir := copyValidationData(t)
		change(t, dir, "scoring.json", func(d map[string]any) { delete(d["death"].(map[string]any), "aggro_tank_death_grace_ms") })
		err := refused(t, dir, "scoring.json")
		if !strings.Contains(err.Error(), "death.aggro_tank_death_grace_ms is required") {
			t.Fatalf("required-field diagnostic: %v", err)
		}
	})
	t.Run("seed", func(t *testing.T) {
		c := load(t, seedDir)
		if c.Scoring.Death.AggroTankDeathGraceMs != 5000 || !strings.Contains(c.Scoring.Source, "death.aggro_tank_death_grace_ms=5000") {
			t.Fatalf("missing aggro grace seed or its ruling: %d", c.Scoring.Death.AggroTankDeathGraceMs)
		}
	})
}
