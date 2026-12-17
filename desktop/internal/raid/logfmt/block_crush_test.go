package logfmt_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Tank judging B (TB1): the damage suffix's blocked amount (field 6) and
// crushing flag (field 10) are decoded for the tank Why facts. Both are
// json:"-" and sit in Event padding, as Periodic and School do.
func TestDamageBlockedAndCrushing(t *testing.T) {
	suffix := func(blocked string, crit, crushing int64) []fixture.Field {
		return []fixture.Field{fixture.Number(87), fixture.Number(99), fixture.Number(-1), fixture.Number(1), fixture.Number(0), fixture.Field(blocked), fixture.Number(7), fixture.Number(crit), fixture.Number(0), fixture.Number(crushing)}
	}
	decodeOne := func(name string, adv bool, s []fixture.Field) model.Event {
		t.Helper()
		f := common()
		if name != "SWING_DAMAGE" && name != "SWING_DAMAGE_LANDED" {
			f = append(f, spell()...)
		}
		if adv {
			f = append(f, advanced(bram.ID)...)
		}
		f = append(f, s...)
		if name != "SWING_DAMAGE" && name != "SWING_DAMAGE_LANDED" {
			f = append(f, "ST")
		}
		events, r := decode(line(t, name, f...))
		balanced(t, r)
		if len(events) != 1 {
			t.Fatalf("%s advanced=%v: %+v", name, adv, r)
		}
		return events[0]
	}
	for _, name := range []string{"SWING_DAMAGE", "SWING_DAMAGE_LANDED", "SPELL_DAMAGE", "RANGE_DAMAGE"} {
		for _, adv := range []bool{true, false} {
			e := decodeOne(name, adv, suffix("312", 0, 1))
			if e.Blocked != 312 || !e.Crushing || e.Crit || e.Amount != model.Some(87) || e.Absorbed != model.Some(7) {
				t.Fatalf("%s advanced=%v: blocked=%d crushing=%v crit=%v %+v", name, adv, e.Blocked, e.Crushing, e.Crit, e)
			}
			e = decodeOne(name, adv, suffix("0", 1, 0))
			if e.Blocked != 0 || e.Crushing || !e.Crit {
				t.Fatalf("%s advanced=%v plain crit: blocked=%d crushing=%v crit=%v", name, adv, e.Blocked, e.Crushing, e.Crit)
			}
		}
	}
	// A blocked value that is not a uint32 is unknown (0), never wrapped.
	for _, bad := range []string{"-5", "x", "4294967296", "4294967297", "1.5", ""} {
		if e := decodeOne("SWING_DAMAGE_LANDED", true, suffix(bad, 0, 0)); e.Blocked != 0 {
			t.Fatalf("blocked %q decoded as %d", bad, e.Blocked)
		}
	}
	if e := decodeOne("SWING_DAMAGE_LANDED", true, suffix("4294967295", 0, 0)); e.Blocked != 4294967295 {
		t.Fatalf("max uint32 blocked decoded as %d", e.Blocked)
	}
	// Only "1" is crushing, as only "1" is a crit.
	for _, word := range []string{"0", "nil", "2"} {
		s := suffix("0", 0, 0)
		s[9] = fixture.Field(word)
		if e := decodeOne("SWING_DAMAGE_LANDED", true, s); e.Crushing {
			t.Fatalf("crushing %q read as crushing", word)
		}
	}
}
