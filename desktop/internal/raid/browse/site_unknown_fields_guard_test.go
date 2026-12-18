package browse

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// writerGate is one reader-readiness gate of the writer. set turns it on the
// way production would (browse and night flags together). adds is exactly the
// key paths a format-2 gate-on encode of the corpus adds versus gate off.
// production reads the gate's production switch; shipped records its value.
type writerGate struct {
	name       string
	set        func(*Input)
	adds       []string
	production func() bool
	shipped    bool
	// nightFileOnly marks a gate whose keys live only in the night file
	// (result.Encode), never in a browse pack: gate-on pack output must add no
	// key path at all.
	nightFileOnly bool
}

// writerReadinessGates lists every reader-readiness gate on this branch; the
// guard corpus encodes each one on, and all of them on together. Keys behind a
// gate are appended after validateWire, so schema.json never sees them.
// TestEveryReadinessGateIsWalked fails on an Include* switch of browse.Input or
// result.Input missing here, TestReadinessGatesAddWalkedKeys on a gate that
// adds no key or other keys than adds, and TestProductionReadinessGatesAreRecorded
// on a production switch flip that this table does not record.
var writerReadinessGates = []writerGate{
	{
		name: "IncludeSpecs",
		set:  func(in *Input) { in.IncludeSpecs, in.Result.IncludeSpecs = true, true },
		adds: []string{"browse.players[].specs", "fight.players[].baselineEntries", "fight.players[].outputBaseline", "fight.players[].spec"},
		// The desktop pack and night writers set it from result.SpecsReaderReady.
		production: func() bool { return result.SpecsReaderReady },
		shipped:    true,
	},
	{
		name: "IncludeFightTime",
		set:  func(in *Input) { in.IncludeFightTime = true },
		adds: []string{"browse.fights[].fightTimeMs"},
		// No production switch: the desktop pack builder never sets IncludeFightTime.
		production: func() bool { return false },
	},
	{
		name:       "IncludeCoverageDetail",
		set:        func(in *Input) { in.IncludeCoverageDetail, in.Result.IncludeCoverageDetail = true, true },
		adds:       []string{"browse.players[].excludedParts", "browse.players[].unrankedReason"},
		production: func() bool { return result.CoverageDetailReady },
		shipped:    true,
	},
	{
		name: "IncludeAbsorbs",
		set:  func(in *Input) { in.IncludeAbsorbs = true },
		adds: []string{"fight.players[].abilities.absorbs", "fight.players[].absorbs", "fight.skippedAbsorbs", "fight.unattributedAbsorbs"},
		// The desktop pack builder sets it from score.AbsorbsReaderReady.
		production: func() bool { return score.AbsorbsReaderReady },
	},
	{
		// 1.9.12 part reasons (D1/D2): players[name].partReasons and
		// players[name].night.noRankCause in the night file only; browse packs
		// carry neither (spec SPEC-1.9.12-part-reasons.md, REJECTED: browse packs).
		name:          "IncludePartReasons",
		set:           func(in *Input) { in.Result.IncludePartReasons = true },
		production:    func() bool { return result.PartReasonsReady },
		nightFileOnly: true,
	},
	{
		// 1.10.6 A10: players[name].mana (healer mana part) in the night file only.
		name:          "IncludeMana",
		set:           func(in *Input) { in.Result.IncludeMana = true },
		production:    func() bool { return result.ManaReaderReady },
		shipped:       true, // 1.10.6 COMPILED D10: site main 1080824 (#127) accepts it
		nightFileOnly: true,
	},
	{
		// 1.10.6 A10: the night file's top-level nightMode (Kills-only nights) only.
		name:          "IncludeNightMode",
		set:           func(in *Input) { in.Result.IncludeNightMode = true },
		production:    func() bool { return result.NightModeReaderReady },
		shipped:       true, // 1.10.6 COMPILED D10: site main 1080824 (#127) accepts it
		nightFileOnly: true,
	},
	{
		// 1.10.6 A10: players[name].breakdown (per-part points) in the night file only.
		name: "IncludeBreakdown",
		set: func(in *Input) {
			in.Result.IncludeBreakdown, in.Result.Breakdowns = true, unmeasuredBreakdowns(in.Result)
		},
		production:    func() bool { return result.BreakdownReady },
		nightFileOnly: true,
	},
}

