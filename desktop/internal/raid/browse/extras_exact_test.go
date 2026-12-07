package browse

import (
	"math/rand"
	"reflect"
	"testing"
)

// assertExtraKept requires the whole pack to equal a known-good control that
// emitted the extra. A nil error alone also fits a base-only pack whose extra
// batch was silently dropped, so it never proves acceptance.
func assertExtraKept(t *testing.T, want, got Pack, err error) {
	t.Helper()
	if len(want.Manifest.Extras) == 0 {
		t.Fatal("control emitted no extra")
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("extra within its limits was not emitted unchanged: extras=%d want %d err=%v", len(got.Manifest.Extras), len(want.Manifest.Extras), err)
	}
}

func TestExtraSliceGzipExactLimit(t *testing.T) {
	in := sample(t)
	rng := rand.New(rand.NewSource(74))
	alphabet := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	noise := make([]byte, 32<<10)
	for i := range noise {
		noise[i] = alphabet[rng.Intn(len(alphabet))]
	}
	x := registeredExtra{"gear", extension("gear", ExtraObject{Value: object{"kind": "gear", "data": string(noise)}})}
	control, err := encode(in, limits, x)
	if err != nil {
		t.Fatal(err)
	}
	if len(control.Manifest.Extras) != 1 {
		t.Fatal("control extra absent")
	}
	part := control.Parts[len(control.Parts)-1]
	// Only the extra's gzip size may meet the lowered slice cap: no base part
	// (raw or gzip) and no other extra budget may bind first.
	for _, base := range control.Parts[:len(control.Parts)-1] {
		if len(base.JSON) >= len(part.Gzip) || len(base.Gzip) >= len(part.Gzip) {
			t.Fatal("base slice masks the extra gzip limit")
		}
	}
	if len(part.JSON) > limits.ExtraJSONBytes || control.Manifest.TotalBytes > limits.Format2Bytes {
		t.Fatal("another budget binds first")
	}
	// Payload gzip exactly at the cap is kept; one byte over the cap is dropped.
	at := limits
	at.SliceBytes = len(part.Gzip)
	got, err := encode(in, at, x)
	assertExtraKept(t, control, got, err)
	over := limits
	over.SliceBytes = len(part.Gzip) - 1
	got, err = encode(in, over, x)
	assertExtraDropped(t, in, got, err)
}
