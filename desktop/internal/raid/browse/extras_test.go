package browse

import (
	"bytes"
	"errors"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"strings"
	"testing"
)

type extraFunc struct {
	kind  string
	write func(Night, []model.Fight) ([]ExtraObject, error)
}

func (e extraFunc) Kind() string                                          { return e.kind }
func (e extraFunc) Write(n Night, f []model.Fight) ([]ExtraObject, error) { return e.write(n, f) }
func extension(kind string, objects ...ExtraObject) Extra {
	return extraFunc{kind: kind, write: func(Night, []model.Fight) ([]ExtraObject, error) { return objects, nil }}
}
func TestExtrasRegistryOrderingAndUnchangedBase(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var r Registry
	if err := r.Register(extension("positions")); err != nil {
		t.Fatal(err)
	}
	empty, err := r.Encode(in)
	if err != nil || !bytes.Equal(empty.ManifestJSON, base.ManifestJSON) {
		t.Fatal("empty registry changed version")
	}
	id := in.Result.Fights[0].ID
	x := func(seq int) ExtraObject {
		return ExtraObject{FightID: id, Seq: seq, Value: map[string]any{"kind": "events", "fightId": id, "seq": seq}}
	}
	if err := r.Register(extension("gear", ExtraObject{Value: map[string]any{"kind": "gear", "players": []any{}}})); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(extension("events", x(1), x(0))); err != nil {
		t.Fatal(err)
	}
	p, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Manifest.FormatVersion != 2 || len(p.Manifest.Extras) != 3 || len(p.Parts) != 5 {
		t.Fatal("wrong v2 shape")
	}
	if p.Manifest.Extras[0].Kind != "events" || p.Manifest.Extras[0].Seq != 0 || p.Manifest.Extras[2].FightID != nil {
		t.Fatal("wrong extras order")
	}
	for i := range base.Parts {
		if !bytes.Equal(base.Parts[i].JSON, p.Parts[i].JSON) || !bytes.Equal(base.Parts[i].Gzip, p.Parts[i].Gzip) {
			t.Fatal("base bytes changed")
		}
	}
	if !strings.HasSuffix(p.Parts[2].Path, "/x/events/"+id+"/000.json.gz") || !strings.HasSuffix(p.Parts[4].Path, "/x/gear/night/000.json.gz") {
		t.Fatal("wrong extra paths")
	}
	var reversed Registry
	for _, e := range []Extra{extension("events", x(0), x(1)), extension("gear", ExtraObject{Value: map[string]any{"kind": "gear", "players": []any{}}})} {
		if err := reversed.Register(e); err != nil {
			t.Fatal(err)
		}
	}
	again, err := reversed.Encode(in)
	if err != nil || !bytes.Equal(p.ManifestJSON, again.ManifestJSON) {
		t.Fatal("registration order leaked")
	}
}
func TestExtraRefusalsAreAtomic(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []Extra{
		extension("events", ExtraObject{FightID: "../escape", Value: map[string]any{"kind": "events"}}),
		extension("events", ExtraObject{FightID: strings.Repeat("b", 64), Value: map[string]any{"kind": "events"}}),
		extension("events", ExtraObject{Seq: 1000, Value: map[string]any{"kind": "events"}}),
		extension("events", ExtraObject{Value: map[string]any{"kind": "events"}}, ExtraObject{Value: map[string]any{"kind": "events"}}),
		extension("events", ExtraObject{Value: map[string]any{"kind": "gear"}}),
		extension("gear", ExtraObject{Value: map[string]any{"kind": "gear", "payload": strings.Repeat("a", 4*1024*1024)}}),
		extraFunc{kind: "gear", write: func(Night, []model.Fight) ([]ExtraObject, error) { return nil, errors.New("synthetic refusal") }},
	} {
		var r Registry
		if err := r.Register(extra); err != nil {
			t.Fatal(err)
		}
		p, err := r.Encode(in)
		if err != nil || !bytes.Equal(p.ManifestJSON, base.ManifestJSON) || len(p.Parts) != len(base.Parts) {
			t.Fatal("invalid optional extra damaged base", err)
		}
		for i := range base.Parts {
			if !bytes.Equal(p.Parts[i].Gzip, base.Parts[i].Gzip) {
				t.Fatal("base bytes changed")
			}
		}
	}
	var r Registry
	if r.Register(nil) == nil || r.Register(extension("other")) == nil {
		t.Fatal("invalid registry entry")
	}
	if r.Register(extension("gear")) != nil || r.Register(extension("gear")) == nil {
		t.Fatal("duplicate registry kind")
	}
}
