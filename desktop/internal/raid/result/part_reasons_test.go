package result

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 part reasons (spec SPEC-1.9.12-part-reasons.md, P5, P6).

func validReasons() playerReasons {
	return playerReasons{
		entries:        []partReason{{fightID: "f1", part: "output", reason: "form_unclear", bearMs: 31200, catMs: 27600, unknownMs: 1200}},
		noRankCause:    "form_unclear",
		unrankedReason: "core part not measured: output",
		outputs:        map[string]bool{"f1": false, "f2": false},
	}
}

// P5: each D4 refusal, one case each, plus a valid control.
func TestPartReasons_ValidatorRefuses(t *testing.T) {
	if err := validReasons().validate(); err != nil {
		t.Fatalf("valid control refused: %v", err)
	}
	if err := (playerReasons{}).validate(); err != nil {
		t.Fatalf("empty control refused: %v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*playerReasons)
		want string
	}{
		{"entry on a non-null output", func(r *playerReasons) { r.outputs["f1"] = true }, "without a null output"},
		{"entry on a fight the player has no row in", func(r *playerReasons) { r.entries[0].fightID = "f9" }, "without a null output"},
		{"part outside the list", func(r *playerReasons) { r.entries[0].part = "activity" }, "unknown part reason"},
		{"reason outside the list", func(r *playerReasons) { r.entries[0].reason = "not_measured" }, "unknown part reason"},
		{"negative bearMs", func(r *playerReasons) { r.entries[0].bearMs = -1 }, "negative"},
		{"negative catMs", func(r *playerReasons) { r.entries[0].catMs = -1 }, "negative"},
		{"negative unknownMs", func(r *playerReasons) { r.entries[0].unknownMs = -1 }, "negative"},
		{"duplicate (fightId, part)", func(r *playerReasons) { r.entries = append(r.entries, r.entries[0]) }, "duplicate"},
		{"noRankCause outside the list", func(r *playerReasons) { r.noRankCause = "form unclear" }, "unknown no-rank cause"},
		{"noRankCause without the output core reason", func(r *playerReasons) { r.unrankedReason = model.ReasonLowCoverage }, "without the output core reason"},
		{"noRankCause with no unrankedReason", func(r *playerReasons) { r.unrankedReason = "" }, "without the output core reason"},
		{"noRankCause beside a scored output", func(r *playerReasons) { r.outputs["f2"] = true }, "beside a scored output"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := validReasons()
			r.entries = append([]partReason(nil), r.entries...)
			tc.edit(&r)
			err := r.validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want a refusal containing %q", err, tc.want)
			}
		})
	}
	// The same entries without a cause: a scored output on another fight is fine.
	r := validReasons()
	r.noRankCause, r.outputs["f2"] = "", true
	if err := r.validate(); err != nil {
		t.Fatalf("entries beside a scored output refused: %v", err)
	}
}

// naNight is example() with the player's output not applicable for unclear
// form on its only fight, and the night unranked for the output core part.
func naNight(counts map[string]int64) Input {
	in := example()
	na := model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear, Counts: counts}}
	in.Scores[0].Fights[0].Parts = append(in.Scores[0].Fights[0].Parts, na)
	in.Scores[0].UnrankedReason = model.CorePartReason("output")
	return in
}

// Encode runs the D4 check on what it would publish, only with the gate on.
func TestPartReasons_EncodeRefusesBeforePublication(t *testing.T) {
	in := naNight(map[string]int64{"druid_form_bear_ms": -5, "druid_form_cat_ms": 100, "druid_form_unknown_ms": 0, "druid_form_unclear": 1})
	in.IncludeCoverageDetail, in.IncludePartReasons = true, true
	if file, err := Encode(in); err == nil || len(file.Bytes) != 0 || !strings.Contains(err.Error(), "negative") {
		t.Fatalf("negative form time published: %v", err)
	}
	in.IncludePartReasons = false
	if _, err := Encode(in); err != nil {
		t.Fatalf("gate off judged the unpublished reasons: %v", err)
	}
	good := naNight(map[string]int64{"druid_form_bear_ms": 52500, "druid_form_cat_ms": 45500, "druid_form_unknown_ms": 2000, "druid_form_unclear": 1})
	good.IncludeCoverageDetail, good.IncludePartReasons = true, true
	file, err := Encode(good)
	if err != nil {
		t.Fatal(err)
	}
	id := good.Fights[0].ID
	for _, want := range []string{`"partReasons":[{"bearMs":52500,"catMs":45500,"fightId":"` + id + `","part":"output","reason":"form_unclear","unknownMs":2000}]`, `"noRankCause":"form_unclear"`} {
		if !bytes.Contains(file.Bytes, []byte(want)) {
			t.Fatalf("missing %s in %s", want, file.Bytes)
		}
	}
	// noRankCause sits in the night total, beside unrankedReason.
	night := obj(obj(obj(decodeFile(t, file, nil)["players"])[good.Roster[0].Name])["night"])
	if night["noRankCause"] != "form_unclear" || night["unrankedReason"] != "core part not measured: output" {
		t.Fatalf("night total %v", night)
	}
}

// P6: the synthetic raid golden and a dungeon night are byte-identical with
// the gate on (neither has a druid N3 pull).
func TestPartReasons_GoldensUnchangedGateOn(t *testing.T) {
	in := syntheticNight(t)
	want, err := os.ReadFile(filepath.Join("testdata", "night-golden-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	in.IncludePartReasons = true
	file, err := Encode(in)
	if err != nil || !bytes.Equal(file.Bytes, want) {
		t.Fatalf("raid golden moved with the gate on: %v", err)
	}
	for _, detail := range []bool{false, true} {
		in := syntheticNight(t)
		in.IncludeSpecs, in.IncludeCoverageDetail = true, detail
		off, err := Encode(in)
		if err != nil {
			t.Fatal(err)
		}
		in.IncludePartReasons = true
		on, err := Encode(in)
		if err != nil || !bytes.Equal(on.Bytes, off.Bytes) {
			t.Fatalf("raid night (coverage detail %v) moved with the gate on: %v", detail, err)
		}
	}
	dungeon := example()
	dungeon.Kind = model.RunDungeon
	dungeon.IncludeCoverageDetail = true
	off, err := Encode(dungeon)
	if err != nil {
		t.Fatal(err)
	}
	dungeon.IncludePartReasons = true
	on, err := Encode(dungeon)
	if err != nil || !bytes.Equal(on.Bytes, off.Bytes) {
		t.Fatalf("dungeon night moved with the gate on: %v", err)
	}
}
