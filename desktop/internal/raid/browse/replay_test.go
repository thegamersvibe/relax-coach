package browse

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestReplayPackMatchesRetainedWriter(t *testing.T) {
	in := goldenInput(t)
	want, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	fights := map[string]model.Fight{}
	for _, f := range in.Result.Fights {
		fights[f.ID] = f
	}
	in.Result.Fights = append([]model.Fight(nil), in.Result.Fights...)
	for i := range in.Result.Fights {
		in.Result.Fights[i].Events = in.Result.Fights[i].Events[:1]
	}
	calls := 0
	in.LoadFight = func(id string) (model.Fight, error) { calls++; return fights[id], nil }
	got, err := Encode(in)
	if err != nil || !reflect.DeepEqual(got, want) || calls != len(fights) {
		t.Fatalf("replay differs: calls=%d err=%v", calls, err)
	}
	in.LoadFight = func(string) (model.Fight, error) { return model.Fight{}, errors.New("unavailable") }
	if p, err := Encode(in); err == nil || len(p.Parts) != 0 {
		t.Fatal("replay failure published partial bytes")
	}
	in.LoadFight = func(string) (model.Fight, error) { return model.Fight{ID: "wrong"}, nil }
	if p, err := Encode(in); err == nil || len(p.Parts) != 0 {
		t.Fatal("wrong replay identity accepted")
	}
}

func TestLegacyPackIsRealFormatOne(t *testing.T) {
	in := goldenInput(t)
	in.FormatVersion = 1
	p, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Manifest.FormatVersion != 1 || bytes.Contains(p.ManifestJSON, []byte(`"extras"`)) {
		t.Fatal("not a strict legacy manifest")
	}
	for _, part := range p.Parts {
		if !bytes.Contains(part.JSON, []byte(`"formatVersion":1`)) || bytes.Contains(part.JSON, []byte(`"spanMs"`)) {
			t.Fatal("not a strict legacy slice")
		}
	}
	if root := os.Getenv("BROWSE_LEGACY_SITE_ROOT"); root != "" {
		dir := t.TempDir()
		exportPack(t, dir, p)
		out, err := exec.Command("node", "testdata/validate-site.mjs", root, dir).CombinedOutput()
		if err != nil {
			t.Fatalf("legacy site reader: %v\n%s", err, out)
		}
		t.Log(string(out))
	}
}
