package browse

import (
	"bytes"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Optional summary fightTimeMs (death-line fight time), behind the
// IncludeFightTime reader gate. Invented names only.

func fightTimePack(t *testing.T, in Input, version int, enabled bool) Pack {
	t.Helper()
	in.FormatVersion = version
	in.IncludeFightTime = enabled
	if version == 1 {
		// Format 1 refuses tail deaths; drop the kill fixture's tail death.
		in.Result.Deaths = nil
		in.Result.Fights = append([]model.Fight(nil), in.Result.Fights...)
		for i, f := range in.Result.Fights {
			if n := len(f.Events); n > 0 && f.Events[n-1].IsDeath() && f.Events[n-1].TimeMs == 21500 {
				in.Result.Fights[i].Events = f.Events[:n-1]
			}
		}
	}
	rebind(t, &in)
	pack, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	return pack
}

func summaries(t *testing.T, pack Pack) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, s := range obj(t, pack.Parts[0].JSON)["fights"].([]any) {
		out = append(out, s.(map[string]any))
	}
	return out
}

// fightTimeWithinSpan: whenever a summary carries fightTimeMs, it is at most
// that fight's spanMs (the death line is a retained event). The site reader
// refuses a summary that breaks this, so a writer bug must fail here first.
func fightTimeWithinSpan(t *testing.T, name string, ss []map[string]any) {
	t.Helper()
	for i, s := range ss {
		v, ok := s["fightTimeMs"]
		if !ok {
			continue
		}
		ft, ftOK := v.(float64)
		span, spanOK := s["spanMs"].(float64)
		if !ftOK || !spanOK || ft > span {
			t.Fatalf("%s: fight %d fightTimeMs %v exceeds spanMs %v (or either is not a number)", name, i, v, s["spanMs"])
		}
	}
}

// withTrash adds a trash pull after the kill: a creature dies inside it, but a
// pull has no encounter, outcome or boss units, so it has no death line.
func withTrash(in Input) Input {
	p := in.Result.Roster[0]
	imp := mt.Creature("Practice Imp", 45)
	trash := model.Fight{ID: in.Result.Fights[0].ID + ":1", Name: imp.Name, StartMs: 30000, EndMs: 34000, Players: []model.Actor{p}}
	trash.Events = []model.Event{
		mt.At(30500).Src(p).Dst(imp).Damage(40, -1).Build(),
		mt.At(31000).Dst(imp).Died(0).Build(),
		mt.At(33000).Src(p).Dst(p).Heal(12, 0).Build(),
	}
	in.Result.Fights = append(append([]model.Fight(nil), in.Result.Fights...), trash)
	return in
}

// A kill carries fightTimeMs = start -> boss death line, whether the boss dies
// 2 s before ENCOUNTER_END (18,000) or 30 ms after it (20,030). durationMs stays
// the encounter's 10,000 (the site binds packs to nights by it); the slice and
// format 1 never carry the field.
func TestFightTimeOnKill(t *testing.T) {
	for _, death := range []int64{18000, 20030} {
		in, _ := killInput(t, death, 1)
		pack := fightTimePack(t, in, 2, true)
		s := summaries(t, pack)[0]
		fightTimeWithinSpan(t, fmt.Sprintf("death %d", death), []map[string]any{s})
		if s["fightTimeMs"] != float64(death-10000) {
			t.Fatalf("death %d: fightTimeMs %v, want %d", death, s["fightTimeMs"], death-10000)
		}
		if s["durationMs"] != float64(10000) || s["spanMs"] != float64(11500) {
			t.Fatalf("death %d: durationMs/spanMs moved: %v %v", death, s["durationMs"], s["spanMs"])
		}
		if s["damage"] != float64(111) {
			t.Fatalf("death %d: totals must still stop at the death line: %v", death, s["damage"])
		}
		if _, ok := obj(t, pack.Parts[1].JSON)["fightTimeMs"]; ok {
			t.Fatalf("death %d: fightTimeMs belongs to the summary, not the slice", death)
		}
		if _, ok := summaries(t, fightTimePack(t, in, 1, true))[0]["fightTimeMs"]; ok {
			t.Fatalf("death %d: format 1 must ignore the gate", death)
		}
	}
}

