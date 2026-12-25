package score_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// config(t) and foreverConfig(t) parse the rules once per test binary. These
// tests pin what that cache must keep: every call equals a fresh load, and two
// calls never share a map, slice backing array or pointer, so one test's edits
// cannot reach another test's config.

func freshShippedRules(t *testing.T) cfg.Config {
	t.Helper()
	c, err := cfg.Load("../../../../rules/raid")
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

func freshForeverRules(t *testing.T) cfg.Config {
	t.Helper()
	files := fstest.MapFS{}
	names, err := filepath.Glob("../../../../rules/raid/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(name)] = &fstest.MapFile{Data: b}
	}
	b, err := os.ReadFile("../cfg/testdata/baseline-forever-synthetic.json")
	if err != nil {
		t.Fatal(err)
	}
	files["baseline-forever.json"] = &fstest.MapFile{Data: b}
	c, err := cfg.LoadFS(files)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

func freshHostedRules(t *testing.T) cfg.Config {
	t.Helper()
	raw, err := os.ReadFile("../cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadHostedFS(os.DirFS(rulesDir), raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.Snapshot()
}

// Rules that differ in one value are two loads, with or without a hosted
// document, and the same rules are one.
func TestLoadRulesKeysOnContent(t *testing.T) {
	t.Parallel()
	files := shippedRulesFS(t)
	get := func(hosted []byte) *cfg.Config {
		t.Helper()
		c, err := loadRules(t, files, hosted)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first := get(nil)
	if get(nil) != first {
		t.Fatal("the same rules were loaded twice")
	}
	raw, err := os.ReadFile("../cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	if c := get(raw); c == first || !c.RulesSource().Hosted || first.RulesSource().Hosted {
		t.Fatal("the hosted document is not part of the key")
	}
	old := files["scoring.json"].Data
	edited := bytes.Replace(old, []byte(`"tail_ms": 2500`), []byte(`"tail_ms": 2501`), 1)
	if bytes.Equal(old, edited) {
		t.Fatal("missing test anchor")
	}
	files["scoring.json"] = &fstest.MapFile{Data: edited}
	if c := get(nil); c.Scoring.Fights.TailMs != 2501 || first.Scoring.Fights.TailMs != 2500 {
		t.Fatal("an edited file returned the unedited rules")
	}
	files["eras"] = &fstest.MapFile{Mode: fs.ModeDir | 0755}
	if _, err := loadRules(t, files, nil); err == nil {
		t.Fatal("an empty eras folder returned the rules loaded without it")
	}
}

// sharedMemory returns the path of the first map, non-empty slice backing
// array or pointer that a and b have in common, or "" when they share nothing.
func sharedMemory(a, b reflect.Value, path string) string {
	switch a.Kind() {
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return ""
		}
		if a.Pointer() == b.Pointer() && a.Type().Elem().Size() > 0 {
			return path
		}
		return sharedMemory(a.Elem(), b.Elem(), path)
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return ""
		}
		return sharedMemory(a.Elem(), b.Elem(), path)
	case reflect.Map:
		if a.IsNil() || b.IsNil() {
			return ""
		}
		if a.Pointer() == b.Pointer() {
			return path
		}
		for _, k := range a.MapKeys() {
			bv := b.MapIndex(k)
			if !bv.IsValid() {
				continue
			}
			if p := sharedMemory(a.MapIndex(k), bv, path+"["+k.String()+"]"); p != "" {
				return p
			}
		}
	case reflect.Slice:
		if a.Cap() == 0 || b.Cap() == 0 {
			return ""
		}
		if a.Pointer() == b.Pointer() && a.Type().Elem().Size() > 0 {
			return path
		}
		for i := 0; i < min(a.Len(), b.Len()); i++ {
			if p := sharedMemory(a.Index(i), b.Index(i), path+"[]"); p != "" {
				return p
			}
		}
	case reflect.Array:
		for i := 0; i < a.Len(); i++ {
			if p := sharedMemory(a.Index(i), b.Index(i), path+"[]"); p != "" {
				return p
			}
		}
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			if p := sharedMemory(a.Field(i), b.Field(i), path+"."+a.Type().Field(i).Name); p != "" {
				return p
			}
		}
	}
	return ""
}

func TestCachedConfigsMatchFreshLoadAndShareNothing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		cached func(*testing.T) cfg.Config
		fresh  func(*testing.T) cfg.Config
	}{
		{"config", config, freshShippedRules},
		{"foreverConfig", foreverConfig, freshForeverRules},
		{"hostedConfig", func(t *testing.T) cfg.Config { return hostedConfig(t, os.DirFS(rulesDir), "") }, freshHostedRules},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := tc.cached(t), tc.cached(t)
			if !reflect.DeepEqual(a, tc.fresh(t)) {
				t.Fatal("cached config differs from a fresh load")
			}
			if p := sharedMemory(reflect.ValueOf(&a).Elem(), reflect.ValueOf(&b).Elem(), "Config"); p != "" {
				t.Fatalf("two cached configs share %s", p)
			}
		})
	}
	if c := foreverConfig(t); c.Forever == nil || len(c.Forever.Cells) == 0 {
		t.Fatal("forever config must carry baseline cells, or the share check misses them")
	}
}

func TestCachedConfigEditsStayLocal(t *testing.T) {
	t.Parallel()
	a := config(t)
	a.Scoring.MeasureWeights["output"]["boss_damage"] = 101
	a.Scoring.CoreParts["dps"][0] = "edited"
	a.Specs.Profiles[0].Roles = append(a.Specs.Profiles[0].Roles[:0], "edited")
	*a.Scoring.RoundingStep = -1
	if !reflect.DeepEqual(config(t), freshShippedRules(t)) {
		t.Fatal("an edit leaked into the next config(t)")
	}
	f := foreverConfig(t)
	f.Forever.Cells[0].Median = -1
	if f.Forever.Cells[0].Profile != nil {
		*f.Forever.Cells[0].Profile = "edited"
	}
	f.Scoring.CountPenalties["missing_prep_item"] = -1
	if !reflect.DeepEqual(foreverConfig(t), freshForeverRules(t)) {
		t.Fatal("an edit leaked into the next foreverConfig(t)")
	}
}
