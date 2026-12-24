package cfg_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Under the officers' rules "any flask" leaves a player with no flask aura
// unmeasured only while the built-in files list a flask no log can show. A
// retired flask never counts, so once the only such flask is retired, "any
// flask" with none seen is charged.
func TestHostedAnyFlaskIgnoresARetiredUnseenFlask(t *testing.T) {
	t.Parallel()
	const unseen = `{"itemId": 13506, "name": "Flask of Petrification", "category": "flask"}`
	files := mapConfig(t)
	prep := files["prep-rules.json"].Data
	if bytes.Count(prep, []byte(unseen)) != 1 {
		t.Fatal("the built-in files no longer list the flask with no aura id this test retires")
	}
	files["prep-rules.json"].Data = bytes.Replace(prep, []byte(unseen), []byte(`{"itemId": 13506, "name": "Flask of Petrification", "category": "flask", "retired": true}`), 1)
	const food = 900301
	pull := func(auras ...int64) model.Combatant {
		var s model.Combatant
		for _, id := range auras {
			s.Auras = append(s.Auras, model.Aura{SpellID: id})
		}
		return s
	}
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	// Control: as shipped, the unseen flask leaves "any flask" unmeasured.
	shipped, err := cfg.LoadHostedFS(mapConfig(t), golden)
	if err != nil {
		t.Fatal(err)
	}
	if got := shipped.CheckPrep(cardFor(t, shipped, "", "WARRIOR", "dps"), pull(food), nil); slices.Contains(got.Required, "flask") {
		t.Fatalf("control: any flask, none seen: %+v", got)
	}
	c, err := cfg.LoadHostedFS(files, golden)
	if err != nil {
		t.Fatalf("the officers' rules were refused: %v", err)
	}
	melee := cardFor(t, c, "", "WARRIOR", "dps")
	if len(melee.Flask.Only) != 0 || !melee.Flask.Required {
		t.Fatalf("not an any-flask card: %+v", melee.Flask)
	}
	if got := c.CheckPrep(melee, pull(food), nil); !slices.Contains(got.Required, "flask") || !slices.Contains(got.Missing, "flask") {
		t.Errorf("any flask, none seen, the unseen flask retired: %+v", got)
	}
}
