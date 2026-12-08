package browse

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

var updateSchemaPacks = flag.Bool("update-browse-schema-fixtures", false, "regenerate synthetic schema boundary packs")

func randomSchemaInput(t *testing.T, seed int64) Input {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	in := sample(t)
	f := &in.Result.Fights[0]
	f.StartMs = rng.Int63n(1000000000)
	f.DurationMs = model.Some(1 + rng.Int63n(1500000))
	f.EndMs = f.StartMs + f.DurationMs.V
	f.GroupSize = rng.Intn(41)
	f.Players = nil
	f.Events = nil
	for i, n := 0, 1+rng.Intn(5); i < n; i++ {
		f.Players = append(f.Players, mt.Player(fmt.Sprintf("Synthetic-%02d", i)))
	}
	in.Result.Roster = append([]model.Actor(nil), f.Players...)
	boss := mt.Creature("Practice Sentinel", 42)
	for i := 0; i < 80; i++ {
		p := f.Players[rng.Intn(len(f.Players))]
		at := f.StartMs + int64(i)*f.DurationMs.V/80
		e := model.Event{TimeMs: at, Kind: model.Damage, Src: p, Dst: boss, SpellID: int64(rng.Intn(35)), SpellName: "Synthetic ability", Amount: model.Some(rng.Int63n(100000)), Crit: rng.Intn(2) == 0}
		switch rng.Intn(3) {
		case 0:
			e.Overkill = model.Some(-1)
		case 1:
			e.Src, e.Dst = boss, p
			e.InfoUnit = p.ID
			e.HP = model.Some(500)
			e.HPMax = model.Some(1000)
		case 2:
			e.Kind = model.Heal
			e.Dst = p
			e.Overheal = model.Some(rng.Int63n(e.Amount.V + 1))
		}
		f.Events = append(f.Events, e)
	}
	victim := f.Players[0]
	at := f.EndMs + rng.Int63n(60001)
	f.Events = append(f.Events, mt.At(at).Dst(victim).Died(0).Build())
	in.Result.Deaths = []model.Death{{FightID: f.ID, Player: victim, TimeMs: at, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided}}
	activity(&in, rng.Int63n(f.DurationMs.V+1))
	in.AdvancedLogging = rng.Intn(2) == 0
	rebind(t, &in)
	return in
}

func boundarySchemaInput(t *testing.T, name string) Input {
	t.Helper()
	in := sample(t)
	f := &in.Result.Fights[0]
	p, boss := f.Players[0], mt.Creature("Practice Sentinel", 42)
	switch name {
	case "zero":
		f.StartMs, f.EndMs, f.DurationMs, f.GroupSize = -maxSafe, -maxSafe, model.Some(0), 0
		f.Events = []model.Event{{Kind: model.CastSuccess, TimeMs: f.StartMs, OffsetH: -128}}
		activity(&in, 0)
	case "maximum":
		f.StartMs, f.EndMs, f.DurationMs, f.GroupSize, f.EncounterID = 0, maxSafe, model.Some(maxSafe), int(maxSafe), maxSafe
		f.Events = []model.Event{
			{TimeMs: 0, Kind: model.Damage, Src: boss, Dst: p, SpellID: maxSafe, Amount: model.Some(0), Overkill: model.Some(0), InfoUnit: p.ID, HP: model.Some(maxSafe), HPMax: model.Some(maxSafe)},
			{TimeMs: maxSafe, Kind: model.Damage, Src: p, Dst: boss, SpellID: maxSafe, Amount: model.Some(maxSafe)},
			mt.At(maxSafe).Dst(p).Died(0).Build(),
		}
		in.Result.InstanceID = model.Some(maxSafe)
		in.Result.Deaths = []model.Death{{Player: p, FightID: f.ID, TimeMs: maxSafe, Cause: model.CauseUnresolved, Confidence: "low", OwnerKind: model.OwnerUndecided}}
		in.DeathWindowMs = maxSafe
		in.Engine = strings.Repeat("x", 256)
		activity(&in, maxSafe)
	case "relative-start":
		f.StartMs, f.EndMs, f.DurationMs = -maxSafe, -maxSafe, model.Some(0)
		f.Events = []model.Event{{TimeMs: -maxSafe, Kind: model.CastSuccess}}
		later := *f
		later.ID, later.StartMs, later.EndMs = strings.Repeat("b", 64), 0, 0
		later.Events = []model.Event{{TimeMs: 0, Kind: model.CastSuccess}}
		in.Result.Fights = append(in.Result.Fights, later)
	case "overheal":
		f.StartMs, f.EndMs, f.DurationMs = maxSafe-1, maxSafe, model.Some(1)
		f.Events = []model.Event{{TimeMs: maxSafe, OffsetH: 127, Kind: model.Heal, Src: p, Dst: p, Amount: model.Some(0), Overheal: model.Some(maxSafe)}}
	default:
		t.Fatal("unknown boundary", name)
	}
	rebind(t, &in)
	return in
}

