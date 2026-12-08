package browse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The site's browse and fight readers ignore unknown keys, so a misspelt or
// undeclared key in those files would be dropped without an error. The app
// side therefore fails closed: every key path the writer emits must be known
// to the pinned site snapshot, or be declared in newOptionalFieldsPath. The
// upload manifest and the night file stay strict on the site; their unknown
// keys always fail, with no allowlist escape.
const newOptionalFieldsPath = "testdata/site-schema/new-optional-fields.json"

type newOptionalField struct {
	Path            string `json:"path"`
	Kind            string `json:"kind"`
	SinceAppVersion string `json:"sinceAppVersion"`
	Note            string `json:"note"`
}

// File kinds whose site reader drops unknown keys. Every other kind,
// including the upload manifest and the night file, is read strictly.
var siteLenientKinds = map[string]bool{"browse": true, "fight": true}

func siteReaderStrict(kind string) bool { return !siteLenientKinds[kind] }

var appVersionPattern = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)

// A missing or malformed declaration file is an error, never an empty list.
func loadNewOptionalFields(path string) ([]newOptionalField, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var fields []newOptionalField
	if err := d.Decode(&fields); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if fields == nil {
		return nil, fmt.Errorf("%s: want a JSON array", path)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("%s: expected exactly one JSON value", path)
	}
	return fields, nil
}

func readNewOptionalFields(t testing.TB) []newOptionalField {
	t.Helper()
	fields, err := loadNewOptionalFields(newOptionalFieldsPath)
	if err != nil {
		t.Fatal("site schema declarations:", err)
	}
	return fields
}

func siteKeyRoot(path string) string { return strings.SplitN(path, ".", 2)[0] }

// siteAllowedPaths returns the checked-in declarations that pass every check
// of siteDeclarationProblems. Only these relax the pack checker and the encoder
// mirror; an invalid entry relaxes nothing, and TestSiteSchemaKnowsEveryEmittedKey
// reports it.
func siteAllowedPaths(t *testing.T) map[string]bool {
	t.Helper()
	return siteAllowedPathsFrom(t, readSiteSnapshot(t).Rules, newOptionalFieldsPath, func() map[string]bool { return siteEmittedCorpus(t).emitted })
}

// siteAllowedPathsFrom validates the declaration file at path against the
// snapshot rules and the emitted key paths (computed only when the file
// declares something).
func siteAllowedPathsFrom(t *testing.T, rules map[string]siteLimit, path string, emitted func() map[string]bool) map[string]bool {
	t.Helper()
	declared, err := loadNewOptionalFields(path)
	if err != nil {
		t.Fatal("site schema declarations:", err)
	}
	if len(declared) == 0 {
		return map[string]bool{}
	}
	allowed, _ := siteDeclarationProblems(rules, declared, emitted())
	return allowed
}

// A declaration covers its key and everything nested below it, including the
// key's own array items ("path[]").
func siteDeclarationCovers(declared map[string]bool, path string) bool {
	for p := path; ; {
		for strings.HasSuffix(p, "[]") {
			p = strings.TrimSuffix(p, "[]")
		}
		if declared[p] {
			return true
		}
		i := strings.LastIndex(p, ".")
		if i < 0 {
			return false
		}
		p = p[:i]
	}
}

// siteParentPath returns the object path holding the final key of path.
func siteParentPath(path string) string {
	i := strings.LastIndex(path, ".")
	if i < 0 {
		return ""
	}
	return path[:i]
}

// collectSiteKeyPaths records every object key path in an emitted JSON value,
// using the snapshot's notation (".key" for fields, "[]" for array items). A
// key holding path syntax is recorded as siteKeySegment quotes it, so it never
// reads as the nested path its text spells.
func collectSiteKeyPaths(out map[string]bool, path string, value any) {
	switch v := value.(type) {
	case map[string]any:
		for key, child := range v {
			childPath := path + "." + siteKeySegment(key)
			out[childPath] = true
			collectSiteKeyPaths(out, childPath, child)
		}
	case []any:
		for _, child := range v {
			collectSiteKeyPaths(out, path+"[]", child)
		}
	}
}

// sitePathSyntax holds the characters of the snapshot's path notation, plus
// the quote that marks a quoted segment.
const sitePathSyntax = `.[]"`

// siteKeySegment returns key as one path segment. A key holding '.', '[', ']'
// or '"' is quoted, with '.', '[' and ']' escaped, so the segment has no path
// syntax of its own: no snapshot path and no valid declaration names it.
func siteKeySegment(key string) string {
	if !strings.ContainsAny(key, sitePathSyntax) {
		return key
	}
	return strings.NewReplacer(".", `\u002e`, "[", `\u005b`, "]", `\u005d`).Replace(strconv.Quote(key))
}

// siteQuotedSegment reports whether path holds a segment siteKeySegment quoted.
func siteQuotedSegment(path string) bool { return strings.Contains(path, `"`) }

// siteQuotedKey returns the literal key of the outermost quoted segment of path.
func siteQuotedKey(path string) string {
	for _, seg := range strings.Split(path, ".") {
		if key, err := strconv.Unquote(strings.TrimRight(seg, "[]")); err == nil {
			return key
		}
	}
	return path
}