// unmeasuredBreakdowns gives every night-roster player a valid dps breakdown
// (five rows, nothing measured): result.Encode refuses a roster player without
// one when IncludeBreakdown is on.
func unmeasuredBreakdowns(in result.Input) map[string]result.Breakdown {
	out := map[string]result.Breakdown{}
	for _, p := range in.NightRoster() {
		b := result.Breakdown{Role: "dps"}
		for _, part := range result.BreakdownParts()[:5] {
			b.Parts = append(b.Parts, result.BreakdownPart{Part: part, State: "notMeasured"})
		}
		out[p.ID] = b
	}
	return out
}

const gatesOff, allGates = "off", "all"

// siteCorpusConfigs returns gate off, each gate alone, and every gate on.
func siteCorpusConfigs() []writerGate {
	configs := []writerGate{{name: gatesOff, set: func(*Input) {}}}
	configs = append(configs, writerReadinessGates...)
	return append(configs, writerGate{name: allGates, set: func(in *Input) {
		for _, g := range writerReadinessGates {
			g.set(in)
		}
	}})
}

// externalBaselineInput carries an external output baseline with an entry
// count, the only source of fight.players[].baselineEntries.
func externalBaselineInput(t *testing.T) Input {
	t.Helper()
	in := sample(t)
	f := in.Result.Fights[0]
	p := f.Players[0]
	part := model.Part{Name: "output", Tenths: model.Some(700), Coverage: 100, Baseline: "external:forever-logs:2026-01-02", BaselineEntries: model.Some(15), Evidence: model.Evidence{Text: "Synthetic measured output", Counts: map[string]int64{}}}
	in.Result.Scores = []model.NightScore{{PlayerID: p.ID, Fights: []model.FightScore{{PlayerID: p.ID, FightID: f.ID, Role: "dps", Parts: []model.Part{part}}}}}
	rebind(t, &in)
	return in
}

type siteCorpus struct {
	emitted map[string]bool            // every key path walked
	config  map[string]map[string]bool // fresh writer output by "f<format>/<config>"
	files   int
	extras  int
	// Site snapshot violations in gate-on format-2 output (gate-off output is
	// checked by the writer tests).
	valueProblems []string
}

var siteCorpusMemo *siteCorpus // set only after a complete walk

