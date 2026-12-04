package result_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"testing"
)

func TestCanonicalExtensionFixedPoint(t *testing.T) {
	for _, tc := range []struct {
		value, scale int64
		want         string
	}{
		{5, 10, "0.5"}, {-5, 10, "-0.5"}, {-125, 100, "-1.25"}, {-1, 100, "-0.01"}, {0, 100, "0.00"}, {30, 10, "3.0"},
	} {
		raw, err := result.Canonical(result.FixedDecimal{Value: tc.value, Scale: tc.scale})
		if err != nil || string(raw) != tc.want {
			t.Fatalf("fixed %d/%d: %s %v", tc.value, tc.scale, raw, err)
		}
	}
	if raw, err := result.Canonical(result.FixedDecimal{Value: 1, Scale: 3}); err == nil || raw != nil {
		t.Fatal("unsupported scale admitted")
	}
}
