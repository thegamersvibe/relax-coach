package raidworker

// Review of #154 at 92662d2 (r6), item 2: the reviewer's probe, verbatim
// apart from gofmt, and the worker's publication of both nights.

import (
	"bytes"
	"context"
	"testing"
	"time"
)

func TestDeltaIndependentPetRaid(t *testing.T) {
	base := tailDeathLog(t, true)
	a := bytes.TrimSuffix(base, zoneExitLine(t, base, "Synthetic Town"))
	b := otherSession(t, 5*time.Minute, true)
	b = bytes.ReplaceAll(b, []byte("700001"), []byte("700002"))
	var raw []byte
	raw = append(raw, a...)
	for _, line := range bytes.SplitAfter(b, []byte{'\n'}) {
		if bytes.Contains(line, []byte("SPELL_")) || bytes.Contains(line, []byte("SWING_")) {
			line = bytes.ReplaceAll(line, []byte("Player-999-FA002ABC"), []byte("Pet-0-0-0-9-800004-00000002"))
			line = bytes.ReplaceAll(line, []byte("SampleB-OtherRealm"), []byte("TestPet"))
			line = bytes.ReplaceAll(line, []byte("0x511"), []byte("0x1111"))
		}
		raw = append(raw, line...)
	}
	alone, e := Analyze(context.Background(), bytes.NewReader(raw[len(a):]), rules(t))
	if e != nil || len(alone) != 1 {
		t.Fatal(len(alone), e)
	}
	t.Logf("B standalone id=%s deaths=%d", alone[0].NightID, qDeaths(t, alone[0].Night.Bytes))
	deltaCheck(t, raw, 2)
}

// Both sessions of TestDeltaIndependentPetRaid publish as they do alone:
// the two nights main before #154 published, each with its death.
func TestIndependentPetRaidPublishesTwoNights(t *testing.T) {
	base := tailDeathLog(t, true)
	a := bytes.TrimSuffix(base, zoneExitLine(t, base, "Synthetic Town"))
	b := otherSession(t, 5*time.Minute, true)
	b = bytes.ReplaceAll(b, []byte("700001"), []byte("700002"))
	raw := append([]byte{}, a...)
	for _, line := range bytes.SplitAfter(b, []byte{'\n'}) {
		if bytes.Contains(line, []byte("SPELL_")) || bytes.Contains(line, []byte("SWING_")) {
			line = bytes.ReplaceAll(line, []byte("Player-999-FA002ABC"), []byte("Pet-0-0-0-9-800004-00000002"))
			line = bytes.ReplaceAll(line, []byte("0x511"), []byte("0x1111"))
		}
		raw = append(raw, line...)
	}
	var alone []string
	for _, s := range [][]byte{a, raw[len(a):]} {
		rr, err := Analyze(context.Background(), bytes.NewReader(s), rules(t))
		if err != nil || len(rr) != 1 {
			t.Fatalf("fixture: runs=%d err=%v", len(rr), err)
		}
		alone = append(alone, rr[0].NightID)
	}
	got := publishNights(t, raw)
	if len(got) != 2 {
		t.Fatalf("nights=%d want 2 (%v)", len(got), alone)
	}
	for i, n := range got {
		if n.id != alone[i] || n.source != 1 || n.draft != 1 || n.trim != nil || n.merged != 1 || n.finis != 1 {
			t.Fatalf("night %d: %+v want %s as read alone with its death published", i, n, alone[i])
		}
	}
}
