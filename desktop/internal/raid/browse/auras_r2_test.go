package browse

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestAurasConfiguredRaidBuffsFitCoverageCap(t *testing.T) {
	config, err := LoadAuraConfig(os.DirFS("../../../../rules/raid"))
	if err != nil {
		t.Fatal(err)
	}
	if len(config.RaidBuffs) == 0 || len(config.RaidBuffs) > auraCap("raidBuffs") || auraCap("raidBuffs") != 64 {
		t.Fatal("configured raid buff candidates exceed the coverage budget")
	}
}

func TestAurasByteFitThroughWriter(t *testing.T) {
	n, f := auraBudgetFight([]int{10}, nil, 2)
	out, err := (Auras{}).Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	full, _, err := makePart(document{}, "", out[0].Value)
	if err != nil {
		t.Fatal(err)
	}
	for _, compressed := range []bool{false, true} {
		for _, over := range []bool{false, true} {
			t.Run(fmt.Sprintf("gzip=%v/over=%v", compressed, over), func(t *testing.T) {
				old := limits
				t.Cleanup(func() { limits = old })
				if compressed {
					limits.SliceBytes = len(full.Gzip)
				} else {
					limits.ExtraJSONBytes = len(full.JSON)
				}
				if over {
					if compressed {
						limits.SliceBytes--
					} else {
						limits.ExtraJSONBytes--
					}
				}
				written, err := (Auras{}).Write(n, []model.Fight{f})
				if err != nil || len(written) != 1 {
					t.Fatal("writer refused fit", err)
				}
				part, _, err := makePart(document{}, "", written[0].Value)
				if err != nil || len(part.JSON) > limits.ExtraJSONBytes || len(part.Gzip) > limits.SliceBytes || (written[0].Value["truncated"] == true) != over {
					t.Fatal("writer bypassed byte fit", err)
				}
				if !over && !bytes.Equal(full.JSON, part.JSON) {
					t.Fatal("exact cap changed output")
				}
			})
		}
	}
}

func TestAurasRaisedIntervalLimit(t *testing.T) {
	for _, count := range []int{61, 1000, 1001} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			n, f := auraBudgetFight([]int{1}, nil, count)
			out, err := (Auras{}).Write(n, []model.Fight{f})
			if err != nil || len(out) != 1 {
				t.Fatal("writer", err)
			}
			v := out[0].Value
			a := v["players"].([]any)[0].(object)["auras"].([]any)[0].(object)
			if (v["truncated"] == true) != (count > 1000) || len(a["intervals"].([]any))/2 != min(count, 1000) || a["uptimeMs"] != int64(count) {
				t.Fatalf("interval boundary %d: flag=%v pairs=%d uptime=%v", count, v["truncated"], len(a["intervals"].([]any))/2, a["uptimeMs"])
			}
			for _, raw := range v["consumables"].([]any) {
				if _, dropped := raw.(object)["droppedSpellId"]; dropped {
					t.Fatal("interval clipping did not drop a configured spell")
				}
			}
		})
	}
}

func TestAurasEnemyClipMarksOnlyDroppedConfiguredSpell(t *testing.T) {
	n, f := auraBudgetFight([]int{0}, []int{2001}, 1)
	w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
		{SpellID: 9999, Name: "Synthetic configured flask", Category: "flask", Evidence: "Synthetic", Ticked: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(n, []model.Fight{f})
	if err != nil || len(out) != 1 {
		t.Fatal("writer", err)
	}
	v := out[0].Value
	if v["truncated"] != true {
		t.Fatal("enemy clipping not flagged")
	}
	for _, raw := range v["consumables"].([]any) {
		cell := raw.(object)
		if cell["category"] == "flask" {
			if cell["spell"] != nil || cell["state"] != "unknown" || cell["droppedSpellId"] != int64(9999) {
				t.Fatal("clipped configured spell not identified", cell)
			}
		} else if cell["droppedSpellId"] != nil {
			t.Fatal("unrelated cell marked dropped")
		}
	}
}

func TestAurasRaisedEnemyLimit(t *testing.T) {
	for _, count := range []int{41, 2000, 2001} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			n, f := auraBudgetFight([]int{0}, []int{count}, 1)
			out, err := (Auras{}).Write(n, []model.Fight{f})
			if err != nil || len(out) != 1 {
				t.Fatal("writer", err)
			}
			v := out[0].Value
			if (v["truncated"] == true) != (count > 2000) || len(v["enemies"].([]any)[0].(object)["auras"].([]any)) != min(count, 2000) {
				t.Fatal("enemy per-item boundary", count)
			}
		})
	}
}

