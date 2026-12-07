package upload

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

type roomExtra struct{ kind, data string }

func (x roomExtra) Kind() string { return x.kind }
func (x roomExtra) Write(browse.Night, []model.Fight) ([]browse.ExtraObject, error) {
	return []browse.ExtraObject{{Value: map[string]any{"kind": x.kind, "data": x.data}}}, nil
}

// The browse writer charges each extra against format2Bytes minus the pack's
// totalBytes. This pins that the whole-pack check here measures exactly that
// number: a real writer pack is accepted with the site total set to its
// totalBytes and refused one byte below, so an extra the writer accepted can
// never make the pack fail this check.
func TestBrowsePackTotalIsTheWholePackMeasure(t *testing.T) {
	p := mt.Player("Sample-One")
	boss := mt.Creature("Practice Sentinel", 42)
	f := model.Fight{ID: strings.Repeat("a", 64), Boss: true, Name: boss.Name, EncounterID: 42, GroupSize: 40, StartMs: 10000, EndMs: 20000, DurationMs: model.Some(10000), Success: model.Some(1), Players: []model.Actor{p}}
	f.Events = []model.Event{mt.At(11000).Src(p).Dst(boss).Damage(100, -1).Build()}
	// The pack writer needs the shipped activity timing.
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	in := browse.Input{Config: c.Snapshot(), Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Roster: []model.Actor{p}, Fights: []model.Fight{f}}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
	night, err := result.Encode(in.Result)
	if err != nil {
		t.Fatal(err)
	}
	in.NightFile = night
	var r browse.Registry
	for _, x := range []roomExtra{{"auras", strings.Repeat("ab", 900)}, {"gear", strings.Repeat("cd", 700)}} {
		if err := r.Register(x); err != nil {
			t.Fatal(err)
		}
	}
	pack, err := r.Encode(in)
	if err != nil || len(pack.Manifest.Extras) != 2 {
		t.Fatalf("writer pack: extras=%d err=%v", len(pack.Manifest.Extras), err)
	}
	var header struct {
		NightID string `json:"nightId"`
	}
	if err := json.Unmarshal(night.Bytes, &header); err != nil {
		t.Fatal(err)
	}
	upload := PackInput{NightID: header.NightID, Manifest: pack.ManifestJSON}
	for _, part := range pack.Parts {
		upload.Parts = append(upload.Parts, PackPart{Path: part.Path, Gzip: part.Gzip})
	}
	saved := packLimits.Total
	t.Cleanup(func() { packLimits.Total = saved })
	packLimits.Total = int64(pack.Manifest.TotalBytes)
	if _, err := validatePack(upload); err != nil {
		t.Fatalf("pack at exactly its totalBytes refused: %v", err)
	}
	packLimits.Total--
	if _, err := validatePack(upload); !errors.Is(err, ErrPackLimit) {
		t.Fatalf("pack one byte over the total accepted: %v", err)
	}
}
