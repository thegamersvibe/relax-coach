package result

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestSourceLogExactObjectAndUnknownOmission(t *testing.T) {
	for _, size := range []int64{1, 9007199254740991} {
		in := example()
		in.Source = model.Source{SHA256: strings.Repeat("a", 64), Bytes: size}
		f, err := Encode(in)
		v := decodeFile(t, f, err)
		src, ok := v["sourceLog"]
		if !ok {
			t.Fatal("known raw source omitted")
		}
		if !reflect.DeepEqual(obj(src), map[string]any{"sha256": in.Source.SHA256, "bytes": float64(size)}) {
			t.Fatal(src)
		}
		if !bytes.Contains(f.Bytes, []byte(fmt.Sprintf(`"bytes":%d`, size))) {
			t.Fatal("noninteger source length")
		}
	}
	for _, source := range []model.Source{{}, {SHA256: strings.Repeat("a", 64)}, {Bytes: 123}} {
		in := example()
		in.Source = source
		f, err := Encode(in)
		v := decodeFile(t, f, err)
		if _, ok := v["sourceLog"]; ok {
			t.Fatal("unknown source must be absent")
		}
	}
}

func TestRefuseInvalidPublication(t *testing.T) {
	cases := map[string]func(*Input){
		"unknown kind":                 func(in *Input) { in.Kind = model.RunUnknown },
		"empty visit":                  func(in *Input) { in.Fights = nil },
		"missing config version":       func(in *Input) { in.ConfigVersion = "" },
		"duplicate roster name":        func(in *Input) { in.Roster[1].Name = in.Roster[0].Name },
		"duplicate roster id":          func(in *Input) { in.Roster[1].ID = in.Roster[0].ID },
		"empty roster name":            func(in *Input) { in.Roster[0].Name = "" },
		"duplicate fight":              func(in *Input) { in.Fights = append(in.Fights, in.Fights[0]) },
		"missing fight id":             func(in *Input) { in.Fights[0].ID = "" },
		"unknown outcome":              func(in *Input) { in.Fights[0].Success = model.Some(2) },
		"night score outside range":    func(in *Input) { in.Scores[0].Tenths = model.Some(1001) },
		"fight score outside range":    func(in *Input) { in.Scores[0].Fights[0].Tenths = model.Some(-1) },
		"night coverage outside range": func(in *Input) { in.Scores[0].Coverage = 101 },
		"fight coverage outside range": func(in *Input) { in.Scores[0].Fights[0].Coverage = -1 },
		"zero rank":                    func(in *Input) { in.Scores[0].Rank = model.Some(0) },
		"rank without score":           func(in *Input) { in.Scores[0].Rank = model.Some(1); in.Scores[0].Tenths = model.Opt{} },
		"unknown role":                 func(in *Input) { in.Scores[0].Fights[0].Role = "support" },
		"unknown flag":                 func(in *Input) { in.Scores[0].Fights[0].Flags = []string{"idle"} },
		"wrong flag scope":             func(in *Input) { in.Scores[0].Fights[0].Flags = []string{"newAt60"} },
		"unknown part":                 func(in *Input) { in.Scores[0].Fights[0].Parts[0].Name = "readiness" },
		"duplicate part": func(in *Input) {
			p := in.Scores[0].Fights[0].Parts[0]
			in.Scores[0].Fights[0].Parts = append(in.Scores[0].Fights[0].Parts, p)
		},
		"invalid part coverage":        func(in *Input) { in.Scores[0].Fights[0].Parts[0].Coverage = 0 },
		"invalid part score":           func(in *Input) { in.Scores[0].Fights[0].Parts[0].Tenths = model.Some(1001) },
		"blank evidence":               func(in *Input) { in.Scores[0].Fights[0].Parts[0].Evidence.Text = " \t" },
		"missing counts":               func(in *Input) { in.Scores[0].Fights[0].Parts[0].Evidence.Counts = nil },
		"long evidence":                func(in *Input) { in.Scores[0].Fights[0].Parts[0].Evidence.Text = strings.Repeat("é", 201) },
		"too many evidence times":      func(in *Input) { in.Scores[0].Fights[0].Parts[0].Evidence.AtMs = make([]int64, 21) },
		"unknown baseline":             func(in *Input) { in.Scores[0].Fights[0].Parts[0].Baseline = "all" },
		"output missing baseline":      func(in *Input) { in.Scores[0].Fights[0].Parts[0].Name = "output" },
		"baseline on mechanics":        func(in *Input) { in.Scores[0].Fights[0].Parts[0].Baseline = "role" },
		"provisional without baseline": func(in *Input) { in.Scores[0].Fights[0].Parts[0].Provisional = true },
		"source uppercase":             func(in *Input) { in.Source = model.Source{SHA256: strings.Repeat("A", 64), Bytes: 1} },
		"source nonhex":                func(in *Input) { in.Source = model.Source{SHA256: strings.Repeat("g", 64), Bytes: 1} },
		"source short hash":            func(in *Input) { in.Source = model.Source{SHA256: "abc", Bytes: 1} },
		"source negative":              func(in *Input) { in.Source = model.Source{SHA256: strings.Repeat("a", 64), Bytes: -1} },
		"source too large":             func(in *Input) { in.Source = model.Source{SHA256: strings.Repeat("a", 64), Bytes: 9007199254740992} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := example()
			mutate(&in)
			f, err := Encode(in)
			if err == nil || f.Bytes != nil || f.Name != "" {
				t.Fatalf("invalid input published: %s, %v", f.Name, err)
			}
		})
	}
}

