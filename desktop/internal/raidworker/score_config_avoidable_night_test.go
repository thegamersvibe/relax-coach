package raidworker

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// workerWaterLog is one synthetic Gharalis kill (encounter 3345) in which one
// player takes a Boiling Water hit worth 30% of a known health bar, so the
// built-in avoidable policy charges it and an officer policy can change it.
func workerWaterLog(t *testing.T) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 1, 2, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	nums := func(fields []fixture.Field, values ...int64) []fixture.Field {
		for _, v := range values {
			fields = append(fields, fixture.Number(v))
		}
		return fields
	}
	boss := model.Actor{ID: "Vehicle-0-1-99-1-250075-00000001", Name: "Gharalis the Abyssal", Flags: 0xa48}
	players := make([]model.Actor, 6)
	for i := range players {
		players[i] = model.Actor{ID: "Player-8888-0000CD0" + string(rune('1'+i)), Name: "Waterpolicy" + string(rune('A'+i)) + "-Example", Flags: 0x514}
	}
	write(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	write(time.Millisecond, "ZONE_CHANGE", fixture.Number(2981), fixture.Text("Synthetic Instance"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(3345), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(2981))
	for _, p := range players {
		write(time.Second+time.Millisecond, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
	}
	for i, p := range players {
		hit := append(fixture.Actor(p), fixture.Actor(boss)...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		write(time.Duration(i+2)*time.Second, "SWING_DAMAGE_LANDED", nums(hit, 6000, 6000, -1, 1, 0, 0, 0, 0, 0, 0)...)
	}
	victim := players[1]
	water := append(fixture.Actor(boss), fixture.Actor(victim)...)
	water = append(water, fixture.Number(1328846), fixture.Text("Boiling Water"), "0x4")
	water = append(water, fixture.Advanced(model.Event{InfoUnit: victim.ID, HP: model.Some(70000), HPMax: model.Some(100000)})...)
	write(20*time.Second, "SPELL_DAMAGE", append(nums(water, 30000, 30000, -1, 4, 0, 0, 0, 0, 0, 0), "ST")...)
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(3345), fixture.Text(boss.Name), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

type mechanicsEvidence struct {
	Counts map[string]int64
	Text   string
}

// victimMechanics is the hit player's mechanics evidence in the night's one fight.
func victimMechanics(t *testing.T, night []byte) mechanicsEvidence {
	t.Helper()
	var n struct {
		Players map[string]struct {
			Fights map[string]struct {
				Parts struct {
					Mechanics struct{ Evidence mechanicsEvidence }
				}
			}
		}
	}
	if err := json.Unmarshal(night, &n); err != nil {
		t.Fatal(err)
	}
	fights := n.Players["WaterpolicyB-Example"].Fights
	if len(fights) != 1 {
		t.Fatalf("victim fights: %d", len(fights))
	}
	for _, f := range fights {
		return f.Parts.Mechanics.Evidence
	}
	return mechanicsEvidence{}
}

// The worker and the app score the same night under the same officer policy,
// on a night the policy changes: turning Boiling Water off removes the
// charge from the night, and a document without the section scores exactly
// the built-in policy on both producers.
func TestScoreConfigAvoidablePolicyChangesNightOnBothProducers(t *testing.T) {
	raw := workerWaterLog(t)
	off := withAvoidable(t, `{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":false}],"progressBosses":[]}`)
	plain := fixtureBytes(t, "rules-body.json")
	worker := func(doc []byte) []byte {
		sc := fixtureConfig(t)
		sc.rules = &siteDoc{int64(7), doc}
		f := newFakeSite(t, raw, withNextSession(t, raw))
		f.scoreConfig = sc
		s := runMerged(t, f, pipelineMergeConfig(t, f))
		wantNote(t, s, ScoreConfig{Rules: "hosted:7", Baseline: "hosted:2026-01-02.1"})
		got := f.workerNight(t)
		if want := appNight(t, f.uploadedRaw(t), appConfig(t, doc, sc.baseline.body)); !bytes.Equal(got, want) {
			t.Fatalf("worker night is not the app's night under the same document:\n%.600s", got)
		}
		return got
	}
	withPolicy, builtIn := worker(off), worker(plain)
	// A policy that touches only an ability nobody was hit by changes
	// nothing: the night is byte-identical to the built-in one. Boiling
	// Water is the only Gharalis ability in the officer vocabulary, so the
	// unhit ability is a listed one of another boss.
	unhit := withAvoidable(t, `{"enabled":true,"abilities":[{"encounterId":3340,"spellId":1272606,"enabled":false}],"progressBosses":[]}`)
	if got := worker(unhit); !bytes.Equal(got, builtIn) {
		t.Fatalf("a policy on an unhit ability changed the night:\n%.800s\nbuilt-in:\n%.800s", got, builtIn)
	}
	// The built-in policy charges the 30% hit: 30 points off 100.
	if got := victimMechanics(t, builtIn); got.Counts["points_tenths.avoidable"] != 700 || got.Counts["avoidable_spell_1328846_hits"] != 1 || strings.Contains(got.Text, "officers") {
		t.Fatalf("built-in night: %+v", got)
	}
	// Turned off by officers: the hit is no longer charged, and the night says why.
	if got := victimMechanics(t, withPolicy); got.Counts["points_tenths.avoidable"] != 1000 || !strings.Contains(got.Text, "Boiling Water: turned off by officers") {
		t.Fatalf("officer night: %+v", got)
	}
	if reflect.DeepEqual(withoutLabels(t, withPolicy), withoutLabels(t, builtIn)) {
		t.Fatal("the officer policy did not change the night's scores")
	}
}
