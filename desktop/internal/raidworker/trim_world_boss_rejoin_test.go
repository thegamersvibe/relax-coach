package raidworker

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Independently invented wire rows, never a captured or anonymized player
// log. The log starts outdoors with no zone line. A world boss (difficulty 1,
// 40 players) naming map 1 infers a run for "instance" 1; the client then
// writes map 1 with difficulty 0 (the open world), and ten minutes later a
// second world boss naming map 1 is pulled, followed by outdoor trash.
func worldBossRejoinLog(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Warden", Flags: 0xa48}
	wild := model.Actor{ID: "Creature-0-0-0-0-700100-00000002", Name: outdoorTrash, Flags: 0xa48}
	hit := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
		f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		f = append(f, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
		line(ms, "SPELL_DAMAGE", f...)
	}
	swing := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
		line(ms, "SWING_DAMAGE_LANDED", f...)
	}
	encounter := func(start int64, id int64) int64 {
		line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Warden"), "1", "40", "1")
		line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		hit(start+29000, p, boss)
		swing(start+30000, boss, p)
		line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Warden"), "1", "40", "1", "60000")
		return start + 60000
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	end := encounter(1000, 700001) // no zone line: "instance" 1 is inferred
	line(end+1000, "ZONE_CHANGE", "1", fixture.Text("Synthetic Slopes"), "0")
	end = encounter(end+600000, 700002)
	hit(end+60000, p, wild)
	swing(end+61000, wild, p)
	return b.Bytes()
}

// The second world boss is no return to the run the first one inferred: the
// exit showed map 1 as the open world. The source reads the first pull alone
// (as the openWorld guard did), and the trimmed copy reads back as that night.
func TestWorldBossOnExitMapRejoinsNoRun(t *testing.T) {
	raw := worldBossRejoinLog(t)
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	second := bytes.Index(raw, []byte("ENCOUNTER_START,700002,"))
	firstOnly, err := Analyze(context.Background(), bytes.NewReader(raw[:lineStart(raw, second)]), rules(t))
	if err != nil || len(firstOnly) != 1 {
		t.Fatalf("fixture: the log up to the second pull reads %d runs, err=%v", len(firstOnly), err)
	}
	if len(runs) != 1 {
		t.Fatalf("runs=%d want 1", len(runs))
	}
	run := runs[0]
	if run.Bosses != 1 || run.NightID != firstOnly[0].NightID || bytes.Contains(run.Night.Bytes, []byte(outdoorTrash)) {
		t.Fatalf("bosses=%d (want 1), night differs from the first pull's, or outdoor trash in the night", run.Bosses)
	}
	_, reparsed := trimAndReparse(t, raw, run)
	if err := trimmedNightEquivalent(run, reparsed); err != nil {
		t.Fatalf("%v (trimmed copy parses as %d runs)", err, len(reparsed))
	}
	assertWholeNightEqual(t, run, reparsed[0])
}
