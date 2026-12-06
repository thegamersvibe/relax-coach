package browse

import (
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestNightSpecExtensionValidatesEveryID(t *testing.T) {
	for _, spec := range []string{"WARRIOR.arms", "UNKNOWN.spec"} {
		var doc document
		raw := `{"fights":[{"id":"f"}],"players":{"Synthetic":{"fights":{"f":{"specId":"` + spec + `"}}}}}`
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatal(err)
		}
		v := object{"players": []any{object{}}}
		err := appendNightSpecs(v, doc, []model.Actor{{Name: "Synthetic"}})
		if (err == nil) != (spec == "WARRIOR.arms") {
			t.Fatalf("extension validation spec=%q error=%v", spec, err)
		}
	}
}
