package result

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestRefuseInvalidDeathMetadata(t *testing.T) {
	cases := map[string]func(*Input){
		"unknown confidence": func(in *Input) { in.Deaths[0].Confidence = "certain" },
		"unknown owner":      func(in *Input) { in.Deaths[0].OwnerKind = "raid" },
		"unresolved charges player": func(in *Input) {
			in.Deaths[0].OwnerKind = model.OwnerPlayer
			in.Deaths[0].Owners = []string{in.Roster[0].Name}
		},
		"unresolved suggests unresolved": func(in *Input) { in.Deaths[0].SuggestedCause = model.CauseUnresolved },
		"resolved has suggestion": func(in *Input) {
			in.Deaths[0].Cause = model.CauseAvoidable
			in.Deaths[0].SuggestedCause = model.CauseUnhealed
		},
		"undecided names owner":      func(in *Input) { in.Deaths[0].Owners = []string{in.Roster[0].Name} },
		"player needs one owner":     func(in *Input) { in.Deaths[0].Cause = model.CauseAvoidable; in.Deaths[0].OwnerKind = model.OwnerPlayer },
		"healers need owners":        func(in *Input) { in.Deaths[0].Cause = model.CauseUnhealed; in.Deaths[0].OwnerKind = model.OwnerHealers },
		"too much death evidence":    func(in *Input) { in.Deaths[0].Evidence = make([]int64, 21) },
		"death id and name disagree": func(in *Input) { in.Deaths[0].Player.ID = in.Roster[1].ID },
		"invalid null summary index": func(in *Input) { in.Wipes[0].FirstDeath = -2 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := example()
			in.Fights[0].Success = model.Some(0)
			in.Deaths = []model.Death{{FightID: in.Fights[0].ID, Player: in.Roster[0], TimeMs: in.Fights[0].StartMs + 10, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided}}
			in.Wipes = []model.Wipe{{FightID: in.Fights[0].ID, FirstDeath: 0}}
			mutate(&in)
			if out, err := Encode(in); err == nil || out.Bytes != nil {
				t.Fatal("invalid metadata published", err)
			}
		})
	}
}

func TestWipeIndicesStayFightLocalWhilePlayerDeathsSort(t *testing.T) {
	in := example()
	a := in.Fights[0]
	a.Success = model.Some(0)
	b := a
	b.ID = "second-fight"
	b.StartMs += 120000
	b.EndMs += 120000
	in.Fights = []model.Fight{a, b}
	makeDeath := func(f model.Fight, at int64) model.Death {
		return model.Death{FightID: f.ID, Player: in.Roster[0], TimeMs: f.StartMs + at, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided}
	}
	in.Deaths = []model.Death{makeDeath(b, 50), makeDeath(b, 10), makeDeath(a, 20)}
	in.Wipes = []model.Wipe{{FightID: b.ID, FirstDeath: 1, Following: []int{0}}, {FightID: a.ID, FirstDeath: 0}}
	before := append([]model.Death{}, in.Deaths...)
	file, err := Encode(in)
	v := decodeFile(t, file, err)
	deaths := obj(obj(v["players"])[in.Roster[0].Name])["deaths"].([]any)
	if obj(deaths[0])["fightId"] != a.ID || obj(deaths[1])["atMs"] != float64(10) || obj(deaths[2])["atMs"] != float64(50) {
		t.Fatal(deaths)
	}
	wipes := v["wipes"].([]any)
	if obj(obj(wipes[1])["firstDeath"])["atMs"] != float64(10) || obj(obj(wipes[1])["following"].([]any)[0])["atMs"] != float64(50) {
		t.Fatal(wipes)
	}
	if !reflect.DeepEqual(in.Deaths, before) {
		t.Fatal("input death order changed")
	}
}
