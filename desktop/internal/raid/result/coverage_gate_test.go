package result

import (
	"bytes"
	"reflect"
	"testing"
)

func TestCoverageDetailOnlyAddsOptionalFields(t *testing.T) {
	in := syntheticNight(t)
	old, err := Encode(in)
	base := decodeFile(t, old, err)
	in.IncludeCoverageDetail = true
	detail, err := Encode(in)
	extended := decodeFile(t, detail, err)
	delete(base, "contentHash")
	delete(extended, "contentHash")
	for _, value := range obj(extended["players"]) {
		p := obj(value)
		delete(p, "excludedParts")
		delete(obj(p["night"]), "unrankedReason")
		for _, f := range obj(p["fights"]) {
			delete(obj(f), "excludedParts")
		}
	}
	if !reflect.DeepEqual(base, extended) {
		t.Fatal("flag changed scores or base shape")
	}
	in.IncludeCoverageDetail = false
	again, err := Encode(in)
	if err != nil || !bytes.Equal(old.Bytes, again.Bytes) {
		t.Fatal("flag mutated its input", err)
	}
}

func TestCoverageDetailDefaultOff(t *testing.T) {
	file, err := Encode(syntheticNight(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"excludedParts"`, `"unrankedReason"`} {
		if bytes.Contains(file.Bytes, []byte(key)) {
			t.Fatalf("reader-not-ready output contains %s", key)
		}
	}
}
