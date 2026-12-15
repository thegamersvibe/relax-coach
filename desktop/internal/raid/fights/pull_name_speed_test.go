package fights

import (
	"fmt"
	"sort"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// pullNameGuardians builds the #201 worst case: a trash pull whose first
// guardianCount name candidates are unowned guardians (all in unowned, which
// project keeps sorted) and whose last candidate is the mob that names it.
func pullNameGuardians(guardianCount int) ([]model.Actor, []string, string) {
	candidates := make([]model.Actor, 0, guardianCount+1)
	unowned := make([]string, 0, guardianCount)
	for i := 0; i < guardianCount; i++ {
		id := fmt.Sprintf("Creature-0-0-0-0-19668-%010d", i)
		candidates = append(candidates, model.Actor{ID: id, Name: "Invented Shadowfiend"})
		unowned = append(unowned, id)
	}
	sort.Strings(unowned)
	mob := "Invented Last Mob"
	candidates = append(candidates, model.Actor{ID: "Creature-0-0-0-0-83-zzzzzzzzzz", Name: mob})
	return candidates, unowned, mob
}

// pullName is called for every trash pull in every read mode and again at
// run end, so a scan of unowned per candidate is quadratic in the guardians a
// pull sees (617 ms at 16k against 14 ms before #201). It must stay a lookup
// in the sorted list: the best of three calls at 16k guardians stays under
// 50 ms, and it still names the pull after the only eligible mob.
func TestPullNameStaysFastAt16kGuardians(t *testing.T) {
	const guardianCount = 16000
	const budget = 50 * time.Millisecond
	candidates, unowned, mob := pullNameGuardians(guardianCount)
	best := time.Duration(1<<63 - 1)
	for i := 0; i < 3; i++ {
		start := time.Now()
		got := pullName(candidates, map[string]string{}, unowned)
		elapsed := time.Since(start)
		if got != mob {
			t.Fatalf("pull name %q want %q", got, mob)
		}
		if elapsed < best {
			best = elapsed
		}
		if best <= budget {
			break
		}
	}
	if best > budget {
		t.Fatalf("pullName at %d unowned guardians took %v (best of 3), over the %v budget", guardianCount, best, budget)
	}
}

// The lookup keeps the name rule: an unowned guardian or a unit a player owns
// never names a pull, the first other candidate does, and none leaves it empty.
func TestPullNameSkipsUnownedAndOwnedCandidates(t *testing.T) {
	owner := "Player-0-0000AAAA"
	cases := []struct {
		name       string
		candidates []model.Actor
		owners     map[string]string
		unowned    []string
		want       string
	}{
		{"first eligible", []model.Actor{{ID: "Creature-a", Name: "A"}, {ID: "Creature-b", Name: "B"}}, nil, []string{"Creature-c"}, "A"},
		{"unowned first", []model.Actor{{ID: "Creature-b", Name: "B"}, {ID: "Creature-a", Name: "A"}}, nil, []string{"Creature-a0", "Creature-b", "Creature-c"}, "A"},
		{"owned first", []model.Actor{{ID: "Creature-b", Name: "B"}, {ID: "Creature-a", Name: "A"}}, map[string]string{"Creature-b": owner}, nil, "A"},
		{"neighbour ids do not match", []model.Actor{{ID: "Creature-b", Name: "B"}}, nil, []string{"Creature-a", "Creature-bb"}, "B"},
		{"none eligible", []model.Actor{{ID: "Creature-a", Name: "A"}, {ID: "Creature-b", Name: "B"}}, map[string]string{"Creature-a": owner}, []string{"Creature-b"}, ""},
		{"no candidates", nil, nil, []string{"Creature-a"}, ""},
	}
	for _, c := range cases {
		if got := pullName(c.candidates, c.owners, c.unowned); got != c.want {
			t.Errorf("%s: pull name %q want %q", c.name, got, c.want)
		}
	}
}

func BenchmarkPullName16kGuardians(b *testing.B) {
	candidates, unowned, _ := pullNameGuardians(16000)
	owners := map[string]string{}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pullName(candidates, owners, unowned)
	}
}
