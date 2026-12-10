package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var updatePipelineGolden = flag.Bool("update-pipeline-golden", false, "rewrite testdata/raid-pipeline-golden.json")

// raidPipelineGoldenNight is the hash record of one run: the night file and
// every byte of both browse packs (manifest and each gzip part).
type raidPipelineGoldenNight struct {
	NightSHA256  string                   `json:"nightSha256"`
	NightBytes   int                      `json:"nightBytes"`
	BrowseError  string                   `json:"browseError"`
	PrepPlayers  int                      `json:"prepPlayers"`
	Packs        []raidPipelineGoldenPack `json:"packs"`
	NoBossNight  bool                     `json:"noBossNight"`
	NightRefused bool                     `json:"nightRefused"`
}
type raidPipelineGoldenPack struct {
	ManifestSHA256 string            `json:"manifestSha256"`
	Parts          map[string]string `json:"parts"` // path -> sha256 of the gzip bytes
}

func raidPipelineSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func raidPipelineGoldenRecord(pages []raidPageModel) []raidPipelineGoldenNight {
	out := []raidPipelineGoldenNight{}
	for _, p := range pages {
		n := raidPipelineGoldenNight{NightSHA256: raidPipelineSHA(p.NightFile.Bytes), NightBytes: len(p.NightFile.Bytes), BrowseError: p.BrowseError, PrepPlayers: p.PrepPlayers, NoBossNight: p.NoBossNight != "", NightRefused: p.NightFileError != "", Packs: []raidPipelineGoldenPack{}}
		for _, pack := range p.BrowsePacks {
			g := raidPipelineGoldenPack{ManifestSHA256: raidPipelineSHA(pack.Manifest), Parts: map[string]string{}}
			for _, part := range pack.Parts {
				g.Parts[part.Path] = raidPipelineSHA(part.Gzip)
			}
			n.Packs = append(n.Packs, g)
		}
		out = append(out, n)
	}
	return out
}

// raidPipelineGoldenVersion is the fixed engine label the golden is recorded
// under; it is not a release version.
const raidPipelineGoldenVersion = "0.0.0-golden"

// TestRaidPipelineGoldenSyntheticNight is the permanent differential test of
// the night/pack builder's move into internal/raid/pipeline: the app's own
// read (embedded rules, release pack extras, packs on) of the deterministic
// synthetic 40-player night must give the night file and pack bytes recorded
// in testdata/raid-pipeline-golden.json, which was generated on main 5803a7b
// before the move. Two variants: no prep save, and a save whose report one
// night member matches. A change here is a behaviour change: regenerate with
// -update-pipeline-golden only with a field-level account of what moved.
//
// The app version reaches every pack manifest as its engine label, so the test
// pins Version: a release bump must not move the golden.
func TestRaidPipelineGoldenSyntheticNight(t *testing.T) {
	defer func(v string) { Version = v }(Version)
	Version = raidPipelineGoldenVersion
	path, _ := syntheticNightFile(t, 6<<20, 60, 0)
	raw := readFile(t, path)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC).Unix() // inside the night's UTC window
	got := map[string][]raidPipelineGoldenNight{}
	for _, v := range []struct {
		name string
		save []byte
	}{{"noPrep", nil}, {"prep", raidPrepStore([]int64{stamp}, []string{"Synthetic11-Example"})}} {
		pages, err := readRaidPagesSelected(bytes.NewReader(raw), v.save, c, "", -1, true)
		if err != nil {
			t.Fatalf("%s: %v", v.name, err)
		}
		got[v.name] = raidPipelineGoldenRecord(pages)
	}
	// Guard the input: a night without packs or a matched report proves nothing.
	for name, nights := range got {
		if len(nights) != 1 || nights[0].NightBytes == 0 || len(nights[0].Packs) != 2 || nights[0].BrowseError != "" {
			t.Fatalf("%s: synthetic night did not build a night file and two packs: %+v", name, nights)
		}
	}
	if got["prep"][0].PrepPlayers != 1 || got["noPrep"][0].PrepPlayers != 0 {
		t.Fatalf("prep variants matched %d and %d players, want 1 and 0", got["prep"][0].PrepPlayers, got["noPrep"][0].PrepPlayers)
	}
	encoded, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	encoded = append(encoded, '\n')
	golden := filepath.Join("testdata", "raid-pipeline-golden.json")
	if *updatePipelineGolden {
		if err := os.WriteFile(golden, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(encoded, want) {
		var w map[string][]raidPipelineGoldenNight
		_ = json.Unmarshal(want, &w)
		for name := range got {
			if len(w[name]) != len(got[name]) {
				t.Errorf("%s: %d runs, golden has %d", name, len(got[name]), len(w[name]))
				continue
			}
			for i, n := range got[name] {
				g := w[name][i]
				if n.NightSHA256 != g.NightSHA256 {
					t.Errorf("%s run %d: night file differs from the golden (%d bytes, golden %d)", name, i, n.NightBytes, g.NightBytes)
				}
				for k := range n.Packs {
					if k >= len(g.Packs) || n.Packs[k].ManifestSHA256 != g.Packs[k].ManifestSHA256 {
						t.Errorf("%s run %d: pack %d manifest differs from the golden", name, i, k)
						continue
					}
					for path, sum := range n.Packs[k].Parts {
						if g.Packs[k].Parts[path] != sum {
							t.Errorf("%s run %d: pack %d part %s differs from the golden", name, i, k, path)
						}
					}
				}
			}
		}
		t.Fatal("night/pack bytes differ from testdata/raid-pipeline-golden.json")
	}
}
