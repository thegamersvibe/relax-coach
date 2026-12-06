package browse

import (
	"bytes"
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func TestExtraSequenceIntegerKinds(t *testing.T) {
	type namedSigned int32
	type namedUnsigned uint16
	in := sample(t)
	var want, wantPart []byte
	for _, seq := range []any{int(7), int8(7), int16(7), int32(7), int64(7), uint(7), uint8(7), uint16(7), uint32(7), uint64(7), uintptr(7), namedSigned(7), namedUnsigned(7)} {
		t.Run(fmt.Sprintf("%T", seq), func(t *testing.T) {
			value := object{"kind": "events", "seq": seq}
			p, err := encode(in, limits, registeredExtra{"events", extension("events", ExtraObject{Seq: 7, Value: value})})
			if err != nil {
				t.Fatal(err)
			}
			// The extra must be emitted at seq 7 with the normalized payload,
			// not merely leave an identical base-only manifest behind.
			if len(p.Manifest.Extras) != 1 || p.Manifest.Extras[0].Seq != 7 || p.Manifest.Extras[0].FightID != nil {
				t.Fatalf("integer seq %T dropped or misbound: %+v", seq, p.Manifest.Extras)
			}
			part := p.Parts[len(p.Parts)-1].JSON
			if got := obj(t, part); !reflect.DeepEqual(got, map[string]any{"kind": "events", "seq": 7.0}) {
				t.Fatalf("payload not normalized: %v", got)
			}
			if want == nil {
				want, wantPart = p.ManifestJSON, part
			}
			if !bytes.Equal(want, p.ManifestJSON) || !bytes.Equal(wantPart, part) {
				t.Fatal("integer representation changed encoded bytes")
			}
			if !reflect.DeepEqual(value["seq"], seq) {
				t.Fatal("writer-owned payload mutated")
			}
		})
	}
}

func TestExtraPayloadSequenceBinding(t *testing.T) {
	in := sample(t)
	for _, seq := range []any{int(8), int64(8), uint32(8), int64(-1), uint64(math.MaxUint64), int64(maxSafe + 1), 7.0, "7", nil, result.FixedDecimal{Value: 70, Scale: 10}} {
		t.Run(fmt.Sprintf("%T-%v", seq, seq), func(t *testing.T) {
			p, err := encode(in, limits, registeredExtra{"events", extension("events", ExtraObject{Seq: 7, Value: object{"kind": "events", "seq": seq}})})
			assertExtraDropped(t, in, p, err)
		})
	}
}

func TestExtraPayloadFightBinding(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	id := in.Result.Fights[0].ID
	for _, tc := range []struct {
		descriptor string
		payload    any
		valid      bool
	}{
		{id, id, true}, {"", nil, true}, {"", "", true},
		{id, "start:1", false}, {id, nil, false}, {"", id, false},
	} {
		p, err := encode(in, limits, registeredExtra{"events", extension("events", ExtraObject{FightID: tc.descriptor, Value: object{"kind": "events", "fightId": tc.payload}})})
		if tc.valid {
			// Acceptance means exactly one emitted extra bound to the descriptor
			// fight, carrying the payload unchanged, after an untouched base.
			if err != nil || len(p.Manifest.Extras) != 1 {
				t.Fatalf("valid binding %q/%v dropped: extras=%d err=%v", tc.descriptor, tc.payload, len(p.Manifest.Extras), err)
			}
			var wantID *string
			if tc.descriptor != "" {
				descriptor := tc.descriptor
				wantID = &descriptor
			}
			if d := p.Manifest.Extras[0]; d.Kind != "events" || d.Seq != 0 || !reflect.DeepEqual(d.FightID, wantID) {
				t.Fatalf("valid binding %q/%v misbound: %+v", tc.descriptor, tc.payload, d)
			}
			if got := obj(t, p.Parts[len(p.Parts)-1].JSON); !reflect.DeepEqual(got, map[string]any{"kind": "events", "fightId": tc.payload}) {
				t.Fatalf("valid binding payload changed: %v", got)
			}
			if !reflect.DeepEqual(p.Parts[:len(p.Parts)-1], base.Parts) {
				t.Fatal("valid binding changed base parts")
			}
		} else {
			assertExtraDropped(t, in, p, err)
		}
	}
}