// siteDeclarationProblems validates declarations. allowed holds exactly the
// paths that pass every check; problems has one line per rejected entry
// (duplicate, strictly read or uncovered kind, kind mismatch, missing
// version/note, names a key holding path syntax, known to the snapshot, not
// emitted, parent not a snapshot object). A duplicated path is rejected
// entirely.
func siteDeclarationProblems(rules map[string]siteLimit, declared []newOptionalField, emitted map[string]bool) (allowed map[string]bool, problems []string) {
	allowed = map[string]bool{}
	count := map[string]int{}
	for _, d := range declared {
		count[d.Path]++
	}
	reported := map[string]bool{}
	for _, d := range declared {
		root := siteKeyRoot(d.Path)
		_, known := rules[d.Path]
		switch {
		case count[d.Path] > 1:
			if !reported[d.Path] {
				problems = append(problems, fmt.Sprintf("%s: declared more than once in %s", d.Path, newOptionalFieldsPath))
			}
			reported[d.Path] = true
		case siteReaderStrict(d.Kind) && (d.Kind == "manifest" || d.Kind == "night"):
			problems = append(problems, fmt.Sprintf("%s: kind %q is read strictly by the site (unknown keys are refused); no allowlist escape, remove the declaration and fix the writer", d.Path, d.Kind))
		case siteReaderStrict(d.Kind):
			problems = append(problems, fmt.Sprintf("%s: kind %q is not a file whose wire shape the site snapshot covers; only browse and fight fields can be declared", d.Path, d.Kind))
		case root != d.Kind || root == d.Path:
			problems = append(problems, fmt.Sprintf("%s: kind %q does not match the path's file kind %q, or names no key", d.Path, d.Kind, root))
		case !appVersionPattern.MatchString(d.SinceAppVersion) || strings.TrimSpace(d.Note) == "":
			problems = append(problems, fmt.Sprintf("%s: declaration needs sinceAppVersion (x.y.z) and a note", d.Path))
		case siteQuotedSegment(d.Path):
			problems = append(problems, fmt.Sprintf("%s: names a key holding '.', '[' or ']', which cannot be declared; rename the key", d.Path))
		case known:
			problems = append(problems, fmt.Sprintf("%s: stale declaration, the site snapshot already knows this field; remove it from %s", d.Path, newOptionalFieldsPath))
		case !emitted[d.Path]:
			problems = append(problems, fmt.Sprintf("%s: stale declaration, no synthetic fixture or golden emits this field; remove it from %s (or add a fixture that emits it)", d.Path, newOptionalFieldsPath))
		case rules[siteParentPath(d.Path)].Kind != "object":
			problems = append(problems, fmt.Sprintf("%s: parent %s is not a site snapshot object; declare the outermost unknown key only", d.Path, siteParentPath(d.Path)))
		default:
			allowed[d.Path] = true
		}
	}
	return allowed, problems
}

// siteSchemaKeyProblems returns one line per emitted key path the site
// snapshot does not know (and no valid declaration covers), and one per
// declaration that is stale, malformed, or names a strictly read file.
func siteSchemaKeyProblems(rules map[string]siteLimit, declared []newOptionalField, emitted map[string]bool) []string {
	allowed, problems := siteDeclarationProblems(rules, declared, emitted)
	paths := make([]string, 0, len(emitted))
	for path := range emitted {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		if _, known := rules[path]; known || siteDeclarationCovers(allowed, path) {
			continue
		}
		if siteQuotedSegment(path) {
			problems = append(problems, fmt.Sprintf("%s: emitted key %q holds '.', '[' or ']', which the snapshot's path notation reads as nesting; no declaration can excuse it: rename the key", path, siteQuotedKey(path)))
		} else if siteReaderStrict(siteKeyRoot(path)) {
			problems = append(problems, fmt.Sprintf("%s: emitted key unknown to the site snapshot; the site reads %s strictly and refuses unknown keys, no allowlist escape: fix the writer", path, siteKeyRoot(path)))
		} else {
			problems = append(problems, fmt.Sprintf("%s: emitted key unknown to the site snapshot; the site reader would silently drop it. Fix a misspelt key, or declare an agreed optional field in %s", path, newOptionalFieldsPath))
		}
	}
	return problems
}

type siteFile struct {
	kind string
	raw  []byte
}

// sitePackFiles splits a pack into the file kinds the snapshot covers. Extra
// parts are returned separately: the snapshot holds only their count
// projections, not their wire shape.
func sitePackFiles(manifest []byte, parts [][]byte) (files []siteFile, extras int, err error) {
	var m struct {
		Fights []json.RawMessage `json:"fights"`
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return nil, 0, err
	}
	if len(parts) < 1+len(m.Fights) {
		return nil, 0, fmt.Errorf("pack has %d parts for %d fights", len(parts), len(m.Fights))
	}
	files = append(files, siteFile{"manifest", manifest}, siteFile{"browse", parts[0]})
	for _, raw := range parts[1 : 1+len(m.Fights)] {
		files = append(files, siteFile{"fight", raw})
	}
	return files, len(parts) - 1 - len(m.Fights), nil
}