// siteEmittedCorpus walks every committed synthetic golden/fixture pack and
// fresh writer output (sample, R10, an external-baseline night, a multi-spec
// night, a kill with a boss death line and 64 randomized seeds) under every siteCorpusConfigs entry, and
// returns each emitted key path, rooted at its file kind (manifest, browse,
// fight). Format 2 encodes every input; format 1 all but the seeds and the kill
// (they carry tail deaths, which format 1 refuses).
func siteEmittedCorpus(t *testing.T) *siteCorpus {
	t.Helper()
	if siteCorpusMemo != nil {
		return siteCorpusMemo
	}
	c := &siteCorpus{emitted: map[string]bool{}, config: map[string]map[string]bool{}}
	add := func(label string, manifest []byte, parts [][]byte, into map[string]bool) []siteFile {
		t.Helper()
		kinds, x, err := sitePackFiles(manifest, parts)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		c.extras += x
		for _, f := range kinds {
			value, err := snapshotJSON(f.raw)
			if err != nil {
				t.Fatalf("%s %s: %v", label, f.kind, err)
			}
			collectSiteKeyPaths(c.emitted, f.kind, value)
			if into != nil {
				collectSiteKeyPaths(into, f.kind, value)
			}
			c.files++
		}
		return kinds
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
		add(dir, manifest, parts, nil)
	}
	type corpusInput struct {
		label   string
		in      Input
		format1 bool
	}
	// A kill with a retained boss death line is the only source of
	// browse.fights[].fightTimeMs; it carries a tail death, which format 1 refuses.
	kill, _ := killInput(t, 18000, 1)
	inputs := []corpusInput{{"sample", sample(t), true}, {"r10", goldenInput(t), true}, {"external-baseline", externalBaselineInput(t), true}, {"multi-spec", multiSpecInput(t), true}, {"fight-time-kill", kill, false}}
	for seed := int64(1); seed <= 64; seed++ {
		inputs = append(inputs, corpusInput{fmt.Sprintf("seed-%d", seed), randomSchemaInput(t, seed), false})
	}
	type gatedFile struct {
		label string
		siteFile
	}
	var gated []gatedFile
	for _, format := range []int{1, 2} {
		for _, config := range siteCorpusConfigs() {
			name := fmt.Sprintf("f%d/%s", format, config.name)
			c.config[name] = map[string]bool{}
			for _, x := range inputs {
				if format == 1 && !x.format1 {
					continue
				}
				in := x.in
				in.FormatVersion = format
				config.set(&in)
				rebind(t, &in)
				label := x.label + " " + name
				p, err := Encode(in)
				if err != nil {
					t.Fatalf("%s: %v", label, err)
				}
				parts := make([][]byte, len(p.Parts))
				for i, part := range p.Parts {
					parts[i] = part.JSON
				}
				files := add(label, p.ManifestJSON, parts, c.config[name])
				if format != 2 || config.name == gatesOff {
					continue
				}
				for _, f := range files {
					gated = append(gated, gatedFile{label, f})
				}
			}
		}
	}
	// Declarations are validated against the complete walk before they may
	// relax the value check.
	rules := readSiteSnapshot(t).Rules
	allowed, _ := siteDeclarationProblems(rules, readNewOptionalFields(t), c.emitted)
	first, count := map[string]string{}, map[string]int{}
	for _, f := range gated {
		value, _ := snapshotJSON(f.raw)
		if err := validateSnapshotValueDeclared(rules, allowed, f.kind, value); err != nil {
			if count[err.Error()]++; first[err.Error()] == "" {
				first[err.Error()] = f.label
			}
		}
	}
	for msg, label := range first {
		c.valueProblems = append(c.valueProblems, fmt.Sprintf("%s (first in %s, %d files)", msg, label, count[msg]))
	}
	sort.Strings(c.valueProblems)
	siteCorpusMemo = c
	return c
}

func TestSiteSchemaKnowsEveryEmittedKey(t *testing.T) {
	snapshot := readSiteSnapshot(t)
	declared := readNewOptionalFields(t)
	c := siteEmittedCorpus(t)
	for _, problem := range siteSchemaKeyProblems(snapshot.Rules, declared, c.emitted) {
		t.Error(problem)
	}
	for _, problem := range c.valueProblems {
		t.Error("gate-on output violates the site snapshot:", problem)
	}
	if len(c.emitted) == 0 || c.files == 0 {
		t.Fatal("no emitted key paths walked")
	}
	t.Logf("walked %d emitted key paths in %d manifest/browse/fight files (gates off, each of %d readiness gates on, all on; formats 1 and 2) against site %s; %d declared new optional fields", len(c.emitted), c.files, len(writerReadinessGates), snapshot.SourceCommit, len(declared))
	t.Logf("%d extra parts not key-checked: the snapshot holds only their count projections, not their wire shape", c.extras)
}

// addedKeys returns the sorted paths in on that off lacks.
func addedKeys(on, off map[string]bool) []string {
	var added []string
	for path := range on {
		if !off[path] {
			added = append(added, path)
		}
	}
	sort.Strings(added)
	return added
}

