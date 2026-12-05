package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"testing"
)

func TestAurasWriterCountCaps(t *testing.T) {
	for _, tc := range []struct {
		kind string
		cap  int
	}{{"spells", 2000}, {"enemies", 30}, {"players", 40}} {
		for _, count := range []int{tc.cap, tc.cap + 1} {
			t.Run(fmt.Sprintf("%s/%d", tc.kind, count), func(t *testing.T) {
				n, f := auraFixture()
				switch tc.kind {
				case "spells":
					for i := 0; i < count; i++ {
						f.Events = append(f.Events, auraEvent(f.StartMs, model.AuraApplied, n.Players[0], int64(i+1)))
					}
				case "enemies":
					for i := 0; i < count; i++ {
						e := auraEvent(f.StartMs, model.AuraApplied, mt.Creature("Synthetic enemy", int64(i+1)), 1)
						e.AuraType = "DEBUFF"
						f.Events = append(f.Events, e)
					}
				case "players":
					n.Players = nil
					f.Players = nil
					for i := 0; i < count; i++ {
						p := mt.Player(fmt.Sprintf("Synthetic Player %d", i))
						n.Players = append(n.Players, p)
						f.Players = append(f.Players, p)
					}
				}
				out, err := (Auras{}).Write(n, []model.Fight{f})
				if count == tc.cap {
					if err != nil || len(out) != 1 {
						t.Fatalf("at cap: %v", err)
					}
				} else if err == nil || len(out) != 0 {
					t.Fatalf("over cap emitted %d objects: %v", len(out), err)
				}
			})
		}
	}
}

func TestAurasCoverageCaps(t *testing.T) {
	for _, count := range []int{2000, 2001} {
		config := AuraConfig{}
		for i := 0; i < count; i++ {
			config.RaidBuffs = append(config.RaidBuffs, AuraSpell{SpellID: int64(100000 + i), Name: "Synthetic buff", Category: "class", Evidence: "Synthetic", Ticked: true})
		}
		w, err := NewAuras(config)
		if err != nil {
			t.Fatal(err)
		}
		n, f := auraFixture()
		n.Players = nil
		f.Players = nil
		for i := 0; i < 40; i++ {
			p := mt.Player(fmt.Sprintf("Synthetic Player %d", i))
			n.Players = append(n.Players, p)
			f.Players = append(f.Players, p)
		}
		out, err := w.Write(n, []model.Fight{f})
		if count == 2000 {
			if err != nil || len(out) != 1 {
				t.Fatal("at coverage cap", err)
			}
			v := out[0].Value
			if len(v["consumables"].([]any)) != 320 || len(v["raidBuffs"].([]any)) != 2000 {
				t.Fatal("coverage lost rows")
			}
			if len(v["raidBuffs"].([]any)[0].(object)["missing"].([]any)) != 40 {
				t.Fatal("missing-player cap not exercised")
			}
		} else if err == nil || len(out) != 0 {
			t.Fatal("coverage overflow emitted", err)
		}
	}
}

func TestAurasProjectedCountCaps(t *testing.T) {
	for key, cap := range map[string]int{"consumables": 320, "raidBuffs": 2000, "missing": 40} {
		for _, count := range []int{cap, cap + 1} {
			cells, coverage := []any{}, []any{}
			switch key {
			case "consumables":
				cells = make([]any, count)
			case "raidBuffs":
				for i := 0; i < count; i++ {
					coverage = append(coverage, object{"missing": []any{}})
				}
			case "missing":
				coverage = append(coverage, object{"missing": make([]any, count)})
			}
			err := validateAuraCounts(nil, nil, nil, cells, coverage)
			if (err == nil) != (count == cap) {
				t.Fatalf("%s/%d: %v", key, count, err)
			}
		}
	}
	if err := validateAuraCounts(nil, []any{object{"auras": []any{object{}}}}, nil, nil, nil); err == nil {
		t.Fatal("more player auras than spells accepted")
	}
}

func TestAurasSiteSnapshotIncludesCountProjection(t *testing.T) {
	snapshot := readSiteSnapshot(t)
	if _, ok := snapshot.Rules["aurasLimits"]; !ok {
		t.Fatal("site snapshot omits extra count projection")
	}
	checkSiteSchemaSnapshot(t)
}

func TestAurasCountSchemaBoundaries(t *testing.T) {
	caps := map[string]int{"spells": 2000, "enemies": 30, "players": 40, "playerAuras": 2000, "consumables": 320, "raidBuffs": 2000, "missing": 40}
	for key, cap := range caps {
		value := object{}
		for k := range caps {
			value[k] = 0
		}
		value[key] = cap
		if err := validateWire("aurasLimits", value); err != nil {
			t.Fatal(err)
		}
		value[key] = cap + 1
		if err := validateWire("aurasLimits", value); err == nil {
			t.Fatalf("%s over cap accepted", key)
		}
	}
}
