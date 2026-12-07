package browse

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The README's declaration route, driven on in-test copies of writer output,
// schema.json and the site snapshot with synthetic keys. Each step runs the
// three checks a new browse/fight field meets: the emitted-key guard
// (siteSchemaKeyProblems), the snapshot pack checker used by the writer tests
// (validateSnapshotValueDeclared) and the encoder mirror comparison
// (siteMirrorProblems, run by TestSiteSchemaSnapshotMatchesEncoder,
// TestSiteSchemaMirror and the gear/positions count-projection tests).
// Declarations go through a real declaration file and siteAllowedPathsFrom,
// as the checked-in file does.

type routeChecks struct{ guard, pack, mirror []string }

func (c routeChecks) all() []string {
	return append(append(append([]string(nil), c.guard...), c.pack...), c.mirror...)
}

// encoderRulesCopy returns a fresh, independently mutable schema.json.
func encoderRulesCopy(t *testing.T) map[string]wireRule {
	t.Helper()
	var rules map[string]wireRule
	if err := json.Unmarshal(schemaData, &rules); err != nil {
		t.Fatal(err)
	}
	return rules
}

// declarationFile writes body as a declaration file and returns the
// declarations and, through siteAllowedPathsFrom, the validated paths the pack
// checker and the mirror honour.
func declarationFile(t *testing.T, site map[string]siteLimit, emitted map[string]bool, body string) ([]newOptionalField, map[string]bool) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "new-optional-fields.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	declared, err := loadNewOptionalFields(path)
	if err != nil {
		t.Fatal(err)
	}
	return declared, siteAllowedPathsFrom(t, site, path, func() map[string]bool { return emitted })
}

func runRouteChecks(t *testing.T, site map[string]siteLimit, rules map[string]wireRule, kind string, output map[string]any, body string) routeChecks {
	t.Helper()
	emitted := keyPaths(kind, output)
	declared, allowed := declarationFile(t, site, emitted, body)
	var c routeChecks
	c.guard = siteSchemaKeyProblems(site, declared, emitted)
	if err := validateSnapshotValueDeclared(site, allowed, kind, output); err != nil {
		c.pack = []string{err.Error()}
	}
	c.mirror = siteMirrorProblems(site, rules, allowed, siteFieldsBeyondMirror)
	return c
}

func requireEveryCheckNames(t *testing.T, step string, c routeChecks, path string) {
	t.Helper()
	for name, problems := range map[string][]string{"guard": c.guard, "pack checker": c.pack, "mirror": c.mirror} {
		if !strings.Contains(strings.Join(problems, "\n"), path) {
			t.Errorf("%s: %s did not report %s: %q", step, name, path, problems)
		}
	}
}

func requireGreen(t *testing.T, step string, c routeChecks) {
	t.Helper()
	if all := c.all(); len(all) != 0 {
		t.Errorf("%s: want every check green, got %q", step, all)
	}
}

func declaration(path, kind string) string {
	return `[{"path":"` + path + `","kind":"` + kind + `","sinceAppVersion":"1.9.5","note":"synthetic route test"}]`
}

// Reviewer point 1 and the declaration route: a declared field passes every
// check, including the parent's whole field list in the encoder mirror.
func TestSiteSchemaDeclarationRouteEndToEnd(t *testing.T) {
	const key, path = "peakShielding", "fight.raid.peakShielding"
	site := readSiteSnapshot(t).Rules
	max := int64(300)
	withField := func() (map[string]wireRule, map[string]any) {
		rules := encoderRulesCopy(t)
		rules["fight"].Fields["raid"].Fields[key] = wireRule{Ref: "integer", Optional: true}
		fight := injectedFight(t)
		fight["raid"].(map[string]any)[key] = json.Number("7")
		return rules, fight
	}
	// Step 0, control: unchanged writer, no declaration.
	requireGreen(t, "control", runRouteChecks(t, site, encoderRulesCopy(t), "fight", injectedFight(t), "[]"))
	// Step 1: the writer emits the key and schema.json carries it (validateWire
	// refuses keys it lacks). Every check fails, naming the path.
	rules, fight := withField()
	requireEveryCheckNames(t, "undeclared", runRouteChecks(t, site, rules, "fight", fight, "[]"), path)
	// Step 2: declare it. Every check passes.
	requireGreen(t, "declared", runRouteChecks(t, site, rules, "fight", fight, declaration(path, "fight")))
	// A declared array of integers passes too, items included.
	rules["fight"].Fields["raid"].Fields[key] = wireRule{Kind: "array", Max: &max, Items: &wireRule{Ref: "integer"}}
	fight["raid"].(map[string]any)[key] = []any{json.Number("7")}
	requireGreen(t, "declared array", runRouteChecks(t, site, rules, "fight", fight, declaration(path, "fight")))
	// Step 3a: the writer stops emitting it while the declaration stays: only
	// the guard fails, as a stale declaration.
	stale := runRouteChecks(t, site, encoderRulesCopy(t), "fight", injectedFight(t), declaration(path, "fight"))
	if len(stale.pack)+len(stale.mirror) != 0 {
		t.Errorf("writer removed: pack checker/mirror = %q", append(stale.pack, stale.mirror...))
	}
	requireProblem(t, stale.guard, path, "stale declaration", "no synthetic fixture or golden emits")
	// Step 3b: the site ships the field (repinned snapshot) while the
	// declaration stays: only the guard fails, as a stale declaration; once
	// the declaration is removed every check passes.
	shipped := map[string]siteLimit{}
	for p, r := range site {
		shipped[p] = r
	}
	raid := shipped["fight.raid"]
	raid.Fields = append(append([]string(nil), raid.Fields...), key)
	sort.Strings(raid.Fields)
	shipped["fight.raid"] = raid
	lo, hi := int64(0), int64(9007199254740991)
	shipped[path] = siteLimit{Kind: "integer", Optional: true, Min: &lo, Max: &hi}
	rules, fight = withField()
	caughtUp := runRouteChecks(t, shipped, rules, "fight", fight, declaration(path, "fight"))
	if len(caughtUp.pack)+len(caughtUp.mirror) != 0 {
		t.Errorf("site caught up: pack checker/mirror = %q", append(caughtUp.pack, caughtUp.mirror...))
	}
	requireProblem(t, caughtUp.guard, path, "stale declaration", "already knows")
	requireGreen(t, "site caught up, declaration removed", runRouteChecks(t, shipped, rules, "fight", fight, "[]"))
}

