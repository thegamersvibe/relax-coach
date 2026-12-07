package browse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestAurasIntervalCapAndSourceUnion(t *testing.T) {
	for _, count := range []int{61, 1000, 1001} {
		n, f := auraFixture()
		for i := 0; i < count; i++ {
			f.Events = append(f.Events, auraEvent(f.StartMs+int64(i*2), model.AuraApplied, n.Players[0], 1), auraEvent(f.StartMs+int64(i*2+1), model.AuraRemoved, n.Players[0], 1))
		}
		d, _ := writeAuraTest(t, Auras{}, n, f)
		a := d.Players[0].Auras[0]
		if a.UptimeMs != int64(count) || a.Applications != count || len(a.Intervals) != 2*min(count, 1000) {
			t.Fatalf("cap %d: %+v", count, a)
		}
	}
	n, f := auraFixture()
	p := n.Players[0]
	f.Events = []model.Event{auraEvent(2000, model.AuraApplied, p, 1), auraEvent(4000, model.AuraApplied, p, 1), auraEvent(6000, model.AuraRemoved, p, 1), auraEvent(8000, model.AuraRemoved, p, 1)}
	f.Events[1].Src = mt.Player("Synthetic Second Caster")
	f.Events[3].Src = f.Events[1].Src
	d, _ := writeAuraTest(t, Auras{}, n, f)
	if a := d.Players[0].Auras[0]; a.UptimeMs != 6000 || a.Applications != 2 || !reflect.DeepEqual(a.Intervals, []int64{1000, 7000}) {
		t.Fatal(a)
	}
}
func TestAurasEnemyTrackedDebuffsAndPetExclusion(t *testing.T) {
	n, f := auraFixture()
	enemy := mt.Creature("Synthetic Sentinel", 1)
	pet := mt.Creature("Synthetic Owned", 2)
	f.Owners = map[string]string{pet.ID: n.Players[0].ID}
	for i := int64(1); i <= 42; i++ {
		e := auraEvent(f.StartMs+i, model.AuraApplied, enemy, i)
		e.AuraType = "DEBUFF"
		f.Events = append(f.Events, e)
	}
	f.Events = append(f.Events, auraEvent(11000, model.AuraApplied, enemy, 100))
	e := auraEvent(11000, model.AuraApplied, pet, 101)
	e.AuraType = "DEBUFF"
	f.Events = append(f.Events, e)
	d, _ := writeAuraTest(t, Auras{}, n, f)
	if len(d.Enemies) != 1 || len(d.Enemies[0].Auras) != 42 {
		t.Fatal(d.Enemies)
	}
	for i, a := range d.Enemies[0].Auras {
		if a.Spell != i || d.Spells[a.Spell][2] != "DEBUFF" {
			t.Fatal(a)
		}
	}
}
func TestAurasDoseRefreshAndEmptySpan(t *testing.T) {
	n, f := auraFixture()
	d, _ := writeAuraTest(t, Auras{}, n, f)
	if d.SpanMs != 0 || len(d.Players[0].Auras) != 0 {
		t.Fatal(d)
	}
	f.Events = []model.Event{auraEvent(2000, model.AuraRefresh, n.Players[0], 1), auraEvent(4000, model.AuraDose, n.Players[0], 1), auraEvent(5000, model.AuraDose, n.Players[0], 1), {TimeMs: 11000, Kind: model.Other}}
	f.Events[1].Amount = model.Some(4)
	f.Events[2].Amount = model.Some(0)
	d, _ = writeAuraTest(t, Auras{}, n, f)
	a := d.Players[0].Auras[0]
	if a.UptimeMs != 4000 || !a.OpenAtStart || a.MaxStacks != 4 || a.Applications != 0 {
		t.Fatal(a)
	}
}
func TestAurasPackLeavesBaseUnchangedAndInputUntouched(t *testing.T) {
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	f.Events = append(f.Events, auraEvent(f.StartMs+1000, model.AuraApplied, p, 1), auraEvent(f.StartMs+12050, model.AuraRemoved, p, 1))
	before, _ := json.Marshal(in)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var r Registry
	if err = r.Register(Auras{}); err != nil {
		t.Fatal(err)
	}
	pack, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(in)
	if !bytes.Equal(before, after) {
		t.Fatal("mutated input")
	}
	if len(pack.Parts) != len(base.Parts)+1 || len(pack.Manifest.Extras) != 1 {
		t.Fatal("extra count")
	}
	for i, p := range base.Parts {
		if !bytes.Equal(p.JSON, pack.Parts[i].JSON) || !bytes.Equal(p.Gzip, pack.Parts[i].Gzip) {
			t.Fatal("base changed", i)
		}
	}
	again, err := r.Encode(in)
	if err != nil || !reflect.DeepEqual(pack, again) {
		t.Fatal("unstable pack", err)
	}
}
func TestAurasMalformedMetadataRefuses(t *testing.T) {
	for name, change := range map[string]func(*model.Fight){
		"duration": func(f *model.Fight) { f.DurationMs = model.Some(-1) },
		"clock":    func(f *model.Fight) { f.Events[0].TimeMs = maxSafe + 1 },
		"spell":    func(f *model.Fight) { f.Events[0].SpellID = 0 },
		"type":     func(f *model.Fight) { f.Events[0].AuraType = "OTHER" },
		"stacks":   func(f *model.Fight) { f.Events[0].Amount = model.Some(-1) },
	} {
		t.Run(name, func(t *testing.T) {
			n, f := auraFixture()
			f.Events = []model.Event{auraEvent(2000, model.AuraApplied, n.Players[0], 1)}
			change(&f)
			if _, err := (Auras{}).Write(n, []model.Fight{f}); err == nil {
				t.Fatal(fmt.Sprint(name, " accepted"))
			}
		})
	}
}
