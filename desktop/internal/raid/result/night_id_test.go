package result

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// independentNightID restates the night identity from the night-file
// contract: the sha256 of the sorted IDs of the complete boss pulls the file
// keeps (a raid keeps only fights with players), newline joined.
func independentNightID(kind model.RunKind, fs []model.Fight) string {
	var ids []string
	for _, f := range fs {
		if f.Boss && !f.Partial && (kind != model.RunRaid || len(f.Players) > 0) {
			ids = append(ids, f.ID)
		}
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	return hex.EncodeToString(sum[:])
}

// NightID is the id Encode writes, so a find-only pass that calls it names the
// same night as the night file and the worker (which encodes through Encode).
func TestNightIDIsTheEncodedNightID(t *testing.T) {
	for name, in := range map[string]Input{"example": example(), "synthetic": syntheticNight(t)} {
		file, err := Encode(in)
		v := decodeFile(t, file, err)
		id, ok := NightID(in.Kind, in.Fights)
		if !ok || id != v["nightId"] {
			t.Fatalf("%s: NightID=%q ok=%v, night file declares %v", name, id, ok, v["nightId"])
		}
		if want := independentNightID(in.Kind, in.Fights); id != want {
			t.Fatalf("%s: NightID=%q, contract id %q", name, id, want)
		}
	}
}

// A raid fight with no players and a partial pull change neither the night
// file nor the id; a night with no kept complete boss pull has no id.
func TestNightIDSkipsWhatTheNightFileDrops(t *testing.T) {
	in := example()
	base, ok := NightID(in.Kind, in.Fights)
	if !ok {
		t.Fatal("example has no night id")
	}
	empty := in.Fights[0]
	empty.ID, empty.Players, empty.StartMs = "outsiders-only", nil, empty.StartMs-1000
	partial := in.Fights[0]
	partial.ID, partial.Partial, partial.StartMs = "partial-pull", true, partial.StartMs+120000
	got, ok := NightID(in.Kind, append(append([]model.Fight(nil), in.Fights...), empty, partial))
	if !ok || got != base {
		t.Fatalf("dropped fights changed the id: %q, want %q", got, base)
	}
	if id, ok := NightID(in.Kind, []model.Fight{empty, partial}); ok || id != "" {
		t.Fatalf("no complete boss pull still named a night: %q", id)
	}
	// Outside a raid a fight without players still counts, as Encode keeps it.
	if id, ok := NightID(model.RunDungeon, []model.Fight{empty}); !ok || id != independentNightID(model.RunDungeon, []model.Fight{empty}) {
		t.Fatalf("dungeon id %q ok=%v", id, ok)
	}
}
