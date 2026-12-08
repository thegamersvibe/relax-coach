package browse

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func TestCoverageDetailReaderGate(t *testing.T) {
	for _, version := range []int{1, 2} {
		for _, nightDetail := range []bool{false, true} {
			n := r10Night(t)
			n.IncludeCoverageDetail = nightDetail
			file, err := result.Encode(n)
			if err != nil {
				t.Fatal(err)
			}
			in := Input{Config: activityConfig(t), Result: n, NightFile: file, Engine: "test", DeathWindowMs: 10000, FormatVersion: version}
			var registry Registry
			for _, encode := range []func(Input) (Pack, error){Encode, registry.Encode} {
				base, err := encode(in)
				if err != nil {
					t.Fatal(err)
				}
				if version == 2 {
					validateSnapshotPack(t, base)
				}
				for _, p := range base.Parts {
					if bytes.Contains(p.JSON, []byte(`"excludedParts"`)) || bytes.Contains(p.JSON, []byte(`"unrankedReason"`)) {
						t.Fatal("default leaked detail")
					}
				}
				in.IncludeCoverageDetail = true
				detail, err := encode(in)
				if err != nil {
					t.Fatal(err)
				}
				var doc object
				if err := json.Unmarshal(detail.Parts[0].JSON, &doc); err != nil {
					t.Fatal(err)
				}
				found := 0
				for _, v := range doc["players"].([]any) {
					row := v.(map[string]any)
					if _, ok := row["excludedParts"]; ok {
						found++
					}
					delete(row, "excludedParts")
					delete(row, "unrankedReason")
				}
				if found == 0 {
					t.Fatal("opt-in emitted no detail")
				}
				raw, err := json.Marshal(doc)
				if err != nil || !bytes.Equal(raw, base.Parts[0].JSON) {
					t.Fatal("base browse bytes changed", err)
				}
				for i := 1; i < len(base.Parts); i++ {
					if !reflect.DeepEqual(base.Parts[i], detail.Parts[i]) {
						t.Fatal("fight changed")
					}
				}
				in.IncludeCoverageDetail = false
				again, err := encode(in)
				if err != nil || !reflect.DeepEqual(base, again) {
					t.Fatal("flag mutated input", err)
				}
			}
		}
	}
}

func TestCoverageDetailSchemaRefusal(t *testing.T) {
	n := r10Night(t)
	n.Scores[0].UnrankedReason = strings.Repeat("x", 257)
	file, err := result.Encode(n)
	if err != nil {
		t.Fatal(err)
	}
	in := Input{Config: activityConfig(t), Result: n, NightFile: file, Engine: "test", DeathWindowMs: 10000}
	if _, err := Encode(in); err != nil {
		t.Fatal("off flag should not publish reason", err)
	}
	in.IncludeCoverageDetail = true
	if pack, err := Encode(in); err == nil || len(pack.Parts) != 0 {
		t.Fatal("invalid opt-in text published")
	}
}
