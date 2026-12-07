package browse

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// siteEmittedCorpus walks every committed synthetic golden/fixture pack and
// fresh writer output (sample, R10 and 64 randomized seeds) and returns each
// emitted key path, rooted at its file kind (manifest, browse, fight).
func siteEmittedCorpus(t *testing.T) (emitted map[string]bool, files, extras int) {
	t.Helper()
	emitted = map[string]bool{}
	add := func(label string, manifest []byte, parts [][]byte) {
		t.Helper()
		kinds, x, err := sitePackFiles(manifest, parts)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		extras += x
		for _, f := range kinds {
			value, err := snapshotJSON(f.raw)
			if err != nil {
				t.Fatalf("%s %s: %v", label, f.kind, err)
			}
			collectSiteKeyPaths(emitted, f.kind, value)
			files++
		}
	}
	dirs, err := filepath.Glob(filepath.Join("testdata", "schema-packs", "*"))
	if err != nil || len(dirs) == 0 {
		t.Fatal("schema-pack fixtures missing", err)
	}
	for _, dir := range append([]string{filepath.Join("testdata", "r10")}, dirs...) {
		manifest, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		names, err := filepath.Glob(filepath.Join(dir, "[0-9][0-9][0-9].json"))
		if err != nil || len(names) == 0 {
			t.Fatal("pack parts missing", dir, err)
		}
		parts := make([][]byte, len(names))
		for i, name := range names {
			if parts[i], err = os.ReadFile(name); err != nil {
				t.Fatal(err)
			}
		}
		add(dir, manifest, parts)
	}
	encode := func(label string, in Input) {
		t.Helper()
		p, err := Encode(in)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		parts := make([][]byte, len(p.Parts))
		for i, part := range p.Parts {
			parts[i] = part.JSON
		}
		add(label, p.ManifestJSON, parts)
	}
	encode("sample", sample(t))
	encode("r10", goldenInput(t))
	for seed := int64(1); seed <= 64; seed++ {
		encode(fmt.Sprintf("seed-%d", seed), randomSchemaInput(t, seed))
	}
	return emitted, files, extras
}

func TestSiteSchemaKnowsEveryEmittedKey(t *testing.T) {
	snapshot := readSiteSnapshot(t)
	declared := readNewOptionalFields(t)
	emitted, files, extras := siteEmittedCorpus(t)
	for _, problem := range siteSchemaKeyProblems(snapshot.Rules, declared, emitted) {
		t.Error(problem)
	}
	if len(emitted) == 0 || files == 0 {
		t.Fatal("no emitted key paths walked")
	}
	t.Logf("walked %d emitted key paths in %d manifest/browse/fight files against site %s; %d declared new optional fields", len(emitted), files, snapshot.SourceCommit, len(declared))
	t.Logf("%d extra parts not key-checked: the snapshot holds only their count projections, not their wire shape", extras)
}

// injectedFight returns the R10 golden's first fight with extra keys added
// under fight.raid.
func injectedFight(t *testing.T, keys ...string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "r10", "001.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := snapshotJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	fight := value.(map[string]any)
	for _, key := range keys {
		fight["raid"].(map[string]any)[key] = []any{}
	}
	return fight
}

func keyPaths(kind string, value any) map[string]bool {
	out := map[string]bool{}
	collectSiteKeyPaths(out, kind, value)
	return out
}

func requireProblem(t *testing.T, problems []string, path string, words ...string) {
	t.Helper()
	for _, p := range problems {
		if !strings.HasPrefix(p, path+":") {
			continue
		}
		for _, w := range words {
			if !strings.Contains(p, w) {
				t.Fatalf("%s reported without %q: %s", path, w, p)
			}
		}
		return
	}
	t.Fatalf("%s not reported; problems: %q", path, problems)
}