func TestSiteSchemaMirror(t *testing.T) {
	checkSiteSchemaSnapshot(t)
	root := os.Getenv("BROWSE_SITE_ROOT")
	if root == "" {
		t.Log("live Zod mirror skipped: BROWSE_SITE_ROOT is unset; checked pinned snapshot instead")
		return
	}
	out, err := exec.Command("node", "testdata/validate-schema.mjs", root, siteMirrorDifferencesFile(t)).CombinedOutput()
	if err != nil {
		t.Fatalf("real schema mirror: %v\n%s", err, out)
	}
	t.Log(string(out))
}

// siteMirrorDifferencesFile writes the field differences the live mirror
// excuses, the same ones the snapshot comparison excuses: siteFieldsBeyondMirror
// (site only) and the validated declarations (app only).
func siteMirrorDifferencesFile(t *testing.T) string {
	t.Helper()
	differences := struct {
		SiteOnly []string `json:"siteOnly"`
		AppOnly  []string `json:"appOnly"`
	}{SiteOnly: slices.Sorted(maps.Keys(siteFieldsBeyondMirror)), AppOnly: slices.Sorted(maps.Keys(siteReal.allowed(t)))}
	raw, err := json.Marshal(differences)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "mirror-differences.json")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRandomizedWriterSiteContract(t *testing.T) {
	for seed := int64(1); seed <= 64; seed++ {
		t.Run(fmt.Sprintf("seed-%d", seed), func(t *testing.T) {
			in := randomSchemaInput(t, seed)
			p, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			again, err := Encode(in)
			if err != nil || !reflect.DeepEqual(p, again) {
				t.Fatal("randomized pack not deterministic", err)
			}
			validateSite(t, p)
		})
	}
}

func TestSchemaPackFixtures(t *testing.T) {
	for _, name := range []string{"zero", "maximum", "relative-start", "overheal", "random-1", "random-2"} {
		t.Run(name, func(t *testing.T) {
			var in Input
			if name == "random-1" {
				in = randomSchemaInput(t, 1)
			} else if name == "random-2" {
				in = randomSchemaInput(t, 2)
			} else {
				in = boundarySchemaInput(t, name)
			}
			p, err := Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join("testdata", "schema-packs", name)
			if *updateSchemaPacks {
				exportPack(t, dir, p)
			}
			fresh := t.TempDir()
			exportPack(t, fresh, p)
			entries, err := os.ReadDir(fresh)
			if err != nil {
				t.Fatal(err)
			}
			committed, err := os.ReadDir(dir)
			if err != nil || len(committed) != len(entries) {
				t.Fatal("fixture file inventory differs", err)
			}
			for _, entry := range entries {
				want, err := os.ReadFile(filepath.Join(dir, entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				got, err := os.ReadFile(filepath.Join(fresh, entry.Name()))
				if err != nil || !bytes.Equal(got, want) {
					t.Fatal("fixture bytes differ", name, entry.Name(), err)
				}
			}
			validateSite(t, p)
		})
	}
}