// Wipes, trash and a kill without a retained boss death line omit the field:
// their totals are not cut, so their fight time is durationMs.
func TestFightTimeOmittedWithoutDeathLine(t *testing.T) {
	kill, _ := killInput(t, 18000, 1)
	wipe, _ := killInput(t, 18000, 0)
	noLine, _ := killInput(t, 18000, 1)
	noLine.Result.Fights[0].BossUnits = nil
	for name, tc := range map[string]struct {
		in   Input
		want []any
	}{
		"kill then trash":     {withTrash(kill), []any{float64(8000), nil}},
		"wipe then trash":     {withTrash(wipe), []any{nil, nil}},
		"kill, no death line": {noLine, []any{nil}},
	} {
		got := []any{}
		ss := summaries(t, fightTimePack(t, tc.in, 2, true))
		fightTimeWithinSpan(t, name, ss)
		for _, s := range ss {
			v, ok := s["fightTimeMs"]
			if ok && v == nil {
				t.Fatalf("%s: fightTimeMs must be omitted, never null", name)
			}
			got = append(got, v)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: fightTimeMs per fight %v, want %v", name, got, tc.want)
		}
	}
}

// Gate off (the production default): no part mentions fightTimeMs, and the
// pack is the gate-on pack minus that one summary key. Where no fight has a
// death line the gate-on pack is byte-identical to the gate-off pack.
func TestFightTimeGateOffByteIdentical(t *testing.T) {
	kill, _ := killInput(t, 18000, 1)
	wipe, _ := killInput(t, 18000, 0)
	for _, version := range []int{1, 2} {
		for name, in := range map[string]Input{"kill": withTrash(kill), "wipe": withTrash(wipe), "sample-no-boss-units": sample(t)} {
			off := fightTimePack(t, in, version, false)
			on := fightTimePack(t, in, version, true)
			for _, part := range off.Parts {
				if bytes.Contains(part.JSON, []byte("fightTimeMs")) {
					t.Fatalf("v%d %s: gate off emitted fightTimeMs in %s", version, name, part.Path)
				}
			}
			if len(on.Parts) != len(off.Parts) {
				t.Fatalf("v%d %s: part count changed", version, name)
			}
			for i := 1; i < len(off.Parts); i++ {
				if !bytes.Equal(on.Parts[i].JSON, off.Parts[i].JSON) || !bytes.Equal(on.Parts[i].Gzip, off.Parts[i].Gzip) {
					t.Fatalf("v%d %s: fight slice %s changed with the gate", version, name, off.Parts[i].Path)
				}
			}
			emits := version == 2 && name == "kill"
			if !emits {
				if !bytes.Equal(on.ManifestJSON, off.ManifestJSON) || !bytes.Equal(on.Parts[0].JSON, off.Parts[0].JSON) || !bytes.Equal(on.Parts[0].Gzip, off.Parts[0].Gzip) {
					t.Fatalf("v%d %s: no death line, yet the gate changed the pack", version, name)
				}
				continue
			}
			stripped := obj(t, on.Parts[0].JSON)
			for _, s := range stripped["fights"].([]any) {
				delete(s.(map[string]any), "fightTimeMs")
			}
			if !reflect.DeepEqual(stripped, obj(t, off.Parts[0].JSON)) {
				t.Fatalf("v%d %s: the gate changed more than fightTimeMs", version, name)
			}
			if bytes.Equal(on.Parts[0].JSON, off.Parts[0].JSON) {
				t.Fatalf("v%d %s: gate on did not emit", version, name)
			}
		}
	}
}

