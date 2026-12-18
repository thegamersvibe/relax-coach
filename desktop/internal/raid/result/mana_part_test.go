package result_test

import (
	"bytes"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Scoring 1.10.5 section 13: a healer fight row's parts carry "mana" (null
// when unscored); every other row keeps the five parts it had.
func TestManaPartOnHealerRowsOnly(t *testing.T) {
	kill := model.Fight{ID: "kill", Boss: true, EncounterID: 42, StartMs: 1000, EndMs: 61000, DurationMs: model.Some(60000), Success: model.Some(1)}
	healer := model.Actor{ID: "Player-fixture-healer", Name: "InventedHealer-Example"}
	dps := model.Actor{ID: "Player-fixture-dps", Name: "InventedDps-Example"}
	kill.Players = []model.Actor{healer, dps}
	kill.Roles = map[string]string{healer.ID: "healer", dps.ID: "dps"}
	in := result.Input{IncludeMana: true, Kind: model.RunRaid, ConfigVersion: "1.10.5", InstanceID: model.Some(99), Fights: []model.Fight{kill}, Roster: kill.Players}
	for _, p := range kill.Players {
		in.Scores = append(in.Scores, model.NightScore{PlayerID: p.ID, Fights: []model.FightScore{{FightID: kill.ID, PlayerID: p.ID, Role: kill.Roles[p.ID], Parts: []model.Part{{Name: "output"}}}}})
	}
	in.Scores[0].Fights[0].Parts = append(in.Scores[0].Fights[0].Parts, model.Part{Name: "mana", Tenths: model.Some(500), Coverage: 100, Evidence: model.Evidence{Text: "x", Counts: map[string]int64{}}})
	out, err := result.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(out.Bytes, []byte(`"mana":`)); n != 1 {
		t.Fatalf("mana keys %d, want the healer row's only: %s", n, out.Bytes)
	}
	if i := bytes.Index(out.Bytes, []byte(`"mana":{`)); i < 0 || !bytes.Contains(out.Bytes[i:], []byte(`"score":50`)) {
		t.Fatal("the healer's mana part")
	}
}
