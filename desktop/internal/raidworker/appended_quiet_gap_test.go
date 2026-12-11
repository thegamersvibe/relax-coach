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

// Known limit (#161, also on main): a death after a quiet stretch is the
// run's when the log is read alone. A complete session by another logger
// appended after it, stamped earlier, ends the run at its last corroborated
// line (the stretch reads like a spiked burst), so the combined log's night
// has no death while its trimmed copy, read alone, has it. The trim guard
// refuses that night and nothing is published; it is never uploaded
// without the death.
func TestAppendedSessionAfterQuietGapRefused(t *testing.T) {
	a := quietTrashLog(t)
	for _, shift := range []time.Duration{-24 * time.Hour, -time.Hour, -2 * time.Minute} {
		t.Run(shift.String(), func(t *testing.T) {
			b := otherSession(t, shift, true)
			alone, err := Analyze(context.Background(), bytes.NewReader(a), rules(t))
			if err != nil || len(alone) != 1 || nightDeaths(t, alone[0].Night.Bytes) != 1 {
				t.Fatalf("fixture: runs=%d err=%v want one night with the trash death", len(alone), err)
			}
			all := bytes.Join([][]byte{a, b}, nil)
			runs, err := Analyze(context.Background(), bytes.NewReader(all), rules(t))
			if err != nil || len(runs) != 2 || nightDeaths(t, runs[0].Night.Bytes) != 0 {
				t.Fatalf("combined runs=%d err=%v want two nights, the first without the death (#161)", len(runs), err)
			}
			refusedNight(t, all, runs, runs[0], true, "differs from source")
		})
	}
}
