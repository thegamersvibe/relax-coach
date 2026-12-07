package browse

import (
	"bytes"
	"errors"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"log"
	"reflect"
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
func TestExtrasWriterErrorDropsOnlyFailingExtra(t *testing.T) {
	in := sample(t)
	for _, failed := range []string{"auras", "events", "gear", "positions"} {
		t.Run(failed, func(t *testing.T) {
			var healthy, challenged, failedOnly Registry
			for _, kind := range []string{"auras", "events", "gear", "positions"} {
				part := ExtraObject{Value: map[string]any{"kind": kind}}
				if kind == failed {
					writer := extraFunc{kind: kind, write: func(Night, []model.Fight) ([]ExtraObject, error) {
						// A partial result returned alongside an error must also be dropped.
						return []ExtraObject{part}, errors.New("synthetic refusal")
					}}
					if err := challenged.Register(writer); err != nil {
						t.Fatal(err)
					}
					if err := failedOnly.Register(writer); err != nil {
						t.Fatal(err)
					}
					continue
				}
				for _, r := range []*Registry{&healthy, &challenged} {
					if err := r.Register(extension(kind, part)); err != nil {
						t.Fatal(err)
					}
				}
			}
			want, err := healthy.Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			got, err := challenged.Encode(in)
			if err != nil || !reflect.DeepEqual(got, want) || len(got.Manifest.Extras) != 3 {
				t.Fatalf("writer error changed base or other extras: %v", err)
			}
			base, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			got, err = failedOnly.Encode(in)
			if err != nil || !reflect.DeepEqual(got, base) {
				t.Fatalf("writer error lost base-only pack: %v", err)
			}
		})
	}
}

func assertExtraDropped(t *testing.T, in Input, got Pack, err error) {
	t.Helper()
	want, baseErr := Encode(in)
	if baseErr != nil {
		t.Fatal(baseErr)
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal("extra refusal did not preserve the base pack", err)
	}
}

func TestExtraWriterErrorKeepsBaseAndOtherExtras(t *testing.T) {
	in := sample(t)
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })
	for _, failing := range []string{"auras", "events", "gear", "positions"} {
		t.Run(failing, func(t *testing.T) {
			logs.Reset()
			var control, withFailure Registry
			for _, kind := range []string{"auras", "events", "gear", "positions"} {
				good := extension(kind, ExtraObject{Value: object{"kind": kind}})
				if kind == failing {
					bad := extraFunc{kind: kind, write: func(Night, []model.Fight) ([]ExtraObject, error) {
						return []ExtraObject{{Value: object{"kind": kind}}}, errors.New("private synthetic sentinel")
					}}
					if err := withFailure.Register(bad); err != nil {
						t.Fatal(err)
					}
				} else {
					if err := control.Register(good); err != nil {
						t.Fatal(err)
					}
					if err := withFailure.Register(good); err != nil {
						t.Fatal(err)
					}
				}
			}
			want, err := control.Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			got, err := withFailure.Encode(in)
			if err != nil || !reflect.DeepEqual(got, want) || len(got.Manifest.Extras) != 3 {
				t.Fatal("writer error prevented upload-ready base/other extras", err)
			}
			if !strings.Contains(logs.String(), failing) || strings.Contains(logs.String(), "private synthetic sentinel") {
				t.Fatal("omission must be logged without writer error text")
			}
		})
	}
}

func TestExtraLateFailureRollsBackOnlyItsBatch(t *testing.T) {
	in := sample(t)
	for _, bad := range []ExtraObject{
		{Seq: 0, Value: object{"kind": "events"}}, // duplicates an already built part
		{Seq: 1, Value: object{"kind": "events", "seq": 2}},
		{Seq: 1, Value: object{"kind": "events", "data": strings.Repeat("x", limits.ExtraJSONBytes)}},
		{Seq: 1, Value: object{"kind": "events", "data": 1.5}}, // canonical encoding failure
	} {
		var control, withFailure Registry
		for _, kind := range []string{"auras", "gear"} {
			good := extension(kind, ExtraObject{Value: object{"kind": kind}})
			if err := control.Register(good); err != nil {
				t.Fatal(err)
			}
			if err := withFailure.Register(good); err != nil {
				t.Fatal(err)
			}
		}
		if err := withFailure.Register(extension("events", ExtraObject{Value: object{"kind": "events"}}, bad)); err != nil {
			t.Fatal(err)
		}
		want, err := control.Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		got, err := withFailure.Encode(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatal("late extra failure changed another lane, total or part numbering", err)
		}
	}
}

func TestExtraRefusalsAreIsolated(t *testing.T) {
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
		if err != nil || !reflect.DeepEqual(p, base) {
			t.Fatal("invalid optional extra changed the base pack", err)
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
