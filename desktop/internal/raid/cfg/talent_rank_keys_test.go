package cfg_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

func TestTalentRankKeysCanonical(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, replacement string
	}{
		{"plus", `"+105941": 1`},
		{"leading_zero", `"0105941": 1`},
		{"multiple_leading_zeros", `"00105941": 1`},
		{"canonical_then_plus", `"105941": 1, "+105941": 31`},
		{"plus_then_canonical", `"+105941": 31, "105941": 1`},
		{"canonical_then_zero", `"105941": 1, "0105941": 31`},
		{"zero_then_canonical", `"0105941": 31, "105941": 1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := copyValidationData(t)
			if _, err := cfg.Load(dir); err != nil {
				t.Fatalf("canonical control: %v", err)
			}
			path := filepath.Join(dir, "talent-nodes.json")
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			anchor := []byte(`"105941":1`)
			if bytes.Count(raw, anchor) != 1 {
				t.Fatal("rank-key fixture anchor must be unique")
			}
			raw = bytes.Replace(raw, anchor, []byte(tc.replacement), 1)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			c, err := cfg.Load(dir)
			if c != nil || err == nil {
				t.Fatal("noncanonical rank key accepted")
			}
			if !strings.Contains(err.Error(), "maxRanks") {
				t.Fatalf("missing rank-key diagnostic: %v", err)
			}
		})
	}
}
