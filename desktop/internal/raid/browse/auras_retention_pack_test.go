package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// retentionPackInput is the sample night with the member's pull snapshot
// listing the ticked flask, the unticked list row and n catalogue ids, and
// three worn items for the gear extra.
func retentionPackInput(t *testing.T, n int) Input {
	t.Helper()
	in := sample(t)
	f := &in.Result.Fights[0]
	p := f.Players[0]
	info := &model.Combatant{PlayerID: p.ID, Auras: []model.Aura{{CasterID: p.ID, SpellID: 9001, Stacks: 1}, {CasterID: p.ID, SpellID: 9003, Stacks: 1}}}
	for k := range n {
		info.Auras = append(info.Auras, model.Aura{CasterID: p.ID, SpellID: int64(retentionFirstID + k), Stacks: 1})
	}
	c := model.Combatant{PlayerID: p.ID}
	for slot := range 3 {
		c.Gear = append(c.Gear, model.GearSlot{ItemID: int64(1000 + slot), ItemLevel: 60})
	}
	info.Gear = c.Gear
	f.Combatants = append(f.Combatants, c)
	f.Events = append([]model.Event{{TimeMs: f.StartMs, Kind: model.CombatantInfo, Info: info}}, f.Events...)
	rebind(t, &in)
	return in
}

func retentionDigests(p Pack, kind string) []ExtraDigest {
	out := []ExtraDigest{}
	for _, x := range p.Manifest.Extras {
		if x.Kind == kind {
			out = append(out, x)
		}
	}
	return out
}

// TestRetentionExistingGearPartSurvives is the reviewer's exact-fit case with
// the real auras and gear writers: at the format-2 room 1.9.5 fills exactly
// with [auras gear], the head's larger auras part (its snapshot-only rows)
// must not push the gear extra out. The head then writes 1.9.5's pack.
func TestRetentionExistingGearPartSurvives(t *testing.T) {
	in := retentionPackInput(t, 40)
	head, base := retentionWriters(t, 40)
	gear := registeredExtra{"gear", GearExtra{}}
	want, err := encode(in, limits, registeredExtra{"auras", base}, gear)
	if err != nil || !reflect.DeepEqual(keptKinds(want), []string{"auras", "gear"}) {
		t.Fatalf("fixture: 1.9.5 kept %v, %v", keptKinds(want), err)
	}
	roomy, err := encode(in, limits, registeredExtra{"auras", head}, gear)
	if err != nil || !reflect.DeepEqual(keptKinds(roomy), []string{"auras", "gear"}) || roomy.Manifest.TotalBytes <= want.Manifest.TotalBytes {
		t.Fatalf("fixture: with room the head kept %v in %d bytes (1.9.5 %d), %v", keptKinds(roomy), roomy.Manifest.TotalBytes, want.Manifest.TotalBytes, err)
	}
	room := roomBounds(want.Manifest.TotalBytes)
	logs := captureRoomLogs(t)
	got, err := encode(in, room, registeredExtra{"auras", head}, gear)
	t.Logf("1.9.5 pack %d bytes kept %v; head needs %d with room; at %d bytes the head kept %v", want.Manifest.TotalBytes, keptKinds(want), roomy.Manifest.TotalBytes, room.Format2Bytes, keptKinds(got))
	if err != nil || !reflect.DeepEqual(keptKinds(got), []string{"auras", "gear"}) {
		t.Fatalf("at the 1.9.5 exact-fit room the head kept %v (log %q), %v; want [auras gear]", keptKinds(got), logs.String(), err)
	}
	if !reflect.DeepEqual(retentionDigests(got, "gear"), retentionDigests(want, "gear")) {
		t.Fatal("the gear part differs from 1.9.5's")
	}
	if !reflect.DeepEqual(got, want) || logs.Len() != 0 {
		t.Fatalf("the tight pack is not 1.9.5's pack (log %q)", logs.String())
	}
}

