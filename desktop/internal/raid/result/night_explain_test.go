package result

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
)

func TestNightExplainAdditiveAndEmpty(t *testing.T) {
	in := syntheticNight(t)
	old, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Explain = map[string]Explanation{}
	for _, a := range in.NightRoster() {
		in.Explain[a.ID] = Explanation{}
	}
	empty, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(old.Bytes, empty.Bytes) {
		t.Fatal("empty explanations changed legacy bytes")
	}
	actor := in.NightRoster()[0]
	in.Explain[actor.ID] = Explanation{Why: []string{"Synthetic fact: 1 hit (−1.0 points)", "<tag> & \"quoted\" \u202e"}, Next: []string{"Synthetic action: avoid 1 hit"}}
	file, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var before, after map[string]any
	if err := json.Unmarshal(old.Bytes, &before); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(file.Bytes, &after); err != nil {
		t.Fatal(err)
	}
	players := after["players"].(map[string]any)
	e := players[actor.Name].(map[string]any)["explain"].(map[string]any)
	if e["why"].([]any)[1] != in.Explain[actor.ID].Why[1] {
		t.Fatal("text changed during encoding")
	}
	if before["contentHash"] == after["contentHash"] {
		t.Fatal("explanation excluded from content hash")
	}
	delete(players[actor.Name].(map[string]any), "explain")
	delete(before, "contentHash")
	delete(after, "contentHash")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("optional field changed existing data, scores or night identity")
	}
}