func TestAurasWriterTotalRowsIncludesEnemies(t *testing.T) {
	for _, players := range []int{0, 1} {
		for _, count := range []int{8000, 8001} {
			t.Run(fmt.Sprintf("players=%d/rows=%d", players, count), func(t *testing.T) {
				pc, ec := []int{}, []int{2000, 2000, 2000, 2000}
				if players != 0 {
					pc, ec = []int{2000}, []int{2000, 2000, 2000}
				}
				if count > 8000 {
					ec = append(ec, 1)
				}
				n, f := auraBudgetFight(pc, ec, 1)
				// Share the dictionary kind so the spell cap cannot mask the row cap.
				for i := range f.Events {
					f.Events[i].AuraType = "DEBUFF"
				}
				out, err := (Auras{}).Write(n, []model.Fight{f})
				if err != nil || len(out) != 1 {
					t.Fatal("writer", err)
				}
				v, total := out[0].Value, 0
				for _, g := range auraGroups(v) {
					total += len(g.(object)["auras"].([]any))
				}
				if total != 8000 || (v["truncated"] == true) != (count > 8000) {
					t.Fatal("global row boundary", total, v["truncated"])
				}
			})
		}
	}
}

func TestAurasFinalValidatorPerItemAndEnemyTotals(t *testing.T) {
	spells := make([]any, 2000)
	for _, count := range []int{1000, 1001} {
		groups := []any{object{"auras": []any{object{"intervals": make([]any, 2*count)}}}}
		if err := validateAuraCounts(spells, nil, groups, nil, nil); (err == nil) != (count == 1000) {
			t.Fatalf("per-aura intervals %d: %v", count, err)
		}
	}
	for _, count := range []int{2000, 2001} {
		rows := []any{}
		for i := 0; i < count; i++ {
			rows = append(rows, object{"intervals": []any{}})
		}
		if err := validateAuraCounts(spells, nil, []any{object{"auras": rows}}, nil, nil); (err == nil) != (count == 2000) {
			t.Fatalf("per-enemy auras %d: %v", count, err)
		}
	}
	for _, count := range []int{20000, 20001} {
		groups := []any{}
		for left := count; left > 0; left -= min(left, 1000) {
			groups = append(groups, object{"auras": []any{object{"intervals": make([]any, 2*min(left, 1000))}}})
		}
		if err := validateAuraCounts(spells, nil, groups, nil, nil); (err == nil) != (count == 20000) {
			t.Fatalf("enemy interval total %d: %v", count, err)
		}
	}
	for _, count := range []int{30, 31} {
		groups := []any{}
		for i := 0; i < count; i++ {
			groups = append(groups, object{"auras": []any{}})
		}
		if err := validateAuraCounts(spells, nil, groups, nil, nil); (err == nil) != (count == 30) {
			t.Fatalf("final enemy count %d: %v", count, err)
		}
	}
}

func TestAurasWriterCallsFinalValidator(t *testing.T) {
	fields := wireSchema["aurasLimits"].Fields
	old := fields["enemies"]
	t.Cleanup(func() { fields["enemies"] = old })
	minimum := int64(1)
	changed := old
	changed.Min = &minimum
	fields["enemies"] = changed
	// Clipping only applies maxima. The final schema must still reject this
	// independently tightened minimum rather than returning an invalid object.
	n, f := auraBudgetFight([]int{1}, nil, 1)
	if out, err := (Auras{}).Write(n, []model.Fight{f}); err == nil || len(out) != 0 {
		t.Fatal("writer skipped final enemy-count validation")
	}
}

func TestAurasDroppedSpellResetsOnlyItsCell(t *testing.T) {
	n, f := auraBudgetFight([]int{2000}, nil, 1)
	w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
		{SpellID: 2001, Name: "Synthetic missing flask", Category: "flask", Evidence: "Synthetic", Ticked: true},
		{SpellID: 1, Name: "Synthetic retained elixir", Category: "elixir", Evidence: "Synthetic", Ticked: true},
	}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := w.Write(n, []model.Fight{f})
	if err != nil || len(out) != 1 {
		t.Fatal("writer", err)
	}
	v := out[0].Value
	if v["truncated"] != true {
		t.Fatal("spell overflow not flagged")
	}
	for _, raw := range v["consumables"].([]any) {
		cell := raw.(object)
		switch cell["category"] {
		case "flask":
			if cell["spell"] != nil || cell["state"] != "unknown" || cell["droppedSpellId"] != int64(2001) {
				t.Fatal("dropped cell not reset with original spell ID", cell)
			}
		case "elixir":
			if cell["spell"] != 0 || cell["state"] != "active" || cell["droppedSpellId"] != nil {
				t.Fatal("retained cell changed", cell)
			}
		default:
			if cell["spell"] != nil || cell["state"] != "unknown" || cell["droppedSpellId"] != nil {
				t.Fatal("unconfigured cell changed", cell)
			}
		}
	}
	again, err := w.Write(n, []model.Fight{f})
	if err != nil || !reflect.DeepEqual(out, again) {
		t.Fatal("dropped spell metadata nondeterministic", err)
	}
}