// Why the gate exists: the pinned site reader refuses unknown summary keys.
// While the snapshot lacks browse.fights[].fightTimeMs, a gate-on summary must
// be refused by it (and the gate-off summary accepted); once a repinned
// snapshot has the field, the gate-on summary must be accepted. Validated
// declarations (siteReal.allowed) excuse other declared summary fields the
// writer emits, never fightTimeMs (fightTimeDeclarations).
func TestFightTimeSiteReaderGate(t *testing.T) {
	snapshot := readSiteSnapshot(t)
	declared := fightTimeDeclarations(siteReal.allowed(t))
	in, _ := killInput(t, 18000, 1)
	first := func(pack Pack) any {
		root, err := snapshotJSON(pack.Parts[0].JSON)
		if err != nil {
			t.Fatal(err)
		}
		siteRealWriterOutput("browse", root.(map[string]any))
		return root.(map[string]any)["fights"].([]any)[0]
	}
	if err := validateSnapshotValueDeclared(snapshot.Rules, declared, "browse.fights[]", first(fightTimePack(t, in, 2, false))); err != nil {
		t.Fatal("gate-off summary refused by the pinned site reader:", err)
	}
	err := validateSnapshotValueDeclared(snapshot.Rules, declared, "browse.fights[]", first(fightTimePack(t, in, 2, true)))
	if _, accepted := snapshot.Rules["browse.fights[].fightTimeMs"]; accepted {
		if err != nil {
			t.Fatal("site reader has fightTimeMs but refuses the writer's value:", err)
		}
		t.Logf("site snapshot %s accepts fightTimeMs; the release may set IncludeFightTime", snapshot.SourceCommit)
	} else if err == nil {
		t.Fatal("snapshot without fightTimeMs accepted it: the gate's premise no longer holds")
	} else {
		t.Logf("site snapshot %s refuses fightTimeMs (%v); IncludeFightTime stays off in production", snapshot.SourceCommit, err)
	}
}

// fightTimeDeclarations returns allowed without any declaration covering
// browse.fights[].fightTimeMs, so the gate test stays strict on that field.
func fightTimeDeclarations(allowed map[string]bool) map[string]bool {
	out := map[string]bool{}
	for path := range allowed {
		if !siteDeclarationCovers(map[string]bool{path: true}, "browse.fights[].fightTimeMs") {
			out[path] = true
		}
	}
	return out
}

// The declarations TestFightTimeSiteReaderGate honours never excuse
// fightTimeMs: against a snapshot without the field, a gate-on summary is
// refused even when fightTimeMs (or its parent) is declared, while the
// validated real declarations and a synthetic declared summary key are still
// excused. Fresh writer output carries every real declared field, so the
// honoured set is read from siteReal.allowed, never hardcoded; two synthetic
// names keep the check from passing only because one of them happens to equal
// a real declared field (TestRouteTestsIgnoreRealDeclaredFields runs this
// against in-test real declared summary fields of either name and another).
func TestFightTimeSiteReaderGateStaysStrict(t *testing.T) {
	for _, key := range []string{"zzSummary", "zzStrictProbe"} {
		t.Run(key, func(t *testing.T) { fightTimeGateStaysStrict(t, key) })
	}
}

func fightTimeGateStaysStrict(t *testing.T, key string) {
	rules := maps.Clone(readSiteSnapshot(t).Rules)
	summary := rules["browse.fights[]"]
	summary.Fields = slices.DeleteFunc(slices.Clone(summary.Fields), func(k string) bool { return k == "fightTimeMs" })
	rules["browse.fights[]"] = summary
	delete(rules, "browse.fights[].fightTimeMs")
	path := "browse.fights[]." + key
	synthetic := fightTimeDeclarations(map[string]bool{"browse.fights[].fightTimeMs": true, "browse.fights": true, path: true})
	if !reflect.DeepEqual(synthetic, map[string]bool{path: true}) {
		t.Fatalf("synthetic declarations honoured by the gate test = %v", synthetic)
	}
	declared := fightTimeDeclarations(siteReal.allowed(t))
	maps.Copy(declared, synthetic)
	in, _ := killInput(t, 18000, 1)
	root, err := snapshotJSON(fightTimePack(t, in, 2, true).Parts[0].JSON)
	if err != nil {
		t.Fatal(err)
	}
	siteRealWriterOutput("browse", root.(map[string]any))
	fight := root.(map[string]any)["fights"].([]any)[0].(map[string]any)
	fight[key] = true
	err = validateSnapshotValueDeclared(rules, declared, "browse.fights[]", fight)
	if err == nil || !strings.HasPrefix(err.Error(), "browse.fights[].fightTimeMs:") {
		t.Fatalf("gate-on summary against a snapshot without fightTimeMs: err = %v, want fightTimeMs refused", err)
	}
	delete(fight, "fightTimeMs")
	if err := validateSnapshotValueDeclared(rules, declared, "browse.fights[]", fight); err != nil {
		t.Fatalf("declared %s and the validated real declarations refused: %v", key, err)
	}
}
