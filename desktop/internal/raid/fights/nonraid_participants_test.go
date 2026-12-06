package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Night membership is raid-only. Dungeons (42) and trash-only runs (44) keep
// the participant rule from before it: every combatant snapshot, every touched
// player whatever its flags, and every resolved pet owner, including an owner
// seen in a fight only through its pet. Expected values are main's output.
func TestNonRaidRunsKeepEveryTouchedPlayer(t *testing.T) {
	member := modeltest.Player("InventedNonRaidMember-Example")
	member.Flags = 0x512
	zero := modeltest.Player("InventedNonRaidZero-Example")
	outsider := modeltest.Player("InventedNonRaidOutsider-Example")
	outsider.Flags = 0x518
	hunter := modeltest.Player("InventedNonRaidHunter-Example")
	hunter.Flags = 0x512
	snapshot := modeltest.Player("InventedNonRaidSnapshot-Example")
	pet := modeltest.Pet("InventedNonRaidPet", hunter)
	pet.Flags = 0x1112
	ids := func(ps []model.Actor) []string {
		out := []string{}
		for _, a := range ps {
			out = append(out, a.ID)
		}
		slices.Sort(out)
		return out
	}
	sorted := func(as ...model.Actor) []string { return ids(as) }
	for _, tc := range []struct {
		instance    int64
		kind        model.RunKind
		roster      []string
		bossPlayers []string
	}{
		{42, model.RunDungeon, sorted(member, zero, outsider, hunter, snapshot), sorted(member, hunter, snapshot)},
		{44, model.RunUnknown, sorted(member, zero, outsider, hunter), nil},
	} {
		events := []model.Event{modeltest.At(0).Zone(tc.instance, "Invented NonRaid", 1).Build()}
		if tc.instance == 42 {
			s, e := modeltest.Encounter(model.Encounter{ID: 7, Name: giant.Name, InstanceID: model.Some(tc.instance), GroupSize: 5, Success: model.Some(1), FightMs: model.Some(1000)}, 1000, 2000)
			events = append(events, s, modeltest.At(1000).Info(model.Combatant{PlayerID: snapshot.ID}).Build(),
				modeltest.At(1001).Src(member).Dst(giant).Damage(5, -1).Build(), modeltest.At(1002).Src(hunter).Dst(giant).Damage(5, -1).Build(), e)
		}
		events = append(events,
			modeltest.At(100000).Src(member).Dst(giant).Damage(10, -1).Build(),
			modeltest.At(100001).Src(zero).Dst(giant).Damage(10, -1).Build(),
			modeltest.At(100002).Src(outsider).Dst(giant).Damage(10, -1).Build(),
			modeltest.At(100003).Src(pet).Dst(giant).Damage(10, -1).Build(),
		)
		built, err := Build(events, params())
		if err != nil {
			t.Fatal(err)
		}
		if msg := streamParity(events, params(), deepCopy(built), nil); msg != "" {
			t.Fatalf("instance %d: stream parity: %s", tc.instance, msg)
		}
		run := only(t, built)
		if run.Kind != tc.kind || !slices.Equal(ids(run.Roster), tc.roster) {
			t.Fatalf("instance %d: kind %v roster %v, want %v", tc.instance, run.Kind, ids(run.Roster), tc.roster)
		}
		last := len(run.Fights) - 1
		trash, detail := run.Fights[last], run.Details[last]
		if tc.bossPlayers != nil && !slices.Equal(ids(run.Fights[0].Players), tc.bossPlayers) {
			t.Fatalf("instance %d: boss players %v, want %v", tc.instance, ids(run.Fights[0].Players), tc.bossPlayers)
		}
		if trash.Boss || !slices.Equal(ids(trash.Players), sorted(member, zero, outsider, hunter)) || trash.Owners[pet.ID] != hunter.ID {
			t.Fatalf("instance %d: trash players %v owners %v", tc.instance, ids(trash.Players), trash.Owners)
		}
		if got := detail.Timelines[hunter.ID].DamageDone; got != 10 {
			t.Fatalf("instance %d: pet-only owner credited %d, want 10", tc.instance, got)
		}
	}
}
