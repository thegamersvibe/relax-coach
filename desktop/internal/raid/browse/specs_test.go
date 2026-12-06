package browse

import (
	"bytes"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"reflect"
	"strings"
	"testing"
)

func multiSpecInput(t *testing.T) Input {
	in := sample(t)
	base := in.Result.Fights[0]
	id := base.Players[0].ID
	in.Result.Fights = nil
	for i, spec := range []string{"WARRIOR.fury", "WARRIOR.arms", "WARRIOR.fury", ""} {
		f := base
		f.ID = strings.Repeat(string(rune('a'+i)), 64)
		f.StartMs += int64(i) * 20000
		f.EndMs += int64(i) * 20000
		f.Events = append([]model.Event(nil), base.Events...)
		f.Events[0].TimeMs += int64(i) * 20000
		f.Specs = map[string]string{id: spec}
		f.Classes = map[string]string{id: "WARRIOR"}
		in.Result.Fights = append(in.Result.Fights, f)
	}
	rebind(t, &in)
	return in
}
func TestFormatTwoSpecs(t *testing.T) {
	in := multiSpecInput(t)
	in.IncludeSpecs = true
	pack, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	row := obj(t, pack.Parts[0].JSON)["players"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(row["specs"], []any{"WARRIOR.fury", "WARRIOR.arms"}) {
		t.Fatalf("ordered distinct specs: %v", row["specs"])
	}
	for i, want := range []any{"WARRIOR.fury", "WARRIOR.arms", "WARRIOR.fury", nil} {
		row := obj(t, pack.Parts[i+1].JSON)["players"].([]any)[0].(map[string]any)
		got, present := row["spec"]
		if !present || got != want {
			t.Fatalf("fight %d spec=%v present=%v", i, got, present)
		}
	}
}
func TestSpecsReaderGateAndFormatOne(t *testing.T) {
	for _, version := range []int{1, 2} {
		in := multiSpecInput(t)
		in.FormatVersion = version
		base, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, part := range base.Parts {
			rows := obj(t, part.JSON)["players"].([]any)
			for _, v := range rows {
				r := v.(map[string]any)
				if _, ok := r["specs"]; ok {
					t.Fatal("default wrote new field")
				}
				if part.Number > 0 {
					if _, ok := r["spec"]; ok {
						t.Fatal("default wrote fight spec")
					}
				}
			}
		}
		if version == 1 {
			in.IncludeSpecs = true
			next, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			for i, p := range base.Parts {
				if !bytes.Equal(p.JSON, next.Parts[i].JSON) || !bytes.Equal(p.Gzip, next.Parts[i].Gzip) {
					t.Fatal("format 1 changed")
				}
			}
		}
	}
}
func TestSpecsEmpty(t *testing.T) {
	in := sample(t)
	in.IncludeSpecs = true
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	row := obj(t, p.Parts[0].JSON)["players"].([]any)[0].(map[string]any)
	if !reflect.DeepEqual(row["specs"], []any{}) {
		t.Fatalf("empty specs=%v", row["specs"])
	}
}
