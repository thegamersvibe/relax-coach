package browse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The guard and route tests start from the checked-in writer state: schema.json
// and the committed R10 golden pack. Their control steps expect that state to
// be clean, so a field that is really declared in new-optional-fields.json (and
// so carried by schema.json and the goldens) is stripped from the baseline
// first. Each synthetic step then varies only its own key, whatever the
// checked-in declaration file holds.

// siteRealInputs are the checked-in inputs of the guard and route tests.
// TestRouteTestsIgnoreRealDeclaredFields swaps them for in-test copies that
// carry a real declared field.
type siteRealInputs struct {
	schema  []byte                           // schema.json
	r10Dir  string                           // committed R10 golden pack
	allowed func(*testing.T) map[string]bool // validated real declarations
	// emit adds the in-test declared field to fresh writer output of one file
	// kind, as a writer that really emitted it would; nil for the checked-in
	// writer, whose own output already carries its real declared fields.
	emit func(kind string, value map[string]any)
}

// siteRealWriterOutput applies siteReal.emit to fresh writer output of kind.
func siteRealWriterOutput(kind string, value map[string]any) {
	if siteReal.emit != nil {
		siteReal.emit(kind, value)
	}
}

var siteReal = siteRealInputs{schema: schemaData, r10Dir: filepath.Join("testdata", "r10"), allowed: siteAllowedPaths}

// siteRealRules returns a fresh, independently mutable copy of the real
// schema.json, declared fields included.
func siteRealRules(t *testing.T) map[string]wireRule {
	t.Helper()
	var rules map[string]wireRule
	if err := json.Unmarshal(siteReal.schema, &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

// baselineR10File returns a committed R10 golden file (kind manifest, browse
// or fight) as a fresh value, without the really declared fields.
func baselineR10File(t *testing.T, name, kind string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(siteReal.r10Dir, name))
	if err != nil {
		t.Fatal(err)
	}
	value, err := snapshotJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	out := value.(map[string]any)
	stripDeclaredValues(t, kind, out)
	return out
}

// declaredSteps splits a declared path (snapshot notation, below its file
// root) into object keys, each with the number of array levels ("[]") its
// value has.
func declaredSteps(path string) (keys []string, arrays []int) {
	for _, seg := range strings.Split(path, ".")[1:] {
		key := strings.TrimRight(seg, "[]")
		keys = append(keys, key)
		arrays = append(arrays, strings.Count(seg[len(key):], "[]"))
	}
	return keys, arrays
}

// stripDeclaredRules deletes every really declared field from rules. It
// follows refs, so the key leaves the shared object rule it sits in. A
// declared key that schema.json does not carry (a key appended behind a
// readiness gate) leaves rules unchanged.
func stripDeclaredRules(t *testing.T, rules map[string]wireRule) {
	t.Helper()
	resolve := func(r wireRule) wireRule {
		for r.Ref != "" {
			r = rules[r.Ref]
		}
		return r
	}
	for path := range siteReal.allowed(t) {
		keys, arrays := declaredSteps(path)
		r := resolve(rules[siteKeyRoot(path)])
		for i, key := range keys {
			if i == len(keys)-1 {
				delete(r.Fields, key)
				break
			}
			r = resolve(r.Fields[key])
			for n := 0; n < arrays[i] && r.Items != nil; n++ {
				r = resolve(*r.Items)
			}
		}
	}
}

// stripDeclaredValues deletes every really declared field of kind from value.
func stripDeclaredValues(t *testing.T, kind string, value map[string]any) {
	t.Helper()
	var strip func(v any, keys []string, arrays []int)
	strip = func(v any, keys []string, arrays []int) {
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		if len(keys) == 1 {
			delete(obj, keys[0])
			return
		}
		var items func(v any, depth int)
		items = func(v any, depth int) {
			if depth == 0 {
				strip(v, keys[1:], arrays[1:])
				return
			}
			rows, _ := v.([]any)
			for _, row := range rows {
				items(row, depth-1)
			}
		}
		items(obj[keys[0]], arrays[0])
	}
	for path := range siteReal.allowed(t) {
		if siteKeyRoot(path) == kind {
			keys, arrays := declaredSteps(path)
			strip(value, keys, arrays)
		}
	}
}

// Round-2 point 1: once a real declared field exists (schema.json carries it,
// the goldens emit it and new-optional-fields.json declares it), every guard
// and route test, and the real mirror comparison, stays green.
func TestRouteTestsIgnoreRealDeclaredFields(t *testing.T) {
	max := int64(300)
	tests := []struct {
		name string
		fn   func(*testing.T)
	}{
		{"TestSiteSchemaDeclarationRouteEndToEnd", TestSiteSchemaDeclarationRouteEndToEnd},
		{"TestSiteSchemaDeclaredArrayFields", TestSiteSchemaDeclaredArrayFields},
		{"TestSiteSchemaDeclarationSubtreeUnchecked", TestSiteSchemaDeclarationSubtreeUnchecked},
		{"TestSiteSchemaInvalidDeclarationsRelaxNothing", TestSiteSchemaInvalidDeclarationsRelaxNothing},
		{"TestSiteMirrorSiteOnlyFieldsMustBeListed", TestSiteMirrorSiteOnlyFieldsMustBeListed},
		{"TestSiteSchemaGuardReportsMisspeltKey", TestSiteSchemaGuardReportsMisspeltKey},
		{"TestSiteSchemaDeclarationsCannotGoStale", TestSiteSchemaDeclarationsCannotGoStale},
		{"TestSiteSchemaStrictFilesHaveNoAllowlistEscape", TestSiteSchemaStrictFilesHaveNoAllowlistEscape},
		{"TestSiteSchemaSnapshotMatchesEncoder", TestSiteSchemaSnapshotMatchesEncoder},
		// Fresh writer output checked against the snapshot (b9c8baa review point 1).
		{"TestFightTimeSiteReaderGate", TestFightTimeSiteReaderGate},
		// Its strictness check must honour real declared summary fields of any
		// name, not only one equal to its own synthetic key (965e420 review).
		{"TestFightTimeSiteReaderGateStaysStrict", TestFightTimeSiteReaderGateStaysStrict},
	}
	for _, tc := range []struct {
		name, path string
		rule       wireRule
		value      any
	}{
		{"fight scalar", "fight.raid.zzNew", wireRule{Ref: "integer", Optional: true}, json.Number("7")},
		{"fight array", "fight.raid.zzNew", wireRule{Kind: "array", Optional: true, Max: &max, Items: &wireRule{Ref: "integer"}}, []any{json.Number("7")}},
		{"browse array item", "browse.players[].zzNew", wireRule{Ref: "integer", Optional: true}, json.Number("7")},
		{"browse fight summary", "browse.fights[].zzSummary", wireRule{Ref: "boolean", Optional: true}, true},
		{"browse fight summary, other name", "browse.fights[].zzRaidPhase", wireRule{Ref: "integer", Optional: true}, json.Number("7")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withRealDeclaredField(t, tc.path, tc.rule, tc.value)
			for _, test := range tests {
				t.Run(test.name, test.fn)
			}
		})
	}
}

