package result_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"testing"
)

func TestCanonicalReusable(t *testing.T) {
	raw, err := result.Canonical(map[string]any{"z": []any{1, int64(2), nil}, "a": "<é>\n\u2028"})
	if err != nil || string(raw) != "{\"a\":\"<é>\\u000a\u2028\",\"z\":[1,2,null]}" {
		t.Fatalf("canonical: %s %v", raw, err)
	}
	if raw, err := result.Canonical(1.5); err == nil || raw != nil {
		t.Fatal("accepted floating point")
	}
}