// TestRetentionCommittedExtrasAtEveryRoom: around each boundary (1.9.5's
// exact fit, the head's own fit, the auras part alone) the head commits every
// extra 1.9.5 commits, each non-auras part byte-identical.
func TestRetentionCommittedExtrasAtEveryRoom(t *testing.T) {
	in := retentionPackInput(t, 40)
	head, base := retentionWriters(t, 40)
	gear := registeredExtra{"gear", GearExtra{}}
	bare, err := encode(in, limits)
	if err != nil {
		t.Fatal(err)
	}
	full, err := encode(in, limits, registeredExtra{"auras", base}, gear)
	if err != nil {
		t.Fatal(err)
	}
	wide, err := encode(in, limits, registeredExtra{"auras", head}, gear)
	if err != nil {
		t.Fatal(err)
	}
	aurasOnly, err := encode(in, limits, registeredExtra{"auras", base})
	if err != nil {
		t.Fatal(err)
	}
	rooms := map[int]bool{}
	for _, edge := range []int{bare.Manifest.TotalBytes, aurasOnly.Manifest.TotalBytes, full.Manifest.TotalBytes, wide.Manifest.TotalBytes} {
		for d := -2; d <= 2; d++ {
			rooms[edge+d] = true
		}
	}
	for total := range rooms {
		room := roomBounds(total)
		_ = captureRoomLogs(t)
		want, wantErr := encode(in, room, registeredExtra{"auras", base}, gear)
		got, err := encode(in, room, registeredExtra{"auras", head}, gear)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("room %d: err %v, 1.9.5 %v", total, err, wantErr)
		}
		if wantErr != nil {
			continue
		}
		kept := map[string]bool{}
		for _, k := range keptKinds(got) {
			kept[k] = true
		}
		for _, k := range keptKinds(want) {
			if !kept[k] {
				t.Errorf("room %d: 1.9.5 kept %v, the head %v", total, keptKinds(want), keptKinds(got))
			}
		}
		if kept["gear"] && len(retentionDigests(want, "gear")) > 0 && !reflect.DeepEqual(retentionDigests(got, "gear"), retentionDigests(want, "gear")) {
			t.Errorf("room %d: gear part differs from 1.9.5's", total)
		}
	}
}

// leanLane is an extra of kind whose one object's full form carries n bytes
// of noise and whose Lean form carries none.
func leanLane(kind string, n int, lean map[string]any) registeredExtra {
	return registeredExtra{kind, extension(kind, ExtraObject{Value: object{"kind": kind, "data": roomNoise(7, n)}, Lean: lean})}
}

// A full form over a per-part limit the lean form keeps is never committed:
// the lane commits its lean form, as the earlier version did. A Lean value of
// another kind is a contract refusal like a wrong Value kind.
func TestRetentionLeanFormRules(t *testing.T) {
	in := sample(t)
	base, err := encode(in, limits)
	if err != nil {
		t.Fatal(err)
	}
	largest := 0
	for _, p := range base.Parts {
		largest = max(largest, len(p.Gzip), len(p.JSON))
	}
	lean := object{"kind": "auras", "data": "lean"}
	leanPart, _, err := makePart(document{}, "", lean)
	if err != nil {
		t.Fatal(err)
	}
	bounds := limits
	bounds.SliceBytes = max(largest, len(leanPart.Gzip)) + 64
	x := leanLane("auras", 4*bounds.SliceBytes, lean)
	want, err := encode(in, bounds, registeredExtra{"auras", extension("auras", ExtraObject{Value: lean})})
	if err != nil || !reflect.DeepEqual(keptKinds(want), []string{"auras"}) {
		t.Fatalf("fixture: lean alone kept %v, %v", keptKinds(want), err)
	}
	logs := captureRoomLogs(t)
	got, err := encode(in, bounds, x)
	if err != nil || !reflect.DeepEqual(got, want) || logs.Len() != 0 {
		t.Fatalf("a full form over the part limit: kept %v, equal to the lean pack %v, log %q, %v", keptKinds(got), reflect.DeepEqual(got, want), logs.String(), err)
	}
	wrong := leanLane("auras", 10, object{"kind": "gear"})
	got, err = encode(in, limits, wrong)
	if err != nil || len(got.Manifest.Extras) != 0 || logs.String() != omittedLine("auras") {
		t.Fatalf("a Lean value of another kind: kept %v, log %q, %v", keptKinds(got), logs.String(), err)
	}
}