func TestDeathMappingRelativeEvidenceAndWipes(t *testing.T) {
	in := example()
	f := in.Fights[0]
	in.Fights[0].Success = model.Some(0)
	causes := []string{model.CauseAvoidable, model.CauseUnhealed, model.CausePulledAggro, model.CauseLostBoss, model.CauseUnavoidable, model.CauseAfterWipe, model.CauseUnresolved}
	want := []string{"avoidable", "unhealed", "pulledAggro", "tankLostBoss", "unavoidable", "afterWipeCall", "unresolved"}
	for i, cause := range causes {
		d := model.Death{Player: in.Roster[0], FightID: f.ID, TimeMs: f.StartMs + int64(i+1)*100, Cause: cause, Confidence: "high", OwnerKind: model.OwnerNobody, Evidence: []int64{f.StartMs + 10, f.StartMs + 20}}
		switch i {
		case 0, 2, 3:
			d.OwnerKind = model.OwnerPlayer
			d.Owners = []string{in.Roster[0].Name}
		case 1:
			d.OwnerKind = model.OwnerHealers
			d.Owners = []string{in.Roster[0].Name, in.Roster[1].Name}
		case 6:
			d.OwnerKind = model.OwnerUndecided
			d.Confidence = "low"
			d.SuggestedCause = model.CauseUnhealed
		}
		in.Deaths = append(in.Deaths, d)
	}
	in.Wipes = []model.Wipe{{FightID: f.ID, FirstDeath: 0, Following: []int{1, 2}}}
	file, err := Encode(in)
	v := decodeFile(t, file, err)
	ds := obj(obj(v["players"])[in.Roster[0].Name])["deaths"].([]any)
	if len(ds) != len(causes) {
		t.Fatalf("missing deaths: %v", ds)
	}
	for i, row := range ds {
		d := obj(row)
		if d["cause"] != want[i] || d["atMs"] != float64((i+1)*100) {
			t.Fatal(d)
		}
		e := obj(d["evidence"])
		if len(e) != 3 || !reflect.DeepEqual(e["atMs"], []any{float64(10), float64(20)}) || e["text"] != nil || !reflect.DeepEqual(e["counts"], map[string]any{}) {
			t.Fatal("phase-one death evidence must have null text and empty counts", e)
		}
		if i != 6 {
			if _, ok := d["suggestedCause"]; ok {
				t.Fatal("suggestion for resolved death")
			}
		} else if d["suggestedCause"] != "unhealed" || d["ownerKind"] != "undecided" {
			t.Fatal(d)
		}
	}
	wipe := obj(v["wipes"].([]any)[0])
	if obj(wipe["firstDeath"])["player"] != in.Roster[0].Name || len(wipe["following"].([]any)) != 2 {
		t.Fatal(wipe)
	}
	in.Wipes[0].FirstDeath = -1
	in.Wipes[0].Following = nil
	in.Deaths[6].SuggestedCause = ""
	file, err = Encode(in)
	v = decodeFile(t, file, err)
	wipe = obj(v["wipes"].([]any)[0])
	if wipe["firstDeath"] != nil || len(wipe["following"].([]any)) != 0 {
		t.Fatal(wipe)
	}
	ds = obj(obj(v["players"])[in.Roster[0].Name])["deaths"].([]any)
	if obj(ds[6])["suggestedCause"] != nil {
		t.Fatal("missing suggestion not null")
	}
}