// Each readiness gate must add key paths to the walked corpus, exactly the
// ones its row records; otherwise the guard silently stops seeing them.
func TestReadinessGatesAddWalkedKeys(t *testing.T) {
	c := siteEmittedCorpus(t)
	var union []string
	for _, g := range writerReadinessGates {
		want := append([]string(nil), g.adds...)
		sort.Strings(want)
		union = append(union, want...)
		added := addedKeys(c.config["f2/"+g.name], c.config["f2/"+gatesOff])
		if g.nightFileOnly {
			if len(added) != 0 || len(g.adds) != 0 {
				t.Errorf("%s: night-file-only gate adds pack key paths %q (row %q)", g.name, added, g.adds)
			}
			continue
		}
		if len(added) == 0 {
			t.Errorf("%s: gate-on encode adds zero key paths versus gate off; the guard corpus no longer exercises this gate", g.name)
			continue
		}
		if !reflect.DeepEqual(added, want) {
			t.Errorf("%s: gate-on encode adds %q, writerReadinessGates records %q", g.name, added, want)
		}
		for _, path := range addedKeys(c.config["f1/"+g.name], c.config["f1/"+gatesOff]) {
			if !slices.Contains(want, path) {
				t.Errorf("%s: format 1 gate-on encode adds %s, not recorded for the gate", g.name, path)
			}
		}
		t.Logf("%s adds %q", g.name, added)
	}
	sort.Strings(union)
	if all := addedKeys(c.config["f2/"+allGates], c.config["f2/"+gatesOff]); !reflect.DeepEqual(all, union) {
		t.Errorf("all gates on adds %q, want the union %q", all, union)
	}
	for path, gate := range siteFieldsBeyondMirror {
		if gate == siteFieldNotEmitted {
			if c.emitted[path] {
				t.Errorf("%s: listed as %s in siteFieldsBeyondMirror, but the corpus emits it", path, siteFieldNotEmitted)
			}
			continue
		}
		i := slices.IndexFunc(writerReadinessGates, func(g writerGate) bool { return g.name == gate })
		if i < 0 || !slices.Contains(writerReadinessGates[i].adds, path) {
			t.Errorf("%s: siteFieldsBeyondMirror names gate %q, which does not add this key", path, gate)
		}
	}
}

// Every Include* switch of the writer's inputs is a reader-readiness gate and
// must have a writerReadinessGates row, so a new gate's keys are walked too.
func TestEveryReadinessGateIsWalked(t *testing.T) {
	switches := map[string]bool{}
	for _, typ := range []reflect.Type{reflect.TypeFor[Input](), reflect.TypeFor[result.Input]()} {
		for i := 0; i < typ.NumField(); i++ {
			if f := typ.Field(i); f.Type.Kind() == reflect.Bool && strings.HasPrefix(f.Name, "Include") {
				switches[typ.String()+"."+f.Name] = false
			}
		}
	}
	if len(switches) == 0 {
		t.Fatal("no Include* readiness switch found")
	}
	for _, g := range writerReadinessGates {
		var in Input
		g.set(&in)
		set := 0
		for _, v := range []reflect.Value{reflect.ValueOf(in), reflect.ValueOf(in.Result)} {
			for i := 0; i < v.NumField(); i++ {
				name := v.Type().String() + "." + v.Type().Field(i).Name
				if _, ok := switches[name]; ok && v.Field(i).Bool() {
					switches[name] = true
					set++
				}
			}
		}
		if set == 0 {
			t.Errorf("%s: gate row sets no Include* switch", g.name)
		}
	}
	for name, walked := range switches {
		if !walked {
			t.Errorf("%s: readiness switch has no writerReadinessGates row; the guard corpus never walks its keys", name)
		}
	}
	t.Logf("%d readiness switches covered by %d gates", len(switches), len(writerReadinessGates))
}

// A production gate flip must update its row, so the change states what the
// flip ships; a gate on in production may only add keys the site knows.
func TestProductionReadinessGatesAreRecorded(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	for _, g := range writerReadinessGates {
		on := g.production()
		if on != g.shipped {
			t.Errorf("%s: production switch is %v but writerReadinessGates records shipped=%v; the flip ships %q: update the row", g.name, on, g.shipped, g.adds)
		}
		if !on {
			continue
		}
		for _, path := range g.adds {
			if _, known := rules[path]; !known {
				t.Errorf("%s: on in production, but the site snapshot does not know %s; the site would drop it", g.name, path)
			}
		}
	}
}

