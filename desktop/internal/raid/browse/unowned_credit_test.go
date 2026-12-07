package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A source-less damage row (environmental) must never be booked into the
// unknown-owner pet row, whatever the event order. The row lives under the
// empty key, so an empty source used to resolve to it once a pet had hit.
func TestUnknownPetRowIgnoresSourcelessDamage(t *testing.T) {
	for _, envFirst := range []bool{false, true} {
		p := mt.Player("Sample-One")
		p.Flags = 1
		pet := mt.Pet("Practice Unknown Pet", p)
		pet.OwnerID = ""
		enemy := mt.Creature("Practice Enemy", 45)
		env := mt.At(13000).Dst(p).Damage(1253, -1).Build()
		if env.Src.ID != "" {
			t.Fatalf("fixture: environmental row has a source %q", env.Src.ID)
		}
		events := []model.Event{
			mt.At(11000).Src(p).Dst(enemy).Damage(100, -1).Build(),
			mt.At(12000).Src(pet).Dst(enemy).Damage(17, -1).Build(),
			env,
		}
		if envFirst {
			env.TimeMs = 11500
			events = []model.Event{events[0], env, events[1]}
		}
		in, _ := summonInput(t, events)
		_, slice := parsedFight(t, in)
		rows := slice["players"].([]any)
		var petRow, playerRow map[string]any
		for _, r := range rows {
			row := r.(map[string]any)
			if row["player"] == nil {
				petRow = row
			} else {
				playerRow = row
			}
		}
		if petRow == nil || petRow["damage"] != float64(17) {
			t.Fatalf("envFirst=%v: unknown pet row must hold only the pet's 17 damage: %v", envFirst, rows)
		}
		if playerRow == nil || playerRow["damage"] != float64(100) {
			t.Fatalf("envFirst=%v: player row damage changed: %v", envFirst, rows)
		}
	}
}