// Reviewer point 2: a declared field inside array items ("[]" in the path),
// and a declared array's own items, are matched.
func TestSiteSchemaDeclaredArrayFields(t *testing.T) {
	site := readSiteSnapshot(t).Rules
	max := int64(40)
	browse := func(t *testing.T) map[string]any {
		raw, err := os.ReadFile(filepath.Join("testdata", "r10", "000.json"))
		if err != nil {
			t.Fatal(err)
		}
		value, err := snapshotJSON(raw)
		if err != nil {
			t.Fatal(err)
		}
		return value.(map[string]any)
	}
	for _, tc := range []struct {
		name, path string
		rule       wireRule
		value      any
	}{
		{"scalar in array items", "browse.players[].shieldScore", wireRule{Ref: "integer", Optional: true}, json.Number("3")},
		{"array in array items", "browse.players[].shieldTicks", wireRule{Kind: "array", Optional: true, Max: &max, Items: &wireRule{Ref: "integer"}}, []any{json.Number("1"), json.Number("2")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := tc.path[strings.LastIndex(tc.path, ".")+1:]
			rules := encoderRulesCopy(t)
			rules["player"].Fields[key] = tc.rule
			out := browse(t)
			for _, p := range out["players"].([]any) {
				p.(map[string]any)[key] = tc.value
			}
			requireEveryCheckNames(t, "undeclared", runRouteChecks(t, site, rules, "browse", out, "[]"), tc.path)
			requireGreen(t, "declared", runRouteChecks(t, site, rules, "browse", out, declaration(tc.path, "browse")))
		})
	}
	declared := map[string]bool{"fight.raid.peakShielding": true, "browse.players[].shieldTicks": true}
	for _, path := range []string{"fight.raid.peakShielding", "fight.raid.peakShielding[]", "fight.raid.peakShielding[].x", "browse.players[].shieldTicks[]", "browse.players[].shieldTicks[][]"} {
		if !siteDeclarationCovers(declared, path) {
			t.Errorf("%s not covered by its declaration", path)
		}
	}
	for _, path := range []string{"fight.raid", "fight.raid.peakShieldingX", "browse.players[]", "browse.players[].shield"} {
		if siteDeclarationCovers(declared, path) {
			t.Errorf("%s covered by an unrelated declaration", path)
		}
	}
}

// Reviewer point 3 (README): a declaration accepts its whole subtree, any
// value type and any nested key, unchecked, until the snapshot knows it.
func TestSiteSchemaDeclarationSubtreeUnchecked(t *testing.T) {
	site := readSiteSnapshot(t).Rules
	fight := injectedFight(t)
	fight["raid"].(map[string]any)["newOptional"] = map[string]any{"damageTakn": []any{map[string]any{"anything": map[string]any{"deep": json.Number("1")}}}}
	c := runRouteChecks(t, site, encoderRulesCopy(t), "fight", fight, declaration("fight.raid.newOptional", "fight"))
	if len(c.guard)+len(c.pack) != 0 {
		t.Fatalf("nested keys below a declared field were checked: %q", append(c.guard, c.pack...))
	}
	// A typo beside the declared field is still caught.
	fight["raid"].(map[string]any)["damageTakn"] = []any{}
	c = runRouteChecks(t, site, encoderRulesCopy(t), "fight", fight, declaration("fight.raid.newOptional", "fight"))
	requireProblem(t, c.guard, "fight.raid.damageTakn", "emitted key unknown")
}

