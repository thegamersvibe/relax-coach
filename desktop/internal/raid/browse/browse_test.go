package browse

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

func sample(t *testing.T) Input {
	t.Helper()
	p := mt.Player("Sample-One")
	boss := mt.Creature("Practice Sentinel", 42)
	f := model.Fight{ID: strings.Repeat("a", 64), Boss: true, Name: boss.Name, EncounterID: 42, GroupSize: 40, StartMs: 10000, EndMs: 20000, DurationMs: model.Some(10000), Success: model.Some(1), Players: []model.Actor{p}}
	f.Events = []model.Event{mt.At(11000).Src(p).Dst(boss).Damage(100, -1).Build()}
	in := Input{Config: activityConfig(t), Result: result.Input{Kind: model.RunRaid, ConfigVersion: "synthetic", InstanceName: "Practice Hall", InstanceID: model.Some(99), Roster: []model.Actor{p}, Fights: []model.Fight{f}}, Engine: "test-engine", AdvancedLogging: true, DeathWindowMs: 10000}
	rebind(t, &in)
	return in
}
func rebind(t *testing.T, in *Input) {
	t.Helper()
	file, err := result.Encode(in.Result)
	if err != nil {
		t.Fatal(err)
	}
	in.NightFile = file
}
func obj(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}
func TestPackBoundToNightAndDeterministic(t *testing.T) {
	in := sample(t)
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Parts) != 2 || p.Manifest.FormatVersion != 2 {
		t.Fatalf("shape %+v", p.Manifest)
	}
	n := obj(t, in.NightFile.Bytes)
	b := obj(t, p.Parts[0].JSON)
	f := obj(t, p.Parts[1].JSON)
	if b["nightId"] != n["nightId"] || p.Manifest.Revision != n["contentHash"] || f["fightId"] != in.Result.Fights[0].ID {
		t.Fatal("night binding lost")
	}
	if b["fights"].([]any)[0].(map[string]any)["damage"] != float64(100) {
		t.Fatal("no event totals")
	}
	again, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p.ManifestJSON, again.ManifestJSON) {
		t.Fatal("manifest nondeterminism")
	}
	total := 0
	for i, part := range p.Parts {
		if part.Number != i || !bytes.Equal(part.JSON, again.Parts[i].JSON) || !bytes.Equal(part.Gzip, again.Parts[i].Gzip) {
			t.Fatal("part nondeterminism")
		}
		r, err := gzip.NewReader(bytes.NewReader(part.Gzip))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(r)
		r.Close()
		if err != nil || !bytes.Equal(raw, part.JSON) {
			t.Fatal("gzip mismatch")
		}
		sum := sha256.Sum256(part.Gzip)
		digest := p.Manifest.Browse
		if i > 0 {
			digest = p.Manifest.Fights[i-1].Digest
		}
		if digest.SHA256 != hex.EncodeToString(sum[:]) || digest.Bytes != len(part.Gzip) {
			t.Fatal("digest mismatch")
		}
		total += len(part.Gzip)
	}
	if total != p.Manifest.TotalBytes {
		t.Fatal("manifest byte sum")
	}
}
