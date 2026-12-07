package logfmt_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The event part carries the spell school and the periodic flag; both come
// from the decoder, never from a spell table.
func TestSpellSchoolAndPeriodic(t *testing.T) {
	for _, c := range []struct {
		name     string
		school   uint8
		periodic bool
	}{
		{"SPELL_DAMAGE", 4, false}, {"SPELL_PERIODIC_DAMAGE", 4, true}, {"SWING_DAMAGE_LANDED", 0, false}, {"ENVIRONMENTAL_DAMAGE", 0, false},
	} {
		events, r := decode(damage(t, c.name, false))
		balanced(t, r)
		if len(events) != 1 || events[0].School != c.school || events[0].Periodic != c.periodic {
			t.Fatalf("%s: school=%d periodic=%v", c.name, events[0].School, events[0].Periodic)
		}
	}
	heal := func(name, school string) model.Event {
		f := append(common(), fixture.Number(900002), fixture.Text("Practice Mend"), fixture.Field(school))
		f = append(f, nums(50, 50, 10, 0, 0)...)
		events, r := decode(line(t, name, f...))
		balanced(t, r)
		if len(events) != 1 {
			t.Fatalf("%s: %+v", name, r)
		}
		return events[0]
	}
	if e := heal("SPELL_PERIODIC_HEAL", "0x7f"); !e.Periodic || e.School != 0x7f || e.Kind != model.Heal {
		t.Fatalf("periodic heal: %+v", e)
	}
	for _, bad := range []string{"4", "0x", "0x100", "0xzz", "-0x1"} {
		if e := heal("SPELL_HEAL", bad); e.Periodic || e.School != 0 {
			t.Fatalf("school %q must stay unknown: %+v", bad, e)
		}
	}
}
