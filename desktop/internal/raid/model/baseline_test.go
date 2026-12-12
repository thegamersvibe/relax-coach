package model_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestIsExternalBaseline(t *testing.T) {
	for value, want := range map[string]bool{
		"external:forever-logs:2026-01-02":  true,
		"external:warcraft-logs:2026-01-02": true,
		"external:warcraft-logs:2026-02-30": false,
		"external:forever-logs:2026-1-2":    false,
		"external:warcraftlogs:2026-01-02":  false,
		"external:foreverlogs:2026-01-02":   false,
		"external:wcl:2026-01-02":           false,
		"external:warcraft-logs:":           false,
		"external:":                         false,
		"role":                              false,
		"":                                  false,
	} {
		if got := model.IsExternalBaseline(value); got != want {
			t.Errorf("IsExternalBaseline(%q) = %v, want %v", value, got, want)
		}
	}
	// The foreverlogs-only check stays exactly as it was.
	if !model.IsForeverBaseline("external:forever-logs:2026-01-02") || model.IsForeverBaseline("external:warcraft-logs:2026-01-02") {
		t.Fatal("IsForeverBaseline changed")
	}
}
