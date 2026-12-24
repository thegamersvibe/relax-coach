package pipeline

import (
	"math/big"
	"regexp"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// noPeerLine is the card line for parts without a comparison: per pull for a
// damage dealer or healer (1.9.11 C2), one per night for tank work (1.12.0).
var noPeerLine = regexp.MustCompile(`^((Output and activity|Output|Activity) not scored: no other (healer|dps) on this pull to compare with|(Output and Activity|Output|Activity) not scored on \d+ boss pulls?(, Activity on \d+)?: no fair tank number to compare with)$`)

// noPeerInput is a night of three counted boss kills for role: pulls f1 and
// f3 carry the no-peer marker on the given parts, f2 had a same-role peer.
func noPeerInput(t *testing.T, role string, parts ...string) ExplainInput {
	in := ExplainInput{Fights: map[string]model.Fight{}, Config: testConfig(t), RunKind: model.RunRaid}
	for _, id := range []string{"f1", "f2", "f3"} {
		in.Fights[id] = explainFight(id, true)
		fs := model.FightScore{FightID: id, PlayerID: "p", Role: role, Tenths: model.Some(1000), Coverage: 100}
		for _, name := range []string{"output", "activity"} {
			p := part(name, 1000, counts("baseline_players", 2))
			if id != "f2" && slices.Contains(parts, name) {
				p = model.Part{Name: name, Evidence: model.Evidence{Counts: counts("baseline_players", 1, "no_role_peer", 1)}}
			}
			fs.Parts = append(fs.Parts, p)
		}
		fs.Parts = append(fs.Parts, part("mechanics", 1000, counts("owned_deaths", 0, "measured.deaths", 1, "points_tenths.deaths", 1000)))
		in.Night.Fights = append(in.Night.Fights, fs)
	}
	in.Night.PlayerID, in.Night.Tenths, in.Night.Coverage = "p", model.Some(1000), 100
	in.Summary = score.NightSummary{Role: role, Parts: map[string]*big.Rat{"output": rat(1000), "activity": rat(1000), "mechanics": rat(1000)}}
	return in
}

// C2 (1.9.11, test 29): for a damage dealer or a healer the exact card line,
// one per affected pull, naming only the parts actually not applicable, with
// the pull's role; absent when a peer exists.
func TestExplain_NoPeerLabel(t *testing.T) {
	for _, tc := range []struct {
		role  string
		parts []string
		want  string
	}{
		{"healer", []string{"activity"}, "Activity not scored: no other healer on this pull to compare with"},
		{"dps", []string{"output", "activity"}, "Output and activity not scored: no other dps on this pull to compare with"},
	} {
		why, _ := ExplainPlayer(noPeerInput(t, tc.role, tc.parts...))
		if !slices.Equal(why, []string{tc.want, tc.want}) {
			t.Fatalf("%s %v: why = %q, want the line once for each of the 2 lone pulls", tc.role, tc.parts, why)
		}
	}
	if why, _ := ExplainPlayer(noPeerInput(t, "healer")); len(why) != 0 {
		t.Fatalf("peers on every pull: why = %q", why)
	}
}

// Scoring 1.12.0: a tank's boss pulls without Output or Activity are one line
// with their number, whatever the cause: no other tank, or off-tanking adds.
func TestExplain_TankUnscoredLine(t *testing.T) {
	const tail = ": no fair tank number to compare with"
	change := func(in ExplainInput, id string, edit func(*model.Fight, *model.FightScore)) ExplainInput {
		for i := range in.Night.Fights {
			if fs := &in.Night.Fights[i]; fs.FightID == id {
				f := in.Fights[id]
				edit(&f, fs)
				in.Fights[id] = f
			}
		}
		return in
	}
	offTank := func(f *model.Fight, fs *model.FightScore) {
		fs.Role, fs.Flags = "dps", []string{model.FlagOffTank}
		for i := range fs.Parts {
			if fs.Parts[i].Name != "mechanics" {
				fs.Parts[i] = model.Part{Name: fs.Parts[i].Name, NotBuilt: true}
			}
		}
	}
	trash := func(f *model.Fight, fs *model.FightScore) { f.Boss, f.Success = false, model.Opt{} }
	unmeasured := func(f *model.Fight, fs *model.FightScore) {
		fs.Tenths = model.Opt{}
		for i := range fs.Parts {
			fs.Parts[i].Tenths = model.Opt{}
		}
	}
	measured := func(name string) func(*model.Fight, *model.FightScore) {
		return func(f *model.Fight, fs *model.FightScore) {
			for i := range fs.Parts {
				if fs.Parts[i].Name == name {
					fs.Parts[i] = part(name, 1000, counts("baseline_players", 2))
				}
			}
		}
	}
	both := func() ExplainInput { return noPeerInput(t, "tank", "output", "activity") }
	for _, tc := range []struct {
		name string
		in   ExplainInput
		want []string
	}{
		{"two pulls", both(), []string{"Output and Activity not scored on 2 boss pulls" + tail}},
		{"both causes in one night", change(both(), "f2", offTank), []string{"Output and Activity not scored on 3 boss pulls" + tail}},
		{"trash is not counted", change(both(), "f3", trash), []string{"Output and Activity not scored on 1 boss pull" + tail}},
		{"trash only", change(change(both(), "f1", trash), "f3", trash), nil},
		{"a pull with nothing measured is not counted", change(both(), "f3", unmeasured), []string{"Output and Activity not scored on 1 boss pull" + tail}},
		{"one part", noPeerInput(t, "tank", "activity"), []string{"Activity not scored on 2 boss pulls" + tail}},
		{"parts on different pulls", change(noPeerInput(t, "tank", "activity"), "f2", offTank), []string{"Output not scored on 1 boss pull, Activity on 3" + tail}},
		{"one pull each, not the same one", change(change(both(), "f1", measured("activity")), "f3", measured("output")), []string{"Output not scored on 1 boss pull, Activity on 1" + tail}},
		{"nothing missing", noPeerInput(t, "tank"), nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			why, _ := ExplainPlayer(tc.in)
			if !slices.Equal(why, tc.want) {
				t.Fatalf("why = %q, want %q", why, tc.want)
			}
			card, _ := raiderCard(nil, tc.in)
			for _, l := range tc.want {
				if !slices.Contains(card, l) {
					t.Fatalf("night card = %q, want %q unchanged", card, l)
				}
				if n := result.LineUnits(l); n > result.ExplainMaxLineUnits {
					t.Fatalf("%d units: %q", n, l)
				}
			}
		})
	}
}
