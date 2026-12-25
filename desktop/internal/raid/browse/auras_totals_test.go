package browse

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Valid synthetic events exercise the real writer, not just its count mirror.
func auraBudgetFight(playerCounts, enemyCounts []int, spans int) (Night, model.Fight) {
	n, f := auraFixture()
	n.Players, f.Players = nil, nil
	add := func(dst model.Actor, count int, enemy bool) {
		for spell := 1; spell <= count; spell++ {
			if spans == 0 {
				f.Events = append(f.Events, auraEvent(f.StartMs, model.AuraApplied, dst, int64(spell)))
			}
			for i := 0; i < spans; i++ {
				apply := auraEvent(f.StartMs+int64(i*2), model.AuraApplied, dst, int64(spell))
				remove := auraEvent(apply.TimeMs+1, model.AuraRemoved, dst, int64(spell))
				if enemy {
					apply.AuraType, remove.AuraType = "DEBUFF", "DEBUFF"
				}
				f.Events = append(f.Events, apply, remove)
			}
		}
	}
	for i, count := range playerCounts {
		p := mt.Player(fmt.Sprintf("Synthetic Player %d", i))
		n.Players = append(n.Players, p)
		f.Players = append(f.Players, p)
		add(p, count, false)
	}
	for i, count := range enemyCounts {
		add(mt.Creature(fmt.Sprintf("Synthetic Enemy %d", i), int64(i+1)), count, true)
	}
	return n, f
}

func TestAurasWriterTotalIntervals(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	for _, tc := range []struct {
		name             string
		players, enemies []int
	}{
		{"players", []int{200, 200}, nil},
		{"mixed", []int{200, 100}, []int{40, 40, 20}},
		{"enemies", nil, []int{40, 40, 40, 40, 40, 40, 40, 40, 40, 40}},
	} {
		for _, over := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/over=%v", tc.name, over), func(t *testing.T) {
				n, f := auraBudgetFight(tc.players, tc.enemies, 50)
				if over {
					apply := f.Events[len(f.Events)-1]
					apply.Kind, apply.TimeMs = model.AuraApplied, f.StartMs+100
					remove := apply
					remove.Kind, remove.TimeMs = model.AuraRemoved, f.StartMs+101
					f.Events = append(f.Events, apply, remove)
				}
				empty := f
				empty.ID, empty.Events = "start:2", nil
				out, err := (Auras{}).Write(n, []model.Fight{empty, f})
				if err == nil && len(out) == 2 && (out[1].Value["truncated"] == true) != over {
					t.Fatal("incorrect truncation flag", out[1].Value["truncated"])
				}
				if err != nil || len(out) != 2 {
					t.Fatalf("totalIntervals at cap: objects=%d err=%v", len(out), err)
				}
				total := 0
				for _, key := range []string{"players", "enemies"} {
					for _, p := range out[1].Value[key].([]any) {
						for _, a := range p.(object)["auras"].([]any) {
							total += len(a.(object)["intervals"].([]any)) / 2
						}
					}
				}
				if total != 20000 {
					t.Fatalf("at cap lost intervals: %d", total)
				}
			})
		}
	}
}

func TestAurasWriterTotalPlayerAuras(t *testing.T) {
	counts := make([]int, 40)
	for i := range counts {
		counts[i] = 200
	}
	for _, over := range []bool{false, true} {
		t.Run(fmt.Sprint("over=", over), func(t *testing.T) {
			if over {
				counts[len(counts)-1]++
			}
			n, f := auraBudgetFight(counts, nil, 0)
			// A prior valid object must survive when a later fight is clipped.
			empty := f
			empty.ID, empty.Events = "start:2", nil
			out, err := (Auras{}).Write(n, []model.Fight{empty, f})
			if err == nil && len(out) == 2 && (out[1].Value["truncated"] == true) != over {
				t.Fatal("incorrect truncation flag", out[1].Value["truncated"])
			}
			if err != nil || len(out) != 2 {
				t.Fatalf("totalPlayerAuras at cap: objects=%d err=%v", len(out), err)
			} else {
				total := 0
				for _, p := range out[1].Value["players"].([]any) {
					total += len(p.(object)["auras"].([]any))
				}
				if total != 8000 {
					t.Fatalf("at cap lost rows: %d", total)
				}
			}
		})
	}
}
