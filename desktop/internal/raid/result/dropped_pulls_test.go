package result

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.8.0 (E4): dropped boss wipes are evidence, never hidden. The
// night file carries them as the optional root droppedPulls only behind the
// reader gate (off until both strict site readers accept the key), so with
// the gate off a night stays byte-identical.

func droppedFor(in Input) []model.DroppedPull {
	f := in.Fights[1] // the synthetic wipe
	return []model.DroppedPull{{FightID: f.ID, EncounterID: f.EncounterID, StartMs: f.StartMs, DurationMs: f.DurationMs, Observed: 1, Present: 4}}
}

func TestDroppedPullsGateOffIsByteIdentical(t *testing.T) {
	if DroppedPullsReaderReady {
		t.Fatal("droppedPulls must stay gated until the site readers accept it")
	}
	in := syntheticNight(t)
	old, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	in.Dropped = droppedFor(in)
	again, err := Encode(in)
	if err != nil || !bytes.Equal(old.Bytes, again.Bytes) || bytes.Contains(again.Bytes, []byte(`"droppedPulls"`)) {
		t.Fatal("gate-off night changed by dropped pulls", err)
	}
}

func TestDroppedPullsGateOnAddsOnlyTheRootList(t *testing.T) {
	in := syntheticNight(t)
	old, err := Encode(in)
	base := decodeFile(t, old, err)
	in.Dropped = droppedFor(in)
	in.IncludeDroppedPulls = true
	on, err := Encode(in)
	got := decodeFile(t, on, err)
	f := in.Fights[1]
	want := []any{map[string]any{"fightId": f.ID, "encounterId": float64(f.EncounterID), "durationMs": float64(f.DurationMs.V), "observed": float64(1), "present": float64(4)}}
	if !reflect.DeepEqual(got["droppedPulls"], want) {
		t.Fatalf("droppedPulls %#v, want %#v", got["droppedPulls"], want)
	}
	delete(got, "droppedPulls")
	delete(got, "contentHash")
	delete(base, "contentHash")
	if !reflect.DeepEqual(base, got) {
		t.Fatal("gate on changed more than droppedPulls")
	}
	// Gate on with nothing dropped writes nothing.
	in.Dropped = nil
	none, err := Encode(in)
	if err != nil || !bytes.Equal(old.Bytes, none.Bytes) {
		t.Fatal("empty droppedPulls written", err)
	}
}

func TestDroppedPullMustNameAKeptBossWipe(t *testing.T) {
	in := syntheticNight(t)
	in.IncludeDroppedPulls = true
	in.Dropped = droppedFor(in)
	in.Dropped[0].FightID = in.Fights[0].ID // the kill
	if _, err := Encode(in); err == nil {
		t.Fatal("a dropped kill was accepted")
	}
	in.Dropped = droppedFor(in)
	in.Dropped[0].FightID = "missing"
	if _, err := Encode(in); err == nil {
		t.Fatal("a dropped pull outside the night was accepted")
	}
}
