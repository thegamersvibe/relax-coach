package result_test

import (
	"bytes"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Scoring 1.10.5 section 12.4: "nightMode": "killsOnly" is written only when
// the mode is on; off, the file has no such field.
func TestNightModeField(t *testing.T) {
	kill := model.Fight{ID: "kill", Boss: true, EncounterID: 42, StartMs: 1000, EndMs: 61000, DurationMs: model.Some(60000), Success: model.Some(1)}
	kill.Players = []model.Actor{{ID: "Player-fixture-member", Name: "InventedMember-Example"}}
	in := result.Input{IncludeNightMode: true, Kind: model.RunRaid, ConfigVersion: "1.10.5", InstanceID: model.Some(99), Fights: []model.Fight{kill}}
	off, err := result.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(off.Bytes, []byte(`"nightMode"`)) {
		t.Fatal("mode off writes no nightMode")
	}
	in.NightMode = "killsOnly"
	on, err := result.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(on.Bytes, []byte(`"nightMode":"killsOnly"`)) {
		t.Fatal("nightMode missing")
	}
	in.NightMode = "bossOnly"
	if _, err := result.Encode(in); err == nil {
		t.Fatal("unknown night mode accepted")
	}
}
