package score_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

const adviceWater = 1328846 // Boiling Water, avoidable on encounter 3345

// adviceFight is an invented one-minute pull, off ms after the first one, in
// which all six players keep hitting the boss.
func adviceFight(id string, off, success int64, ev ...model.Event) model.Fight {
	for i := 1; i <= 6; i++ {
		for at := int64(500); at < 60000; at += 1500 {
			ev = append(ev, fbHit(at, fbP(i), fbBoss(fbGharalis), 100, 1000))
		}
	}
	f := fbFight(fbGharalis, ev...)
	f.ID, f.Success = id, model.Some(success)
	f.StartMs += off
	f.EndMs += off
	for i := range f.Events {
		f.Events[i].TimeMs += off
	}
	return f
}

// adviceWaterHits are two Boiling Water hits on the first player.
func adviceWaterHits() []model.Event {
	return []model.Event{
		fbHit(20000, fbBoss(fbGharalis), fbP(1), adviceWater, 1),
		fbHit(26000, fbBoss(fbGharalis), fbP(1), adviceWater, 7000),
	}
}

func adviceDeath(id string, off int64) model.Death {
	return model.Death{Player: fbP(1), TimeMs: fbStart + off + 30000, FightID: id, Cause: "avoidable", Confidence: "high", OwnerKind: "player", Owners: []string{fbP(1).Name}}
}

// adviceFor scores the night and returns the first player's night score, his
// Mechanics points and his next-raid advice.
func adviceFor(t *testing.T, c cfg.Config, fs []model.Fight, ds []model.Death, reports ...model.PrepReport) (night model.Opt, mechanics string, next []string) {
	t.Helper()
	byID := map[string]model.Fight{}
	for _, f := range fs {
		byID[f.ID] = f
	}
	n := score.NewNight(model.RunRaid, fs, reports, c)
	for _, f := range fs {
		n.Fight(f, ds)
	}
	for _, ns := range n.Result() {
		if ns.PlayerID != fbP(1).ID {
			continue
		}
		sum, err := score.NightRoleParts(model.RunRaid, fs, ns, c)
		if err != nil {
			t.Fatal(err)
		}
		if sum.Parts["mechanics"] == nil {
			t.Fatal("mechanics not measured")
		}
		_, next = pipeline.ExplainPlayer(pipeline.ExplainInput{Night: ns, Summary: sum, Fights: byID, Config: c, RunKind: model.RunRaid, Cost: func(m score.Mistake) model.Opt { return n.Cost(ns.PlayerID, m) }})
		return ns.Tenths, sum.Parts["mechanics"].FloatString(1), next
	}
	t.Fatal("player not scored")
	return
}

// Issue 191: farm wipes past the cap weigh the same together however many
// they are, so more of them change neither the score nor the advice.
func TestFarmWipesPastTheCapKeepTheAdvice(t *testing.T) {
	c := noRescueConfig(t)
	var wantNight model.Opt
	var wantMechanics string
	for wipes := 1; wipes <= 6; wipes++ {
		fs := []model.Fight{adviceFight("kill", 0, 1, adviceWaterHits()...)}
		var ds []model.Death
		for i := 0; i < wipes; i++ {
			id, off := fmt.Sprintf("wipe%d", i), int64(i+1)*300000
			fs = append(fs, adviceFight(id, off, 0))
			ds = append(ds, adviceDeath(id, off))
		}
		night, mechanics, next := adviceFor(t, c, fs, ds)
		if wipes == 1 {
			wantNight, wantMechanics = night, mechanics
		}
		if night != wantNight || mechanics != wantMechanics {
			t.Fatalf("%d farm wipes: night %v mechanics %s, want %v and %s (the cap holds their weight)", wipes, night, mechanics, wantNight, wantMechanics)
		}
		if !slices.ContainsFunc(next, func(l string) bool { return strings.HasPrefix(l, "Move out of Boiling Water: 2 hits") }) {
			t.Errorf("%d farm wipes: next %q, want the Boiling Water advice", wipes, next)
		}
	}
}

// A farm wipe the rules weigh at 0 costs no points, so its hits give no advice.
func TestZeroWeightFarmWipeGivesNoAdvice(t *testing.T) {
	c := noRescueConfig(t)
	c.Scoring.Night.FarmWipeWeight = 0
	fs := []model.Fight{adviceFight("kill", 0, 1), adviceFight("wipe", 300000, 0, adviceWaterHits()...)}
	_, _, next := adviceFor(t, c, fs, []model.Death{adviceDeath("kill", 0)})
	if slices.ContainsFunc(next, func(l string) bool { return strings.HasPrefix(l, "Move out of") }) {
		t.Errorf("hits only on a zero-weight wipe: next %q, want no avoidable advice", next)
	}
}

// adviceBattalion is an adviceFight on encounter 3339: on the kill one Boulder
// Toss hits the first player for 7000, on a wipe two Fel Fire hits do 3000 each.
func adviceBattalion(id string, off, success int64) model.Fight {
	boss := model.Actor{ID: "Creature-0-0-0-0-250080-00000001", Name: "Commander", Flags: 0xa48}
	boulder := model.Actor{ID: "Creature-0-0-0-0-263934-00000002", Name: "Boulder", Flags: 0xa48}
	ev := []model.Event{fbHit(20000, boulder, fbP(1), 1291088, 7000)}
	if success == 0 {
		ev = []model.Event{fbHit(20000, boss, fbP(1), 1313148, 3000), fbHit(21000, boss, fbP(1), 1313148, 3000)}
	}
	f := adviceFight(id, off, success, ev...)
	f.Name, f.EncounterID, f.BossUnits = "Time-Lost Battalion", 3339, []string{boss.ID}
	for i := range f.Events {
		if f.Events[i].Dst.ID == fbBoss(fbGharalis).ID {
			f.Events[i].Dst = boss
		}
	}
	return f
}

// Issue 191, two abilities: the farm wipes' own mistake adds up to more raw
// damage than the kill's, but past the cap it costs no more points, so the
// advice keeps naming the kill's ability.
func TestFarmWipesPastTheCapKeepTheAbility(t *testing.T) {
	c := config(t)
	fs := []model.Fight{adviceBattalion("kill", 0, 1)}
	var wantNight model.Opt
	var wantMechanics string
	for wipes := 1; wipes <= 6; wipes++ {
		fs = append(fs, adviceBattalion(fmt.Sprintf("wipe%d", wipes), int64(wipes)*300000, 0))
		night, mechanics, next := adviceFor(t, c, fs, nil)
		if wipes == 1 {
			wantNight, wantMechanics = night, mechanics
		}
		if night != wantNight || mechanics != wantMechanics {
			t.Fatalf("%d farm wipes: night %v mechanics %s, want %v and %s (the cap holds their weight)", wipes, night, mechanics, wantNight, wantMechanics)
		}
		if len(next) != 1 || !strings.HasPrefix(next[0], "Move out of Boulder Toss: 1 hit ") {
			t.Errorf("%d farm wipes: next %q, want the Boulder Toss advice", wipes, next)
		}
	}
}
