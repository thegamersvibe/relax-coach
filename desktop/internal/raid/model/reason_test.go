package model_test

import (
	"testing"
	"unicode/utf16"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The closed list stays name-free, unique and within the site's 256 UTF-16
// code-unit text cap; each core part has its own reason.
func TestUnrankedReasonsClosedList(t *testing.T) {
	want := []string{"role varies", "no second tank to compare with", "not enough measured data", "coverage below ranking minimum", "no boss kill counted tonight",
		"core part not measured: output", "core part not measured: activity", "core part not measured: mechanics",
		"core part not measured: utility", "core part not measured: preparation"}
	got := model.UnrankedReasons()
	if len(got) != len(want) {
		t.Fatalf("reasons %q", got)
	}
	seen := map[string]bool{}
	for i, r := range got {
		if r != want[i] || seen[r] || len(utf16.Encode([]rune(r))) > 256 || !model.KnownUnrankedReason(r) {
			t.Fatalf("reason %d %q", i, r)
		}
		seen[r] = true
	}
	got[0] = "changed"
	if model.UnrankedReasons()[0] != "role varies" || model.KnownUnrankedReason("changed") || model.KnownUnrankedReason("") {
		t.Fatal("reason list is shared or open")
	}
	if model.CorePartReason("mechanics") != want[7] {
		t.Fatal("core reason text")
	}
}
