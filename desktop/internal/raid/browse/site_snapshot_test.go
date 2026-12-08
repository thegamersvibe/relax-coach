package browse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// These are independently generated Zod limits, not a second copy of wireRule.
// The snapshot covers field shape/limits; custom reader callbacks require Node.
type siteLimit struct {
	Kind     string   `json:"kind"`
	Nullable bool     `json:"nullable,omitempty"`
	Optional bool     `json:"optional,omitempty"`
	Min      *int64   `json:"min,omitempty"`
	Max      *int64   `json:"max,omitempty"`
	Enum     []string `json:"enum,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	Fields   []string `json:"fields,omitempty"`
}
type siteSnapshot struct {
	SourceCommit string               `json:"sourceCommit"`
	ZodVersion   string               `json:"zodVersion"`
	SourceSHA256 map[string]string    `json:"sourceSHA256"`
	Rules        map[string]siteLimit `json:"rules"`
}

const siteSnapshotPath = "testdata/site-schema.snapshot.json"

// A missing or unreadable snapshot is an error, never a skipped check.
func loadSiteSnapshot(path string) (siteSnapshot, error) {
	var snapshot siteSnapshot
	raw, err := os.ReadFile(path)
	if err != nil {
		return snapshot, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&snapshot); err != nil {
		return snapshot, err
	}
	if snapshot.SourceCommit != "494507be6b9c882adbe5b5cbf6d45b44d0b145a0" || snapshot.ZodVersion == "" || len(snapshot.SourceSHA256) < 4 || len(snapshot.Rules) == 0 {
		return snapshot, fmt.Errorf("missing or unexpected site snapshot provenance")
	}
	return snapshot, nil
}

func readSiteSnapshot(t *testing.T) siteSnapshot {
	t.Helper()
	snapshot, err := loadSiteSnapshot(siteSnapshotPath)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

// Expand the encoder's references to the same field paths as the independent
// snapshot. Compare effective constraints, including optional/nullable flags.
func encoderSiteLimits(rules map[string]wireRule) map[string]siteLimit {
	out := map[string]siteLimit{}
	var walk func(wireRule, string)
	walk = func(r wireRule, path string) {
		s := siteLimit{}
		for {
			s.Nullable = s.Nullable || r.Nullable
			s.Optional = s.Optional || r.Optional
			if r.Ref == "" {
				break
			}
			r = rules[r.Ref]
		}
		s.Kind, s.Min, s.Max = r.Kind, r.Min, r.Max
		lo, hi := int64(0), int64(9007199254740991)
		switch r.Kind {
		case "integer":
			if s.Min == nil {
				s.Min = &lo
			}
			if s.Max == nil {
				s.Max = &hi
			}
		case "string":
			if len(r.Enum) != 0 {
				s.Enum = append([]string(nil), r.Enum...)
				sort.Strings(s.Enum)
			} else {
				lo, hi = 1, 256 // validText's UTF-16 bounds
				if s.Min == nil {
					s.Min = &lo
				}
				if s.Max == nil {
					s.Max = &hi
				}
			}
		case "hash":
			s.Kind, s.Pattern = "string", "^[a-f0-9]{64}$"
		case "fightId":
			s.Kind, s.Pattern = "string", fightIDPattern.String()
		case "array":
			if s.Min == nil {
				s.Min = &lo
			}
			walk(*r.Items, path+"[]")
		case "object":
			for key, child := range r.Fields {
				s.Fields = append(s.Fields, key)
				walk(child, path+"."+key)
			}
			sort.Strings(s.Fields)
		}
		out[path] = s
	}
	for _, name := range []string{"browse", "fight", "manifest"} {
		walk(rules[name], name)
	}
	for name, rule := range rules {
		if strings.HasSuffix(name, "Limits") {
			walk(rule, name)
		}
	}
	return out
}

// Count projections the pinned site commit carries for extra lanes. Each must
// exist in the snapshot. A listed root is compared exactly once its writer's
// mirror is in schema.json and skipped (logged) before then; any other site
// root, including an unlisted projection, must match the encoder.
var siteExtraProjections = map[string]bool{"aurasLimits": true, "eventsLimits": true, "gearLimits": true, "positionsLimits": true}

func TestSiteSchemaSnapshotMatchesEncoder(t *testing.T) {
	checkSiteSchemaSnapshot(t)
}

func checkSiteSchemaSnapshot(t *testing.T) {
	t.Helper()
	snapshot := readSiteSnapshot(t)
	var rules map[string]wireRule
	if err := json.Unmarshal(siteReal.schema, &rules); err != nil {
		t.Fatal(err)
	}
	for root := range siteExtraProjections {
		if _, ok := snapshot.Rules[root]; !ok {
			t.Errorf("%s: listed extra projection absent from site snapshot", root)
		} else if _, ok := rules[root]; !ok {
			t.Logf("%s: no writer mirror in this tree; projection not compared", root)
		}
	}
	for _, problem := range siteMirrorProblems(snapshot.Rules, rules, siteReal.allowed(t), siteFieldsBeyondMirror) {
		t.Error(problem)
	}
	t.Logf("compared %d site schema nodes at %s (no Node required); %d site fields beyond the encoder mirror", len(snapshot.Rules), snapshot.SourceCommit, len(siteFieldsBeyondMirror))
}

// siteFieldNotEmitted marks a siteFieldsBeyondMirror entry the writer never
// emits, behind any gate.
const siteFieldNotEmitted = "not emitted by the writer"

// Site snapshot fields that the encoder mirror (schema.json) does not carry.
// Each must be optional on the site. The value names the writerReadinessGates
// gate whose gate-on encode adds the key (it is appended after validateWire),
// or siteFieldNotEmitted. The mirror comparison skips exactly these site
// fields; every other site field must match the encoder.
var siteFieldsBeyondMirror = map[string]string{
	"browse.fights[].fightTimeMs":     "IncludeFightTime",  // site #27
	"browse.players[].roleVaries":     siteFieldNotEmitted, // site #22
	"browse.players[].specs":          "IncludeSpecs",      // site #22
	"fight.players[].spec":            "IncludeSpecs",      // site #22
	"fight.players[].baselineEntries": "IncludeSpecs",      // site #29
	"fight.players[].outputBaseline":  "IncludeSpecs",      // site #29
	"browse.players[].excludedParts":  "IncludeCoverageDetail",
	"browse.players[].unrankedReason": "IncludeCoverageDetail",
}

// siteMirrorProblems compares the site snapshot with the encoder mirror. On
// the app side it ignores exactly the declared paths (validated entries of
// new-optional-fields.json, see siteAllowedPaths) that the snapshot lacks,
// with everything below them; on the site side exactly the beyond paths.
func siteMirrorProblems(site map[string]siteLimit, rules map[string]wireRule, declared map[string]bool, beyond map[string]string) []string {
	got := encoderSiteLimits(rules)
	beyondSet := map[string]bool{}
	for path := range beyond {
		beyondSet[path] = true
	}
	var problems []string
	for path, want := range site {
		if root := siteKeyRoot(path); siteExtraProjections[root] && rules[root].Kind == "" {
			continue
		}
		if siteDeclarationCovers(beyondSet, path) {
			continue
		}
		have := got[path]
		have.Fields = withoutFields(have.Fields, path, func(p string) bool { _, known := site[p]; return declared[p] && !known })
		want.Fields = withoutFields(want.Fields, path, func(p string) bool { return beyondSet[p] })
		if !reflect.DeepEqual(have, want) {
			gotJSON, _ := json.Marshal(got[path])
			wantJSON, _ := json.Marshal(site[path])
			problems = append(problems, fmt.Sprintf("%s: encoder=%s site=%s", path, gotJSON, wantJSON))
		}
	}
	for _, path := range encoderFieldsAbsentFromSite(site, got, declared) {
		problems = append(problems, fmt.Sprintf("%s: encoder field absent from site snapshot", path))
	}
	for path := range beyond {
		r, known := site[path]
		_, mirrored := got[path]
		switch {
		case !known:
			problems = append(problems, fmt.Sprintf("%s: listed in siteFieldsBeyondMirror but absent from the site snapshot", path))
		case !r.Optional:
			problems = append(problems, fmt.Sprintf("%s: required by the site; the encoder mirror must carry it, it cannot be listed in siteFieldsBeyondMirror", path))
		case mirrored:
			problems = append(problems, fmt.Sprintf("%s: stale siteFieldsBeyondMirror entry, the encoder mirror carries it now", path))
		}
	}
	sort.Strings(problems)
	return problems
}

// withoutFields drops the object keys of path whose full path skip reports.
func withoutFields(fields []string, path string, skip func(string) bool) []string {
	if fields == nil {
		return nil
	}
	out := make([]string, 0, len(fields))
	for _, key := range fields {
		if !skip(path + "." + key) {
			out = append(out, key)
		}
	}
	return out
}

// Encoder paths the snapshot lacks, except fields declared in
// new-optional-fields.json for a file the site reads leniently.
func encoderFieldsAbsentFromSite(rules, got map[string]siteLimit, declared map[string]bool) []string {
	var absent []string
	for path := range got {
		if _, ok := rules[path]; !ok && !siteDeclarationCovers(declared, path) {
			absent = append(absent, path)
		}
	}
	sort.Strings(absent)
	return absent
}

func snapshotJSON(raw []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber() // No float conversion can round an unsafe integer into range.
	var value any
	if err := d.Decode(&value); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("expected exactly one JSON value")
	}
	return value, nil
}

// This test-only checker never calls validateWire, validateRule or wireInteger.
func validateSnapshotValue(rules map[string]siteLimit, path string, value any) error {
	return validateSnapshotValueDeclared(rules, nil, path, value)
}

// declared holds paths a lenient site reader ignores (new-optional-fields.json);
// pass nil for files the site reads strictly.
func validateSnapshotValueDeclared(rules map[string]siteLimit, declared map[string]bool, path string, value any) error {
	r, exists := rules[path]
	if !exists {
		return fmt.Errorf("site snapshot missing %s", path)
	}
	bad := func() error { return fmt.Errorf("%s violates site snapshot %s rule", path, r.Kind) }
	if value == nil && r.Nullable {
		return nil
	}
	bounded := func(n int64) bool { return (r.Min == nil || n >= *r.Min) && (r.Max == nil || n <= *r.Max) }
	switch r.Kind {
	case "integer":
		v, ok := value.(json.Number)
		n, err := v.Int64()
		if !ok || err != nil || !bounded(n) {
			return bad()
		}
	case "string":
		s, ok := value.(string)
		if !ok || !bounded(int64(len(utf16.Encode([]rune(s))))) {
			return bad()
		}
		if len(r.Enum) > 0 {
			i := sort.SearchStrings(r.Enum, s)
			if i == len(r.Enum) || r.Enum[i] != s {
				return bad()
			}
		}
		if r.Pattern != "" {
			match, err := regexp.MatchString(r.Pattern, s)
			if err != nil || !match {
				return bad()
			}
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return bad()
		}
	case "array":
		rows, ok := value.([]any)
		if !ok || !bounded(int64(len(rows))) {
			return bad()
		}
		for _, v := range rows {
			if err := validateSnapshotValueDeclared(rules, declared, path+"[]", v); err != nil {
				return err
			}
		}
	case "object":
		fields, ok := value.(map[string]any)
		if !ok {
			return bad()
		}
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		sort.Strings(keys) // Stable diagnostics when more than one key is unknown.
		for _, key := range keys {
			i := sort.SearchStrings(r.Fields, key)
			// A key holding path syntax never matches a declared path its text spells.
			if (i == len(r.Fields) || r.Fields[i] != key) && (!declared[path+"."+key] || strings.ContainsAny(key, sitePathSyntax)) {
				return fmt.Errorf("%s.%s: key unknown to site snapshot %s object", path, key, path)
			}
		}
		for _, key := range r.Fields {
			v, present := fields[key]
			if !present && rules[path+"."+key].Optional {
				continue
			}
			if !present {
				return fmt.Errorf("%s.%s is required by site snapshot", path, key)
			}
			if err := validateSnapshotValueDeclared(rules, declared, path+"."+key, v); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%s: unsupported site snapshot kind %q", path, r.Kind)
	}
	return nil
}

func validateSnapshotPack(t *testing.T, p Pack) {
	t.Helper()
	snapshot := readSiteSnapshot(t)
	declared := siteAllowedPaths(t)
	check := func(name string, raw []byte) any {
		t.Helper()
		value, err := snapshotJSON(raw)
		if err != nil {
			t.Fatal(err)
		}
		// declared holds browse/fight paths only: the manifest has no escape.
		if err := validateSnapshotValueDeclared(snapshot.Rules, declared, name, value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	m := check("manifest", p.ManifestJSON).(map[string]any)
	fights := len(m["fights"].([]any))
	if len(p.Parts) != 1+fights+len(m["extras"].([]any)) {
		t.Fatal("snapshot check: manifest/part inventory differs")
	}
	check("browse", p.Parts[0].JSON)
	for _, part := range p.Parts[1 : 1+fights] {
		check("fight", part.JSON)
	}
}

func TestSiteSnapshotWithoutNode(t *testing.T) {
	t.Setenv("BROWSE_SITE_ROOT", "")
	t.Setenv("PATH", t.TempDir())
	p, err := Encode(sample(t))
	if err != nil {
		t.Fatal(err)
	}
	validateSite(t, p)
}

func TestSiteSnapshotShapeChecker(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	buckets := make([]any, 301)
	for i := range buckets {
		buckets[i] = json.Number("0")
	}
	for _, tc := range []struct {
		name, path     string
		valid, invalid any
	}{
		{"text", "browse.engine", strings.Repeat("x", 256), strings.Repeat("x", 257)},
		{"UTF-16", "browse.engine", strings.Repeat("\U0001f600", 128), strings.Repeat("\U0001f600", 129)},
		{"enum", "browse.players[].class", "MAGE", "UNKNOWN_CLASS"},
		{"pattern", "browse.revision", strings.Repeat("a", 64), strings.Repeat("g", 64)},
		{"boolean", "browse.advancedLogging", true, "true"},
		{"array type", "fight.raid.damage", []any{}, "not an array"},
		{"array item", "fight.raid.damage", []any{json.Number("0")}, []any{json.Number("-1")}},
		{"array cap", "fight.raid.damage", buckets[:300], buckets},
		{"required", "browse.start", map[string]any{"timeMs": json.Number("0"), "offsetH": json.Number("0")}, map[string]any{"timeMs": json.Number("0")}},
		{"unknown", "browse.start", map[string]any{"timeMs": json.Number("0"), "offsetH": json.Number("0")}, map[string]any{"timeMs": json.Number("0"), "offsetH": json.Number("0"), "other": true}},
		{"nullable", "browse.players[].class", nil, false},
		{"non-nullable", "browse.engine", "synthetic", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateSnapshotValue(rules, tc.path, tc.valid); err != nil {
				t.Fatal("valid control", err)
			}
			if validateSnapshotValue(rules, tc.path, tc.invalid) == nil {
				t.Fatal("invalid value accepted")
			}
		})
	}
	for _, raw := range []string{`{"n":`, `{} {}`} {
		if _, err := snapshotJSON([]byte(raw)); err == nil {
			t.Fatal("malformed/multiple JSON values accepted")
		}
	}
}

func TestSiteSnapshotNumericChecker(t *testing.T) {
	rules := readSiteSnapshot(t).Rules
	count := 0
	for path, r := range rules {
		if r.Kind != "integer" {
			continue
		}
		// Keep the fixed base inventory; extra projections are also exercised
		// below and their exact fields are pinned by the parity check.
		if !strings.HasSuffix(strings.SplitN(path, ".", 2)[0], "Limits") {
			count++
		}
		t.Run(path, func(t *testing.T) {
			for _, n := range []int64{*r.Min, *r.Max} {
				if err := validateSnapshotValue(rules, path, json.Number(strconv.FormatInt(n, 10))); err != nil {
					t.Fatal("valid boundary", err)
				}
			}
			for _, v := range []any{json.Number(strconv.FormatInt(*r.Min-1, 10)), json.Number(strconv.FormatInt(*r.Max+1, 10)), json.Number("0.5"), "0", false} {
				if validateSnapshotValue(rules, path, v) == nil {
					t.Fatalf("invalid %T accepted", v)
				}
			}
		})
	}
	if count != 67 {
		t.Fatalf("base numeric snapshot inventory = %d, want 67", count)
	}
}
