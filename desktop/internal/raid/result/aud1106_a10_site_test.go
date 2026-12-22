package result

import (
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"os"
	"strings"
	"testing"
)

// Site origin/main 2e607f1 src/lib/companion/nightFile.ts:12-42,
// 58-76, 86-103 and nightExplain.ts:15. Check the object boundaries too:
// an accepted player key is not necessarily an accepted fight or root key.
func TestSiteNightKeys(t *testing.T) {
	raw, err := os.ReadFile("testdata/aud1106_a10_site_keys.json")
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]string
	if err = json.Unmarshal(raw, &keys); err != nil {
		t.Fatal(err)
	}
	check := func(kind string, v any) map[string]any {
		t.Helper()
		o := v.(map[string]any)
		for k := range o {
			if !strings.Contains(" "+keys[kind]+" ", " "+k+" ") {
				t.Errorf("site refuses %s.%s", kind, k)
			}
		}
		return o
	}
	in := example()
	in.IncludeCoverageDetail = true
	in.NightMode = "killsOnly"
	f := &in.Scores[0].Fights[0]
	f.Role = "healer"
	in.Fights[0].Roles[f.PlayerID] = f.Role
	in.Explain = map[string]Explanation{f.PlayerID: {Why: []string{"One kill counted."}}}
	for _, p := range []model.Part{{Name: "mana", NotBuilt: true}, {Name: "mana", Tenths: model.Some(810), Coverage: 90, Evidence: model.Evidence{Text: "Measured", Counts: map[string]int64{}}}} {
		f.Parts = append(f.Parts[:2], p)
		file, e := Encode(in)
		root := check("root", decodeFile(t, file, e))
		check("time", root["start"])
		check("raid", root["raid"])
		for _, v := range root["fights"].([]any) {
			check("time", check("fight", v)["start"])
		}
		for _, v := range root["players"].(map[string]any) {
			row := check("player", v)
			check("night", row["night"])
			if x := row["explain"]; x != nil {
				check("explain", x)
			}
			for _, x := range row["fights"].(map[string]any) {
				r := check("row", x)
				parts := check("parts", r["parts"])
				if len(parts) != 5 {
					t.Errorf("parts: got %d keys", len(parts))
				}
				for _, y := range parts {
					if y != nil {
						check("evidence", check("part", y)["evidence"])
					}
				}
			}
		}
		if strings.Contains(string(file.Bytes), `"mana"`) {
			t.Error("mana escaped gate (including excludedParts)")
		}
	}
}
