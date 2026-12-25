package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

// Extend A's exact 40-player/84-fight workload, without changing its base fixture.
// Invented 19-entry gear and 21 opaque talent triples are repeated in every fight.
// Each player changes one item at fight 10 and talents at fight 20.
func TestGearFortyPlayerSizes(t *testing.T) {
	t.Parallel() // reads no mutable package state, env, cwd or shared files
	in := fortyPlayerNight(t)
	for fi := range in.Result.Fights {
		for pi, p := range in.Result.Roster {
			c := model.Combatant{PlayerID: p.ID}
			for slot := 0; slot < 19; slot++ {
				id := int64(810001 + pi*19 + slot)
				if fi >= 10 && slot == pi%19 {
					id += 10000
				}
				c.Gear = append(c.Gear, model.GearSlot{ItemID: id, ItemLevel: int64(51 + slot)})
			}
			for k := 0; k < 21; k++ {
				v := [3]int64{int64(910001 + pi*21 + k), int64(920001 + pi*21 + k), int64(k%5 + 1)}
				if fi >= 20 && k == 0 {
					v[2]++
				}
				c.Talents = append(c.Talents, v)
			}
			in.Result.Fights[fi].Combatants = append(in.Result.Fights[fi].Combatants, c)
		}
	}
	var r Registry
	if err := r.Register(GearExtra{}); err != nil {
		t.Fatal(err)
	}
	pack, err := r.Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(pack.Manifest.Extras) != 1 || pack.Manifest.Extras[0].FightID != nil {
		t.Fatal("not one night-level extra")
	}
	part := pack.Parts[len(pack.Parts)-1]
	rows := obj(t, part.JSON)["players"].([]any)
	if len(rows) != 40 {
		t.Fatalf("players = %d", len(rows))
	}
	changes := 0
	for _, row := range rows {
		changes += len(row.(map[string]any)["changes"].([]any))
	}
	if changes != 80 {
		t.Fatalf("changes = %d, want 80", changes)
	}
	t.Logf("players=%d fights=%d snapshots=%d gear_entries_each=19 talent_triples_each=21 changes=%d extra_objects=1 JSON_bytes=%d gzip_bytes=%d", len(rows), len(in.Result.Fights), len(rows)*len(in.Result.Fights), changes, len(part.JSON), len(part.Gzip))
	if len(part.JSON) > 4*1024*1024 || len(part.Gzip) > 1024*1024 || len(pack.Manifest.Extras) > 3000 || pack.Manifest.TotalBytes > 64*1024*1024 {
		t.Fatal("gear/pack budget exceeded")
	}
	totalJSON, totalGzip := 0, 0
	for _, p := range pack.Parts {
		totalJSON += len(p.JSON)
		totalGzip += len(p.Gzip)
	}
	if totalGzip != pack.Manifest.TotalBytes {
		t.Fatal("manifest total differs from measured gzip bytes")
	}
	t.Logf("whole_pack_objects=%d JSON_bytes=%d gzip_bytes=%d", len(pack.Parts), totalJSON, totalGzip)
	if len(part.JSON) >= 100000 {
		t.Log("FINDING: gear JSON reaches/exceeds brief's under-100-KB estimate")
	}
	if len(part.Gzip) >= 100000 {
		t.Log("FINDING: gear gzip reaches/exceeds brief's under-100-KB estimate")
	}
}
