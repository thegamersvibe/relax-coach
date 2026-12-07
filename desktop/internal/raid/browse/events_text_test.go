package browse

import (
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// buiden r1 #2: one bad name in an aura/cast/energize row (the base pack only
// checks damage/heal names) omits that fight's events with an invalidText
// note; the other fights' parts are still written and Write never fails.
func TestEventBadTextOmitsOnlyThatFight(t *testing.T) {
	if !slices.Contains(EventOmitReasons, "invalidText") {
		t.Fatalf("invalidText not in the closed reason list %v", EventOmitReasons)
	}
	night, good := rowsFight("a", false, 3)
	p := night.Players[0]
	mob := mt.Creature("Practice Dummy", 50)
	bad := func(id string, e model.Event) model.Fight {
		_, f := rowsFight(id, false, 3)
		f.Events = append(f.Events, e)
		return f
	}
	for name, f := range map[string]model.Fight{
		"aura spell": bad("b", mt.At(1050).Src(p).Dst(mob).Spell(900100, "Practice \xff Aura").Aura(model.AuraApplied, "BUFF").Build()),
		"unit name":  bad("c", mt.At(1050).Src(model.Actor{ID: "Creature-0-0-0-0-77-0001", Name: "Bad\xffName", Flags: 0xa48}).Dst(p).Spell(900101, "Practice Cast").Aura(model.AuraApplied, "DEBUFF").Build()),
		"miss word":  bad("d", mt.At(1050).Src(p).Dst(mob).Spell(900102, "Practice Swipe").Miss("DO\xffDGE").Build()),
		"long spell": bad("e", mt.At(1050).Src(p).Dst(mob).Spell(900103, strings.Repeat("x", 257)).Aura(model.AuraApplied, "BUFF").Build()),
		// Over 256 UTF-16 units is valid UTF-8 the canonical encoder accepts, so
		// only the explicit text check notes these.
		"long unit": bad("g", mt.At(1050).Src(model.Actor{ID: "Creature-0-0-0-0-77-0002", Name: strings.Repeat("y", 257), Flags: 0xa48}).Dst(p).Spell(900105, "Practice Cast").Aura(model.AuraApplied, "DEBUFF").Build()),
		"long miss": bad("h", mt.At(1050).Src(p).Dst(mob).Spell(900106, "Practice Swipe").Miss(strings.Repeat("Z", 257)).Build()),
	} {
		objects, err := (Events{}).Write(night, []model.Fight{good, f})
		if err != nil {
			t.Fatalf("%s: Write failed the whole night: %v", name, err)
		}
		if len(objects) != 2 || objects[0].FightID != good.ID || objects[0].Value["omitted"] != nil {
			t.Fatalf("%s: the good fight lost its parts: %+v", name, objects)
		}
		got := objects[1]
		if got.FightID != f.ID || got.Seq != 0 || got.Value["omitted"].(object)["reason"] != "invalidText" || got.Value["total"] != 4 {
			t.Fatalf("%s: want one invalidText note, got %+v", name, got.Value)
		}
	}
	// 256 UTF-16 units is still valid text and stays.
	ok := func() model.Fight {
		_, f := rowsFight("f", false, 3)
		f.Events = append(f.Events, mt.At(1050).Src(p).Dst(mob).Spell(900104, strings.Repeat("x", 256)).Aura(model.AuraApplied, "BUFF").Build())
		return f
	}()
	if fp := partsOf(t, Events{}, night, ok); fp.Omitted != "" {
		t.Fatalf("256-unit name omitted: %q", fp.Omitted)
	}
}
