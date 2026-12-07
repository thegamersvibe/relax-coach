package browse

import (
	"reflect"
	"strings"
	"testing"
)

// A rolled-back batch must not stay reachable through the spare capacity of
// the returned Parts or Manifest.Extras backing arrays.
func TestExtraRollbackReleasesDroppedBatch(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	big := ExtraObject{Value: object{"kind": "gear", "data": strings.Repeat("x", 64*1024)}}
	var r Registry
	// A valid part is built first; the duplicate descriptor then rolls it back.
	if err := r.Register(extension("gear", big, big)); err != nil {
		t.Fatal(err)
	}
	got, err := r.Encode(in)
	if err != nil || len(got.Parts) != len(base.Parts) || len(got.Manifest.Extras) != 0 {
		t.Fatalf("parts=%d extras=%d err=%v; want base pack", len(got.Parts), len(got.Manifest.Extras), err)
	}
	for i, part := range got.Parts[len(got.Parts):cap(got.Parts)] {
		if !reflect.DeepEqual(part, Part{}) {
			t.Fatalf("dropped part %d still referenced: json=%d gzip=%d bytes", i, len(part.JSON), len(part.Gzip))
		}
	}
	for i, x := range got.Manifest.Extras[len(got.Manifest.Extras):cap(got.Manifest.Extras)] {
		if !reflect.DeepEqual(x, ExtraDigest{}) {
			t.Fatalf("dropped descriptor %d still referenced: %+v", i, x)
		}
	}
}
