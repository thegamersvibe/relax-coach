package raidworker

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// quietTrashLog is one session: a boss pull (END at 61 s), a quiet stretch
// with no line for longer than PullGapMs, then a trash pull in which the
// logger dies at 92.5 s. No exit: the log ends there.
func quietTrashLog(t *testing.T) []byte {
	t.Helper()
	l := newClockLog(t)
	l.header(0)
	l.hall(1)
	l.pull(1000, 700001)
	trash := model.Actor{ID: "Creature-0-0-0-0-700002-00000002", Name: "Practice Trash", Flags: 0xa48}
	hit := append(fixture.Actor(l.p), fixture.Actor(trash)...)
	hit = append(hit, "900001", fixture.Text("Practice Bolt"), "0x4")
	hit = append(hit, fixture.Advanced(model.Event{InfoUnit: trash.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	hit = append(hit, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	swing := append(fixture.Actor(trash), fixture.Actor(l.p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	l.line(90000, "SPELL_DAMAGE", hit...)
	l.line(91000, "SPELL_DAMAGE", hit...)
	l.line(92400, "SWING_DAMAGE_LANDED", swing...)
	l.line(92500, "UNIT_DIED", append(append(fixture.Actor(model.Actor{}), fixture.Actor(l.p)...), "0")...)
	return l.b.Bytes()
}

// Known limit (#161): a death after a quiet stretch is the
// run's when the log is read alone. A complete session by another logger
// appended after it, stamped earlier or later, ends the run at its last corroborated
// line (the stretch reads like a spiked burst), so the death
// lies after the run's end. App and worker refuse that night; it is never
// published without the death. Read alone, app and worker publish it with the
// death.
func TestAppendedSessionAfterQuietGapRefused(t *testing.T) {
	a := quietTrashLog(t)
	for _, shift := range []time.Duration{-24 * time.Hour, -time.Hour, -2 * time.Minute, 2 * time.Minute, 24 * time.Hour} {
		t.Run(shift.String(), func(t *testing.T) {
			b := otherSession(t, shift, true)
			alone := clockNights(t, a, rules(t)) // app and worker agree
			if len(alone) != 1 || nightDeaths(t, alone[0].Night.Bytes) != 1 {
				t.Fatalf("read alone: %d nights, want one with the trash death", len(alone))
			}
			all := bytes.Join([][]byte{a, b}, nil)
			refusedForDeaths(t, all, rules(t), 0)
			runs, err := Analyze(context.Background(), bytes.NewReader(all), rules(t))
			if err != nil || len(runs) != 1 || runs[0].NightID == alone[0].NightID {
				t.Fatalf("combined runs=%d err=%v want only the other session's night", len(runs), err)
			}
		})
	}
}