// realDeclaredParents are the parents withRealDeclaredField can add a key to:
// the schema.json rule holding the key, and the file's object(s) to set it on.
var realDeclaredParents = map[string]struct {
	rule    func(map[string]wireRule) wireRule
	objects func(map[string]any) []any
}{
	"fight.raid":       {func(r map[string]wireRule) wireRule { return r["fight"].Fields["raid"] }, func(v map[string]any) []any { return []any{v["raid"]} }},
	"browse.players[]": {func(r map[string]wireRule) wireRule { return r["player"] }, func(v map[string]any) []any { return v["players"].([]any) }},
	"browse.fights[]":  {func(r map[string]wireRule) wireRule { return r["summary"] }, func(v map[string]any) []any { return v["fights"].([]any) }},
}

// withRealDeclaredField points siteReal at in-test copies of schema.json, the
// R10 golden pack and the declaration file that all carry path, as a real
// writer change plus golden regeneration would, until the test ends; fresh
// writer output gets the key through siteReal.emit. Manifest part hashes are
// not recomputed: none of the swapped tests reads them.
func withRealDeclaredField(t *testing.T, path string, rule wireRule, value any) {
	t.Helper()
	saved := siteReal
	t.Cleanup(func() { siteReal = saved })
	kind, key := siteKeyRoot(path), path[strings.LastIndex(path, ".")+1:]
	parent, ok := realDeclaredParents[siteParentPath(path)]
	if !ok {
		t.Fatalf("withRealDeclaredField supports fight.raid.*, browse.players[].* and browse.fights[].*, not %s", path)
	}
	inject := func(obj map[string]any) {
		for _, o := range parent.objects(obj) {
			o.(map[string]any)[key] = value
		}
	}

	rules := siteRealRules(t)
	parent.rule(rules).Fields[key] = rule
	schema, err := json.Marshal(rules)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	names, err := filepath.Glob(filepath.Join(saved.r10Dir, "*.json"))
	if err != nil || len(names) < 3 {
		t.Fatal("R10 golden pack missing", err)
	}
	emitted := map[string]bool{}
	for _, name := range names {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		base := filepath.Base(name)
		fileKind := map[string]string{"manifest.json": "manifest", "000.json": "browse"}[base]
		if fileKind == "" {
			fileKind = "fight"
		}
		if fileKind == kind {
			v, err := snapshotJSON(raw)
			if err != nil {
				t.Fatal(err)
			}
			obj := v.(map[string]any)
			inject(obj)
			collectSiteKeyPaths(emitted, kind, obj)
			if raw, err = json.Marshal(obj); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, base), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	declarations := filepath.Join(t.TempDir(), "new-optional-fields.json")
	if err := os.WriteFile(declarations, []byte(declaration(path, kind)), 0o644); err != nil {
		t.Fatal(err)
	}
	added := siteAllowedPathsFrom(t, readSiteSnapshot(t).Rules, declarations, func() map[string]bool { return emitted })
	if !reflect.DeepEqual(added, map[string]bool{path: true}) {
		t.Fatalf("in-test declaration of %s not validated: allowed = %v", path, added)
	}
	// The checked-in declarations stay declared beside the in-test one.
	allowed := map[string]bool{path: true}
	for p := range saved.allowed(t) {
		allowed[p] = true
	}
	siteReal = siteRealInputs{schema: schema, r10Dir: dir, allowed: func(*testing.T) map[string]bool { return allowed }, emit: func(k string, v map[string]any) {
		if k == kind {
			inject(v)
		}
	}}
	if got := encoderSiteLimits(siteRealRules(t)); got[path].Kind == "" {
		t.Fatalf("in-test schema.json lacks %s", path)
	}
}
