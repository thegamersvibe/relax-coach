package raidworker

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// clockLog writes invented wire rows at times relative to a fixed day, in
// the order they are written (a later row can carry an earlier clock).
// Never a captured or anonymized player log.
type clockLog struct {
	t    *testing.T
	b    bytes.Buffer
	at   time.Time
	p    model.Actor
	boss model.Actor
}

func newClockLog(t *testing.T) *clockLog {
	return &clockLog{t: t, at: time.Date(2026, 1, 3, 19, 0, 0, 0, time.UTC),
		p:    model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511},
		boss: model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}}
}

func (l *clockLog) line(ms int64, name string, f ...fixture.Field) {
	l.t.Helper()
	if err := fixture.Write(&l.b, l.at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
		l.t.Fatal(err)
	}
}

func (l *clockLog) header(ms int64) {
	l.line(ms, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
}

func (l *clockLog) zone(ms, id int64, name string, difficulty int64) {
	l.line(ms, "ZONE_CHANGE", fixture.Number(id), fixture.Text(name), fixture.Number(difficulty))
}

func (l *clockLog) hall(ms int64) { l.zone(ms, 555, "Synthetic Hall", 1) }

// A one-minute boss pull of the instance, as zoneExitLog writes it.
func (l *clockLog) pull(start, id int64) {
	hit := append(fixture.Actor(l.p), fixture.Actor(l.boss)...)
	hit = append(hit, "900001", fixture.Text("Practice Bolt"), "0x4")
	hit = append(hit, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	hit = append(hit, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	swing := append(fixture.Actor(l.boss), fixture.Actor(l.p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	l.line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "555")
	l.line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
	l.line(start+29000, "SPELL_DAMAGE", hit...)
	l.line(start+30000, "SWING_DAMAGE_LANDED", swing...)
	l.line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
}

// Analyze raw, check the runs' boss counts, and check that every run's
// trimmed copy reads back as the source night.
func checkRunsAndTrims(t *testing.T, raw []byte, bosses []int64) {
	t.Helper()
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, run := range runs {
		got = append(got, run.Bosses)
	}
	if len(got) != len(bosses) {
		t.Fatalf("bosses per run=%v want %v", got, bosses)
	}
	for i, run := range runs {
		if run.Bosses != bosses[i] {
			t.Fatalf("bosses per run=%v want %v", got, bosses)
		}
		_, reparsed := trimAndReparse(t, raw, run)
		if err := trimmedNightEquivalent(run, reparsed); err != nil {
			t.Fatalf("run %d: %v (trimmed copy parses as %d runs)", i, err, len(reparsed))
		}
		assertWholeNightEqual(t, run, reparsed[0])
	}
}

// Review repro: boss 1, an open-world exit (map id 1, difficulty 0), then
// the return zone line and boss 2 stamped a day before the exit. Two runs,
// one boss each: an earlier clock never continues a run.
func TestReturnStampedBeforeExitRunsAndTrims(t *testing.T) {
	for _, tc := range []struct {
		name string
		back int64 // the return, relative to the exit
		want []int64
	}{
		{"return_a_day_before_exit", -24 * 3600000, []int64{1, 1}},
		{"return_within_gap", 15 * 60000, []int64{2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			l.hall(1)
			l.pull(1000, 700001)
			exit := int64(70000)
			l.zone(exit, 1, firstExit, 0)
			l.hall(exit + tc.back)
			l.pull(exit+tc.back+1000, 700002)
			checkRunsAndTrims(t, l.b.Bytes(), tc.want)
		})
	}
}
