package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"io"
	"strings"
	"testing"
)

func TestRaidClassCasts(t *testing.T) {
	c := identityConfig(t)
	for _, tc := range []struct {
		name  string
		ids   []int64
		class string
	}{
		{"one class", []int64{20569}, "WARRIOR"},
		{"multiple casts one class", []int64{20569, 20569}, "WARRIOR"},
		{"disagreement", []int64{20569, 19943}, ""},
		{"no casts", nil, ""},
		{"unlisted spell", []int64{999999}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := identityEvents(nil, nil)
			for _, id := range tc.ids {
				es = append(es, model.Event{TimeMs: 200000, Kind: model.CastSuccess, Src: model.Actor{ID: "Player-0-00000001"}, SpellID: id})
			}
			// Evidence after the last fight must repair earlier rows, including stream callbacks.
			for _, stream := range []bool{false, true} {
				p := raidFightParams(c)
				p.DetailsFor = func(model.Fight) bool { return true }
				check := func(f model.Fight) {
					if got := f.Classes["Player-0-00000001"]; got != tc.class {
						t.Fatalf("class=%q want=%q stream=%v", got, tc.class, stream)
					}
				}
				var r fights.Result
				var err error
				if stream {
					r, err = fights.Stream(strings.NewReader("synthetic"), func(r io.Reader, emit func(model.Event)) error {
						io.Copy(io.Discard, r)
						for _, e := range es {
							emit(e)
						}
						return nil
					}, p, func(s fights.StreamedFight) error { check(s.Fight); return nil })
				} else {
					r, err = fights.Build(es, p)
				}
				if err != nil {
					t.Fatal(err)
				}
				wantAmbiguous := 0
				if tc.name == "disagreement" {
					wantAmbiguous = 1
				}
				if r.Runs[0].ClassAmbiguousPlayers != wantAmbiguous {
					t.Fatal("ambiguous cast diagnostic")
				}
				for _, f := range r.Runs[0].Fights {
					check(f)
				}
			}
		})
	}
}
