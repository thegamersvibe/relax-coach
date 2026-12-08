package browse

import (
	"bytes"
	"compress/gzip"
	"math"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// onePart is the single part of a small fight built by the real writer.
func onePart(t *testing.T, night Night, f model.Fight) object {
	t.Helper()
	fp := partsOf(t, Events{}, night, f)
	if fp.Omitted != "" || len(fp.Objects) != 1 {
		t.Fatalf("omitted=%q objects=%d", fp.Omitted, len(fp.Objects))
	}
	return fp.Objects[0].Value
}

func column(v object, name string) []any { return v["events"].(object)[name].([]any) }

// buiden r1 #4: an advanced block with a zero unit GUID keeps hp/position.
func TestEventAdvancedWithZeroGUID(t *testing.T) {
	night, f := rowsFight("a", false, 1)
	e := f.Events[0]
	e.HP, e.HPMax, e.X, e.Y = model.Some(450), model.Some(900), model.Some(-125), model.Some(201)
	f.Events[0] = e
	v := onePart(t, night, f)
	if v["advanced"] != true || column(v, "unit")[0] != nil || column(v, "hpMax")[0] != int64(900) || column(v, "hp")[0] != int64(450) || column(v, "x")[0] != int64(-125) || column(v, "y")[0] != int64(201) {
		t.Fatalf("advanced=%v unit=%v hp=%v hpMax=%v x=%v y=%v", v["advanced"], column(v, "unit"), column(v, "hp"), column(v, "hpMax"), column(v, "x"), column(v, "y"))
	}
}

// buiden r1 #5: numbers outside +-(2^53-1) are written as null; the edge stays.
func TestEventUnsafeNumbersAreNull(t *testing.T) {
	night, f := rowsFight("b", false, 0)
	p := night.Players[0]
	f.Events = []model.Event{
		{Kind: model.Energize, TimeMs: 1000, Src: p, Dst: p, SpellID: 900200, SpellName: "Practice Surge", Amount: model.Some(math.MaxInt64)},
		{Kind: model.CastSuccess, TimeMs: 1010, Src: p, Dst: p, SpellID: 9007199254740993, SpellName: "Practice Far Cast"},
		{Kind: model.Energize, TimeMs: 1020, Src: p, Dst: p, SpellID: 9007199254740991, SpellName: "Practice Edge", Amount: model.Some(9007199254740991)},
		{Kind: model.Energize, TimeMs: 1030, Src: p, Dst: p, SpellID: 900201, SpellName: "Practice Low", Amount: model.Some(math.MinInt64)},
	}
	v := onePart(t, night, f)
	amount := column(v, "amount")
	if amount[0] != nil || amount[2] != int64(9007199254740991) || amount[3] != nil {
		t.Fatalf("amount %v", amount)
	}
	spells := v["spells"].([]any)
	if spells[1].([]any)[0] != nil || spells[2].([]any)[0] != int64(9007199254740991) {
		t.Fatalf("spells %v", spells)
	}
	canonicalOf(t, v) // the reader gets only safe integers
	// An unsafe creature id in a GUID is a null npcId.
	if got := eventNPC("Creature-0-0-0-0-9007199254740993-0001"); got != nil {
		t.Fatalf("npcId %v", got)
	}
}

// buiden r1 #6 and the matching Fable survivor: hostile is from the first
// source/target sighting, even when its flags are 0.
func TestEventHostileFromFirstSighting(t *testing.T) {
	for _, c := range []struct {
		first, later uint32
		hostile      bool
	}{{0, 0xa48, false}, {0xa48, 0x511, true}, {0x511, 0xa48, false}} {
		night, f := rowsFight("c", false, 0)
		p := night.Players[0]
		mob := model.Actor{ID: "Creature-0-0-0-0-700300-0001", Name: "Practice Shade", Flags: c.first}
		f.Events = append(f.Events, mt.At(1000).Src(p).Dst(mob).Spell(900300, "Practice Tap").Damage(10, -1).Build())
		mob.Flags = c.later
		f.Events = append(f.Events, mt.At(1010).Src(mob).Dst(p).Spell(900301, "Practice Claw").Damage(10, -1).Build())
		v := onePart(t, night, f)
		units := v["units"].([]any)
		if got := units[1].(object)["hostile"]; got != c.hostile {
			t.Fatalf("first %#x later %#x: hostile %v", c.first, c.later, got)
		}
	}
}

// Fable survivors (buiden r1 #9): position 0,0 is null, a boss with an unknown
// length has durationMs null, an unowned Creature- pet is kind pet, the miss
// column indexes missTypes, and the part encoder is BestCompression.
func TestEventSurvivorCases(t *testing.T) {
	night, f := rowsFight("d", true, 2)
	f.DurationMs = model.Opt{}
	p := night.Players[0]
	pet := model.Actor{ID: "Creature-0-0-0-0-700400-0001", Name: "Practice Hound", Flags: 0x1111}
	f.Unowned = []string{pet.ID}
	mob := mt.Creature("Practice Dummy", 50)
	f.Events[0].HP, f.Events[0].X, f.Events[0].Y = model.Some(1), model.Some(0), model.Some(0)
	f.Events[1].HP, f.Events[1].X, f.Events[1].Y = model.Some(1), model.Some(7), model.Some(0)
	f.Events = append(f.Events,
		mt.At(1030).Src(pet).Dst(mob).Spell(900400, "Practice Bite").Damage(5, -1).Build(),
		mt.At(1040).Src(p).Dst(mob).Spell(900401, "Practice Jab").Miss("DODGE").Build(),
		mt.At(1050).Src(p).Dst(mob).Spell(900401, "Practice Jab").Miss("PARRY").Build())
	v := onePart(t, night, f)
	if v["durationMs"] != nil {
		t.Fatalf("boss durationMs %v, want null", v["durationMs"])
	}
	x, y := column(v, "x"), column(v, "y")
	if x[0] != nil || y[0] != nil || x[1] != int64(7) || y[1] != int64(0) {
		t.Fatalf("x %v y %v", x, y)
	}
	kinds := map[any]any{}
	for _, u := range v["units"].([]any) {
		kinds[u.(object)["name"]] = u.(object)["kind"]
	}
	if kinds["Practice Hound"] != "pet" {
		t.Fatalf("unowned creature pet kind %v", kinds["Practice Hound"])
	}
	miss := column(v, "miss")
	if miss[3] != 0 || miss[4] != 1 || len(v["missTypes"].([]any)) != 2 || v["missTypes"].([]any)[1] != "PARRY" {
		t.Fatalf("miss %v types %v", miss, v["missTypes"])
	}
	raw, _ := result.Canonical(v)
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	z.Write(raw)
	z.Close()
	gotRaw, gotGz, err := EventPartSize(v)
	part, _, perr := makePart(document{}, "x", v)
	if err != nil || perr != nil || gotRaw != len(raw) || gotGz != buf.Len() || len(part.Gzip) != gotGz {
		t.Fatalf("EventPartSize %d/%d, independent BestCompression %d/%d, makePart %d", gotRaw, gotGz, len(raw), buf.Len(), len(part.Gzip))
	}
}