// injectedFight returns the R10 golden's first fight, without the really
// declared fields (see siteRealInputs), with extra keys added under fight.raid.
func injectedFight(t *testing.T, keys ...string) map[string]any {
	t.Helper()
	fight := baselineR10File(t, "001.json", "fight")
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
	err := validateSnapshotValueDeclared(rules, siteReal.allowed(t), "fight", typo)
	if err == nil || !strings.HasPrefix(err.Error(), "fight.raid.damageTakn:") {
		t.Fatalf("pack checker error = %v, want the typo's path", err)
	}
	// A misspelt key nested in an array item of the browse file.
	value := baselineR10File(t, "000.json", "browse")
	player := value["players"].([]any)[0].(map[string]any)
	player["clas"] = player["class"]
	requireProblem(t, siteSchemaKeyProblems(rules, nil, keyPaths("browse", value)), "browse.players[].clas", "silently drop")
}

// Review point 2 at b9c8baa: a literal key holding '.', '[' or ']' must not
// resolve as the nested path its text spells. A fight-slice root key named
// "raid.damage" is not fight.raid.damage, and a declared path cannot excuse it.
func TestSiteSchemaGuardRefusesPathSyntaxKeys(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	for _, tc := range []struct {
		kind, file, key string
		parent          func(map[string]any) map[string]any
	}{
		{"fight", "001.json", "raid.damage", func(v map[string]any) map[string]any { return v }},
		{"fight", "001.json", "damage[]", func(v map[string]any) map[string]any { return v["raid"].(map[string]any) }},
		{"browse", "000.json", "players[].class", func(v map[string]any) map[string]any { return v }},
		{"browse", "000.json", "fights[]", func(v map[string]any) map[string]any { return v }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			value := baselineR10File(t, tc.file, tc.kind)
			tc.parent(value)[tc.key] = []any{}
			problems := siteSchemaKeyProblems(rules, nil, keyPaths(tc.kind, value))
			if len(problems) != 1 || !strings.Contains(problems[0], fmt.Sprintf("%q", tc.key)) {
				t.Fatalf("literal key %q: want exactly one problem naming it, got %q", tc.key, problems)
			}
		})
	}
	// The pack checker refuses such a key even where its text spells a
	// declared path.
	fight := baselineR10File(t, "001.json", "fight")
	fight["raid.zzNew"] = json.Number("7")
	declared := map[string]bool{"fight.raid.zzNew": true}
	if err := validateSnapshotValueDeclared(rules, declared, "fight", fight); err == nil || !strings.Contains(err.Error(), "raid.zzNew") {
		t.Fatalf("pack checker error = %v, want the literal key raid.zzNew refused", err)
	}
	// Nor can the key be declared itself.
	emitted := keyPaths("fight", fight)
	var path string
	for p := range emitted {
		if strings.Contains(p, "zzNew") {
			path = p
		}
	}
	problems := siteSchemaKeyProblems(rules, []newOptionalField{{Path: path, Kind: "fight", SinceAppVersion: "1.9.5", Note: "synthetic"}}, emitted)
	if len(problems) != 2 {
		t.Fatalf("declared literal key %q: want the declaration and the key refused, got %q", path, problems)
	}
	// Inside a declared subtree any key is accepted unchecked, as documented.
	inside := baselineR10File(t, "001.json", "fight")
	inside["raid"].(map[string]any)["zzNew"] = map[string]any{"a.b": 1, "c[]": 2}
	if problems := siteSchemaKeyProblems(rules, []newOptionalField{{Path: "fight.raid.zzNew", Kind: "fight", SinceAppVersion: "1.9.5", Note: "synthetic"}}, keyPaths("fight", inside)); len(problems) != 0 {
		t.Fatalf("keys inside a declared subtree reported: %q", problems)
	}
}

func TestSiteSchemaStrictFilesHaveNoAllowlistEscape(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	manifest := baselineR10File(t, "manifest.json", "manifest")
	manifest["totalByte"] = manifest["totalBytes"]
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
