package browse

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestPositionsFortyPlayerSizes(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	in := fortyPlayerNight(t)
	empty, err := (Positions{}).Write(Night{Players: in.Result.Roster}, in.Result.Fights)
	if err != nil || len(empty) != 0 {
		t.Fatal("the unchanged A fixture carries no coordinates", err)
	}
	t.Log("unchanged A fixture: objects=0 JSON=0 gzip=0 (no positions)")
	// Preserve A's 40-player/24-boss/60-pull night and overlay 60 explicitly
	// synthetic tracks per fight, one event per second. Seeded random walks are
	// a shape/compression probe, not an estimate measured on a real raid log.
	for fi := range in.Result.Fights {
		f := &in.Result.Fights[fi]
		actors := append([]model.Actor{}, f.Players...)
		for j := 0; j < 20; j++ {
			actors = append(actors, mt.Creature(fmt.Sprintf("Practice Position Foe %02d", j), int64(j+1)))
		}
		if f.Boss {
			f.BossUnits = []string{actors[40].ID}
		}
		seed := uint64(fi + 1)
		for _, a := range actors {
			x, y := int64(10000), int64(-5000)
			for step := int64(0); step < (f.EndMs-f.StartMs)/1000; step++ {
				seed = seed*1664525 + 1013904223
				x += int64((seed>>16)%401) - 200
				seed = seed*1664525 + 1013904223
				y += int64((seed>>16)%401) - 200
				f.Events = append(f.Events, positionEvent(f.StartMs+step*1000+500, a, a, a.ID, x, y))
			}
		}
	}
	rebind(t, &in)
	var r Registry
	if err := r.Register(Positions{}); err != nil {
		t.Fatal(err)
	}
	pack, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	count, total, compressed, largest, largestGzip, overJSON, overGzip := 0, 0, 0, 0, 0, 0, 0
	for _, part := range pack.Parts[1+len(pack.Manifest.Fights):] {
		count++
		total += len(part.JSON)
		compressed += len(part.Gzip)
		largest = max(largest, len(part.JSON))
		largestGzip = max(largestGzip, len(part.Gzip))
		if len(part.JSON) > 150000 {
			overJSON++
		}
		if len(part.Gzip) > 40000 {
			overGzip++
		}
		if len(part.JSON) > limits.ExtraJSONBytes || len(part.Gzip) > limits.SliceBytes {
			t.Fatal("wire cap exceeded")
		}
	}
	if count != 84 || pack.Manifest.FormatVersion != 2 {
		t.Fatal("missing synthetic extra")
	}
	t.Logf("populated A fixture: players=40 tracks_per_fight=60 fights=%d total_JSON=%d total_gzip=%d largest_JSON=%d largest_gzip=%d slices_above_150KB_JSON=%d slices_above_40KB_gzip=%d", count, total, compressed, largest, largestGzip, overJSON, overGzip)
	if output := os.Getenv("POSITIONS_PACK_OUT"); output != "" {
		exportPack(t, output, pack)
	}
}

func positionsSmallFixture() (Night, model.Fight) {
	p, q, foe := mt.Player("Synthetic Scout"), mt.Player("Synthetic Medic"), mt.Creature("Practice Guardian", 1)
	f := model.Fight{ID: "start:1", EndMs: 8000, Players: []model.Actor{p, q}, BossUnits: []string{foe.ID}, Events: []model.Event{
		positionEvent(100, foe, p, p.ID, 10025, -2075),
		positionEvent(900, foe, p, p.ID, 10100, -2100),
		positionEvent(500, foe, p, foe.ID, 11025, -2075),
		positionEvent(2100, q, p, q.ID, 9950, -2000),
		mt.At(6901).Dst(p).Died(0).Build(),
		{TimeMs: 8000, Kind: model.Other}, // retained span, not just EndMs
	}}
	return Night{Players: f.Players}, f
}
func TestPositionsGoldenAndConcurrentReadOnlyWriter(t *testing.T) {
	night, f := positionsSmallFixture()
	_, actual := readPositions(t, night, f)
	path := filepath.Join("testdata", "positions-small.json")
	if os.Getenv("UPDATE_POSITIONS_GOLDEN") == "1" {
		if err := os.WriteFile(path, actual, 0600); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, golden) {
		t.Fatal("positions golden drift")
	}
	if output := os.Getenv("POSITIONS_FIXTURE_OUT"); output != "" {
		if err := os.WriteFile(output, actual, 0600); err != nil {
			t.Fatal(err)
		}
	}
	before := append([]model.Event(nil), f.Events...)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, b := readPositions(t, night, f)
			if !bytes.Equal(b, actual) {
				t.Error("concurrent drift")
			}
		}()
	}
	wg.Wait()
	for i, e := range f.Events {
		if e.TimeMs != before[i].TimeMs || e.X != before[i].X || e.InfoUnit != before[i].InfoUnit {
			t.Fatal("mutated events")
		}
	}
}

func TestPositionsRegistryKeepsBaseBytesWithoutCoordinates(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	in := fortyPlayerNight(t)
	var r Registry
	if err := r.Register(Positions{}); err != nil {
		t.Fatal(err)
	}
	with, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	without, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if with.Manifest.FormatVersion != 2 || len(with.Manifest.Extras) != 0 || len(with.Parts) != len(without.Parts) {
		t.Fatal("empty extra changed base manifest")
	}
	for i, p := range with.Parts {
		if !bytes.Equal(p.JSON, without.Parts[i].JSON) || !bytes.Equal(p.Gzip, without.Parts[i].Gzip) {
			t.Fatal("base bytes changed")
		}
	}
}