func TestSiteSchemaGuardReportsMisspeltKey(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	control := injectedFight(t)
	if problems := siteSchemaKeyProblems(rules, nil, keyPaths("fight", control)); len(problems) != 0 {
		t.Fatal("unmodified golden fight reported:", problems)
	}
	// A typo of the real fight.raid.damageTaken key.
	typo := injectedFight(t, "damageTakn")
	problems := siteSchemaKeyProblems(rules, nil, keyPaths("fight", typo))
	requireProblem(t, problems, "fight.raid.damageTakn", "silently drop", newOptionalFieldsPath)
	if len(problems) != 1 {
		t.Fatalf("want exactly the typo reported, got %q", problems)
	}
	// The pack checker used by every writer test names the same path.
	err := validateSnapshotValueDeclared(rules, siteAllowedPaths(t), "fight", typo)
	if err == nil || !strings.HasPrefix(err.Error(), "fight.raid.damageTakn:") {
		t.Fatalf("pack checker error = %v, want the typo's path", err)
	}
	// A misspelt key nested in an array item of the browse file.
	browse, err := os.ReadFile(filepath.Join("testdata", "r10", "000.json"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := snapshotJSON(browse)
	if err != nil {
		t.Fatal(err)
	}
	player := value.(map[string]any)["players"].([]any)[0].(map[string]any)
	player["clas"] = player["class"]
	requireProblem(t, siteSchemaKeyProblems(rules, nil, keyPaths("browse", value)), "browse.players[].clas", "silently drop")
}

func TestSiteSchemaStrictFilesHaveNoAllowlistEscape(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	raw, err := os.ReadFile(filepath.Join("testdata", "r10", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := snapshotJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	manifest.(map[string]any)["totalByte"] = manifest.(map[string]any)["totalBytes"]
	emitted := keyPaths("manifest", manifest)
	declared := []newOptionalField{
		{Path: "manifest.totalByte", Kind: "manifest", SinceAppVersion: "1.9.5", Note: "synthetic"},
		{Path: "night.extraKey", Kind: "night", SinceAppVersion: "1.9.5", Note: "synthetic"},
	}
	problems := siteSchemaKeyProblems(rules, declared, emitted)
	for _, d := range declared {
		requireProblem(t, problems, d.Path, "read strictly", "no allowlist escape")
	}
	var emittedProblem bool
	for _, p := range problems {
		emittedProblem = emittedProblem || strings.HasPrefix(p, "manifest.totalByte: emitted key unknown")
	}
	if !emittedProblem || !strings.Contains(strings.Join(problems, "\n"), "refuses unknown keys, no allowlist escape") {
		t.Fatalf("declared manifest key was excused: %q", problems)
	}
	allowed, _ := siteDeclarationProblems(rules, declared, emitted)
	if len(allowed) != 0 {
		t.Fatalf("strict declarations reached the pack checker: %v", allowed)
	}
	if err := validateSnapshotValueDeclared(rules, allowed, "manifest", manifest); err == nil || !strings.HasPrefix(err.Error(), "manifest.totalByte:") {
		t.Fatalf("pack checker error = %v, want manifest.totalByte refused", err)
	}
}

func TestSiteSchemaDeclarationsCannotGoStale(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	fight := injectedFight(t, "newOptional")
	emitted := keyPaths("fight", fight)
	field := func(path string) newOptionalField {
		return newOptionalField{Path: path, Kind: siteKeyRoot(path), SinceAppVersion: "1.9.5", Note: "synthetic"}
	}
	agreed := field("fight.raid.newOptional")
	if problems := siteSchemaKeyProblems(rules, []newOptionalField{agreed}, emitted); len(problems) != 0 {
		t.Fatal("declared optional field still reported:", problems)
	}
	allowed, _ := siteDeclarationProblems(rules, []newOptionalField{agreed}, emitted)
	if err := validateSnapshotValueDeclared(rules, allowed, "fight", fight); err != nil {
		t.Fatal("declared optional field refused by pack checker:", err)
	}
	if err := validateSnapshotValue(rules, "fight", fight); err == nil || !strings.HasPrefix(err.Error(), "fight.raid.newOptional:") {
		t.Fatalf("undeclared field accepted by pack checker: %v", err)
	}
	for _, tc := range []struct {
		name  string
		field newOptionalField
		words []string
	}{
		{"known to snapshot", field("fight.raid.damage"), []string{"stale declaration", "already knows"}},
		{"no longer emitted", field("fight.raid.retired"), []string{"stale declaration", "no synthetic fixture or golden emits"}},
		{"kind mismatch", newOptionalField{Path: "fight.raid.newOptional", Kind: "browse", SinceAppVersion: "1.9.5", Note: "synthetic"}, []string{"does not match"}},
		{"extras not covered", newOptionalField{Path: "gear.players", Kind: "gear", SinceAppVersion: "1.9.5", Note: "synthetic"}, []string{"wire shape", "only browse and fight"}},
		{"missing version", newOptionalField{Path: "fight.raid.newOptional", Kind: "fight", Note: "synthetic"}, []string{"sinceAppVersion"}},
		{"missing note", newOptionalField{Path: "fight.raid.newOptional", Kind: "fight", SinceAppVersion: "1.9.5"}, []string{"note"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireProblem(t, siteSchemaKeyProblems(rules, []newOptionalField{tc.field}, emitted), tc.field.Path, tc.words...)
		})
	}
	problems := siteSchemaKeyProblems(rules, []newOptionalField{agreed, agreed}, emitted)
	requireProblem(t, problems, agreed.Path, "more than once")
	// Declare the outermost unknown key; a nested declaration is refused and
	// leaves its unknown parent reported.
	fight["raid"].(map[string]any)["newOptional"] = map[string]any{"child": true}
	nested := siteSchemaKeyProblems(rules, []newOptionalField{field("fight.raid.newOptional.child")}, keyPaths("fight", fight))
	requireProblem(t, nested, "fight.raid.newOptional.child", "outermost unknown key")
	requireProblem(t, nested, "fight.raid.newOptional", "emitted key unknown")
	if covered := siteSchemaKeyProblems(rules, []newOptionalField{agreed}, keyPaths("fight", fight)); len(covered) != 0 {
		t.Fatal("keys nested below a declared field reported:", covered)
	}
}

// The encoder mirror comparison honours the same declarations: a declared
// lenient field (and its children) may be absent from the snapshot; nothing
// else may, and a manifest declaration never reaches it.
func TestEncoderMirrorHonoursDeclarations(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	got := map[string]siteLimit{"fight.raid": rules["fight.raid"], "fight.raid.newOptional": {Kind: "object"}, "fight.raid.newOptional.child": {Kind: "boolean"}, "fight.raid.typo": {Kind: "boolean"}, "manifest.newKey": {Kind: "boolean"}}
	declared, _ := siteDeclarationProblems(rules, []newOptionalField{
		{Path: "fight.raid.newOptional", Kind: "fight", SinceAppVersion: "1.9.5", Note: "synthetic"},
		{Path: "manifest.newKey", Kind: "manifest", SinceAppVersion: "1.9.5", Note: "synthetic"},
	}, map[string]bool{"fight.raid.newOptional": true, "manifest.newKey": true})
	absent := encoderFieldsAbsentFromSite(rules, got, declared)
	if strings.Join(absent, ",") != "fight.raid.typo,manifest.newKey" {
		t.Fatalf("absent encoder fields = %q", absent)
	}
}

func TestSiteSchemaGuardInputsMustExist(t *testing.T) {
	dir := t.TempDir()
	if _, err := loadSiteSnapshot(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing site snapshot accepted")
	}
	if _, err := loadNewOptionalFields(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing declaration file accepted")
	}
	for name, body := range map[string]string{
		"null":    "null\n",
		"object":  "{}\n",
		"unknown": `[{"path":"fight.raid.x","kind":"fight","sinceAppVersion":"1.9.5","note":"n","extra":1}]`,
		"two":     "[] []\n",
	} {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := loadNewOptionalFields(path); err == nil {
			t.Fatalf("%s declaration file accepted", name)
		}
	}
	if fields, err := loadNewOptionalFields(newOptionalFieldsPath); err != nil || fields == nil {
		t.Fatalf("checked-in declarations unreadable: %v", err)
	}
}