// Reviewer point 4: only validated declarations reach the pack checker and
// the mirror. An invalid entry never makes an unknown key pass any check.
func TestSiteSchemaInvalidDeclarationsRelaxNothing(t *testing.T) {
	const key, path = "peakShielding", "fight.raid.peakShielding"
	site := readSiteSnapshot(t).Rules
	rules := encoderRulesCopy(t)
	rules["fight"].Fields["raid"].Fields[key] = wireRule{Ref: "integer", Optional: true}
	fight := injectedFight(t)
	fight["raid"].(map[string]any)[key] = json.Number("7")
	entry := func(path, kind, version, note string) string {
		return `{"path":"` + path + `","kind":"` + kind + `","sinceAppVersion":"` + version + `","note":"` + note + `"}`
	}
	valid := entry(path, "fight", "1.9.5", "synthetic")
	requireGreen(t, "valid control", runRouteChecks(t, site, rules, "fight", fight, "["+valid+"]"))
	for name, body := range map[string]string{
		"missing note":     "[" + entry(path, "fight", "1.9.5", " ") + "]",
		"missing version":  "[" + entry(path, "fight", "", "synthetic") + "]",
		"bad version":      "[" + entry(path, "fight", "next", "synthetic") + "]",
		"duplicate":        "[" + valid + "," + valid + "]",
		"kind mismatch":    "[" + entry(path, "browse", "1.9.5", "synthetic") + "]",
		"manifest kind":    "[" + entry(path, "manifest", "1.9.5", "synthetic") + "]",
		"night kind":       "[" + entry(path, "night", "1.9.5", "synthetic") + "]",
		"bare root":        "[" + entry("fight", "fight", "1.9.5", "synthetic") + "]",
		"parent declared":  "[" + entry("fight.raid", "fight", "1.9.5", "synthetic") + "]",
		"nested below key": "[" + entry(path+".child", "fight", "1.9.5", "synthetic") + "]",
		"not emitted":      "[" + entry("fight.raid.otherKey", "fight", "1.9.5", "synthetic") + "]",
	} {
		t.Run(name, func(t *testing.T) {
			c := runRouteChecks(t, site, rules, "fight", fight, body)
			requireEveryCheckNames(t, name, c, path)
			if !strings.Contains(strings.Join(c.guard, "\n"), path+": emitted key unknown") {
				t.Errorf("%s: the invalid entry let the unknown key pass the guard: %q", name, c.guard)
			}
		})
	}
	// A strict-file key is never relaxed by its declaration, in any check.
	rules = encoderRulesCopy(t)
	rules["manifest"].Fields["totalByte"] = wireRule{Ref: "integer", Optional: true}
	raw, err := os.ReadFile(filepath.Join("testdata", "r10", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := snapshotJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	manifest := value.(map[string]any)
	manifest["totalByte"] = json.Number("1")
	c := runRouteChecks(t, site, rules, "manifest", manifest, "["+entry("manifest.totalByte", "manifest", "1.9.5", "synthetic")+"]")
	requireEveryCheckNames(t, "manifest declaration", c, "manifest.totalByte")
}

// Site fields beyond the encoder mirror must be listed in
// siteFieldsBeyondMirror and optional on the site; nothing else is skipped.
func TestSiteMirrorSiteOnlyFieldsMustBeListed(t *testing.T) {
	site := map[string]siteLimit{}
	for p, r := range readSiteSnapshot(t).Rules {
		site[p] = r
	}
	raid := site["fight.raid"]
	raid.Fields = append(append([]string(nil), raid.Fields...), "siteOnly")
	sort.Strings(raid.Fields)
	site["fight.raid"] = raid
	site["fight.raid.siteOnly"] = siteLimit{Kind: "boolean", Optional: true}
	rules := encoderRulesCopy(t)
	listed := map[string]string{"fight.raid.siteOnly": siteFieldNotEmitted}
	for p, gate := range siteFieldsBeyondMirror {
		listed[p] = gate
	}
	if problems := siteMirrorProblems(site, rules, nil, siteFieldsBeyondMirror); !strings.Contains(strings.Join(problems, "\n"), "fight.raid: encoder=") || !strings.Contains(strings.Join(problems, "\n"), "fight.raid.siteOnly: encoder=") {
		t.Fatalf("unlisted site-only field not reported: %q", problems)
	}
	if problems := siteMirrorProblems(site, rules, nil, listed); len(problems) != 0 {
		t.Fatalf("listed optional site-only field reported: %q", problems)
	}
	required := site["fight.raid.siteOnly"]
	required.Optional = false
	site["fight.raid.siteOnly"] = required
	requireProblem(t, siteMirrorProblems(site, rules, nil, listed), "fight.raid.siteOnly", "required by the site")
	delete(site, "fight.raid.siteOnly")
	requireProblem(t, siteMirrorProblems(site, rules, nil, listed), "fight.raid.siteOnly", "absent from the site snapshot")
	if !readSiteSnapshot(t).Rules["fight.spanMs"].Optional {
		t.Fatal("fight.spanMs is no longer optional on the site; pick another mirrored optional field")
	}
	stale := map[string]string{"fight.spanMs": siteFieldNotEmitted}
	requireProblem(t, siteMirrorProblems(readSiteSnapshot(t).Rules, rules, nil, stale), "fight.spanMs", "stale siteFieldsBeyondMirror")
}
