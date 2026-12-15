package pipeline

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// 1.9.12 part reasons, D5 (spec SPEC-1.9.12-part-reasons.md): the per-pull
// label the site renders from a partReasons entry is the Go Why line for that
// pull, "<boss name>: Output not scored: form changed during this pull (bear
// x%, cat y%)", x and y as pct() rounds bearMs and catMs over
// bearMs+catMs+unknownMs. These cases pin the strings the site parity test
// (S6) must match; RELAX_PART_REASONS_LABELS=<file> writes them as JSON.

var partReasonLabelCases = []struct {
	bear, cat, unknown int64
	want               string
}{
	{31200, 27600, 1200, "Old Gloomlurker: Output not scored: form changed during this pull (bear 52%, cat 46%)"},
	{52500, 45500, 2000, "Old Gloomlurker: Output not scored: form changed during this pull (bear 53%, cat 46%)"},
	{1, 1, 0, "Old Gloomlurker: Output not scored: form changed during this pull (bear 50%, cat 50%)"},
	{1, 2, 0, "Old Gloomlurker: Output not scored: form changed during this pull (bear 33%, cat 67%)"},
	{1, 0, 199, "Old Gloomlurker: Output not scored: form changed during this pull (bear 1%, cat 0%)"},
	{0, 0, 60000, "Old Gloomlurker: Output not scored: form changed during this pull (bear 0%, cat 0%)"},
	{0, 0, 0, "Old Gloomlurker: Output not scored: form changed during this pull (bear ?, cat ?)"},
}

func TestPartReasons_LabelIsWhyLine(t *testing.T) {
	type labelCase struct {
		Boss      string `json:"boss"`
		BearMs    int64  `json:"bearMs"`
		CatMs     int64  `json:"catMs"`
		UnknownMs int64  `json:"unknownMs"`
		Label     string `json:"label"`
	}
	out := []labelCase{}
	for _, c := range partReasonLabelCases {
		in := druidInput(t, dpsInput(t).Night.Fights[0].Parts[0], 0)
		f2 := explainFight("f2", true)
		f2.Specs = map[string]string{"p": "DRUID.feral"}
		in.Fights["f2"] = f2
		fs2 := in.Night.Fights[0]
		fs2.FightID = "f2"
		fs2.Parts = append([]model.Part(nil), fs2.Parts...)
		fs2.Parts[0] = model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear,
			Counts: map[string]int64{"druid_form_bear_ms": c.bear, "druid_form_cat_ms": c.cat, "druid_form_unknown_ms": c.unknown, "druid_form_unclear": 1}}}
		in.Night.Fights = append(in.Night.Fights, fs2)
		why, _ := explainShown(in)
		if len(why) == 0 || !strings.Contains(why[0], c.want) {
			t.Fatalf("bear %d cat %d unknown %d: Why %q, want %q", c.bear, c.cat, c.unknown, why, c.want)
		}
		out = append(out, labelCase{Boss: f2.Name, BearMs: c.bear, CatMs: c.cat, UnknownMs: c.unknown, Label: c.want})
	}
	if path := os.Getenv("RELAX_PART_REASONS_LABELS"); path != "" {
		doc := map[string]any{
			"schema":            "relax-part-reasons-labels-v1",
			"keys":              map[string]any{"player": "partReasons", "entry": []string{"fightId", "part", "reason", "bearMs", "catMs", "unknownMs"}, "night": "noRankCause"},
			"parts":             result.PartReasonParts(),
			"reasons":           result.PartReasonReasons(),
			"noRankCauses":      result.NoRankCauses(),
			"perPullFormat":     "<boss name>: " + model.OutputFormUnclear + " (bear <pct(bearMs)>, cat <pct(catMs)>)",
			"pct":               "den = bearMs+catMs+unknownMs; den <= 0 -> \"?\"; else (num*100 + den/2) / den in int64, then \"%\"",
			"outputFormUnclear": model.OutputFormUnclear,
			"nightText":         model.NoRankFormUnclear,
			"replacesNightText": "Unranked: " + model.CorePartReason("output"),
			"unrankedReason":    model.CorePartReason("output"),
			"perPullCases":      out,
			"fixture":           "desktop/internal/raid/score/testdata/go-night-part-reasons-v1.json (S6 source; gate on, r3 all-unclear night)",
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(doc); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
