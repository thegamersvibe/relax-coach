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
	var want []byte
	for _, seq := range []any{int(7), int8(7), int16(7), int32(7), int64(7), uint(7), uint8(7), uint16(7), uint32(7), uint64(7), uintptr(7), namedSigned(7), namedUnsigned(7)} {
		t.Run(fmt.Sprintf("%T", seq), func(t *testing.T) {
			value := object{"kind": "events", "seq": seq}
			p, err := encode(in, limits, registeredExtra{"events", extension("events", ExtraObject{Seq: 7, Value: value})})
			if err != nil {
				t.Fatal(err)
			}
			if want == nil {
				want = p.ManifestJSON
			}
			if !bytes.Equal(want, p.ManifestJSON) {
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
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, seq := range []any{int(8), int64(8), uint32(8), int64(-1), uint64(math.MaxUint64), int64(maxSafe + 1), 7.0, "7", nil, result.FixedDecimal{Value: 70, Scale: 10}} {
		t.Run(fmt.Sprintf("%T-%v", seq, seq), func(t *testing.T) {
			p, err := encode(in, limits, registeredExtra{"events", extension("events", ExtraObject{Seq: 7, Value: object{"kind": "events", "seq": seq}})})
			if err != nil || !reflect.DeepEqual(p, base) {
				t.Fatalf("invalid sequence did not preserve base: %v / %d parts", err, len(p.Parts))
			}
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
			if err != nil {
				t.Fatal(err)
			}
		} else if err != nil || !reflect.DeepEqual(p, base) {
			t.Fatalf("invalid fight binding did not preserve base: %v / %d parts", err, len(p.Parts))
		}
	}
}
