package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The warcraftlogs attribution is a second dated external baseline with the
// same rules as the foreverlogs one: output only, entries required.
func TestWarcraftLogsScoreValidation(t *testing.T) {
	valid := model.Part{Name: "output", Tenths: model.Some(700), Coverage: 100,
		Baseline: "external:warcraft-logs:2026-01-02", BaselineEntries: model.Some(15),
		Evidence: model.Evidence{Text: "Measured.", Counts: map[string]int64{}}}
	for _, tc := range []struct {
		name   string
		change func(*model.Part)
		bad    bool
	}{
		{"warcraftlogs output", func(p *model.Part) {}, false},
		{"missing entries", func(p *model.Part) { p.BaselineEntries = model.Opt{} }, true},
		{"zero entries", func(p *model.Part) { p.BaselineEntries = model.Some(0) }, true},
		{"activity", func(p *model.Part) { p.Name = "activity" }, true},
		{"bad date", func(p *model.Part) { p.Baseline = "external:warcraft-logs:2026-02-30" }, true},
		{"no date", func(p *model.Part) { p.Baseline = "external:warcraft-logs:" }, true},
		{"unhyphenated", func(p *model.Part) { p.Baseline = "external:warcraftlogs:2026-01-02" }, true},
		{"other provider", func(p *model.Part) { p.Baseline = "external:wcl:2026-01-02" }, true},
		{"case", func(p *model.Part) { p.Baseline = "external:Warcraft-Logs:2026-01-02" }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := valid
			tc.change(&p)
			if err := score.ValidatePart(p); (err != nil) != tc.bad {
				t.Fatalf("part validation: %v, want bad=%v", err, tc.bad)
			}
			rows := []model.NightScore{{Fights: []model.FightScore{{Parts: []model.Part{p}}}}}
			if err := score.Validate(rows); (err != nil) != tc.bad {
				t.Fatalf("score validation: %v, want bad=%v", err, tc.bad)
			}
		})
	}
}
