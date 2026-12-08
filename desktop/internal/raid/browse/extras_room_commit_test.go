package browse

import (
	"reflect"
	"testing"
)

// A lane that would fit the format-2 room on its own, but not after the base,
// is refused when it is committed, after its first object fitted. That prefix
// must leave no part and no charge behind: the later lanes get the whole room.
// (A lane larger than the room on its own is refused earlier, while it is
// prepared, and never reaches the commit.)
func TestExtraRoomPrefixDroppedAtCommitFreesItsRoom(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	events, gear := roomExtra("events", 1500), roomExtra("gear", 1500)
	b, e, g := base.Manifest.TotalBytes, laneBytes(t, in, events), laneBytes(t, in, gear)
	prefix := laneBytes(t, in, roomExtra("auras", 1500))
	var auras registeredExtra
	found := false
	for size := 1600; size <= 16000 && !found; size += 100 {
		auras = roomExtra("auras", 1500, size)
		a := laneBytes(t, in, auras)
		found = a > e+g && a <= b+e+g
	}
	if !found || prefix > e+g {
		t.Fatalf("fixture: no auras lane between events+gear %d and base+events+gear %d (prefix %d)", e+g, b+e+g, prefix)
	}
	logs := captureRoomLogs(t)
	room := roomBounds(b + e + g)
	got, err := encode(in, room, auras, events, gear)
	want, wantErr := encode(in, limits, events, gear)
	if wantErr != nil {
		t.Fatal(wantErr)
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("the refused lane's prefix stayed in the pack: kinds=%v total=%d want %d err=%v", keptKinds(got), got.Manifest.TotalBytes, want.Manifest.TotalBytes, err)
	}
	assertRoomPack(t, got, room, "auras")
	if logs.String() != omittedLine("auras") {
		t.Fatalf("log = %q", logs.String())
	}
}
