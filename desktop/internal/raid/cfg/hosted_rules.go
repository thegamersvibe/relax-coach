package cfg

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// The app's reader of the officers' hosted "Raid rules" document
// (raid-prep-rules schema 1, served by GET /api/companion/raid-rules). It is
// the site reader (src/lib/companion/raidRules.ts) refusal for refusal: the
// same reasons, the same JSON paths, the same order (shape problems alone and
// first, then content), the same byte cap and list limits. A document the site
// stores is read here exactly as the site read it; the shared fixture's bad
// cases pin that. What the app then refuses on top (a ticked rule no pull can
// meet) is the normal rules loader's job, after translation (hosted_overlay.go).

//go:embed hosted-rules.json
var hostedVocabularyJSON []byte

type hostedVocabulary struct {
	About               string               `json:"about"`
	MaxBytes            int                  `json:"maxBytes"`
	Lists               map[string]int       `json:"lists"`
	Roles               []string             `json:"roles"`
	Categories          []string             `json:"categories"`
	ElixirGroups        []string             `json:"elixirGroups"`
	EnchantSlots        []string             `json:"enchantSlots"`
	SpecIDs             []string             `json:"specIds"`
	AlcoholSpellIDs     []int64              `json:"alcoholSpellIds"`
	PenaltyStep         int64                `json:"penaltyStep"`
	PenaltyMax          int64                `json:"penaltyMax"`
	NameMaxUnits        int                  `json:"nameMaxUnits"`
	MaxDepth            int                  `json:"maxDepth"`
	AvoidableEncounters []int64              `json:"avoidableEncounters"`
	AvoidableAbilities  []hostedAvoidableKey `json:"avoidableAbilities"`
}

var hostedVocab = func() hostedVocabulary {
	var v hostedVocabulary
	d := json.NewDecoder(bytes.NewReader(hostedVocabularyJSON))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil || v.MaxBytes <= 0 || v.MaxDepth <= 0 || v.NameMaxUnits <= 0 || v.PenaltyStep <= 0 {
		panic("cfg: invalid embedded hosted-rules.json")
	}
	return v
}()

// HostedRulesMaxBytes is the site's stored-body cap (RAID_RULES_MAX_BYTES).
func HostedRulesMaxBytes() int { return hostedVocab.MaxBytes }

// HostedRulesListLimits is a copy of the site's RAID_RULES_LIST_LIMITS. Only
// the open lists (catalogue, flaskOnly, raidBuffs) are checked against it; the
// closed lists are bounded by their vocabulary (no repeats, no unknown names).
func HostedRulesListLimits() map[string]int {
	out := make(map[string]int, len(hostedVocab.Lists))
	for k, v := range hostedVocab.Lists {
		out[k] = v
	}
	return out
}

// HostedRulesSpecIDs is the site's SPEC_IDS: the spec keys a document may carry.
func HostedRulesSpecIDs() []string { return slices.Clone(hostedVocab.SpecIDs) }

// HostedRulesElixirGroups is the site's ELIXIR_GROUPS.
func HostedRulesElixirGroups() []string { return slices.Clone(hostedVocab.ElixirGroups) }

// HostedRules is one document officers saved, as read.
type HostedRules struct {
	Revision        int64
	Saved           string
	Catalogue       []HostedEntry
	Roles           map[string]HostedCard // exactly the five role cards
	Specs           map[string]HostedCard // customised specs only
	RaidBuffs       []int64               // ticked class buffs, display only
	EnchantSlots    []string
	MissingPrepItem int64
	Avoidable       *HostedAvoidable // nil: no override, exactly the built-in policy
	// AvoidableDropped lists what was left out of the avoidable section, as
	// the site's save would refuse it (reason, path). One bad entry drops
	// only that entry; a section whose own shape is wrong is dropped whole.
	// Never a reason to refuse the document, except an unpaired surrogate or
	// a value deeper than maxDepth, which refuse it wherever they are. One
	// entry with two problems has two records.
	AvoidableDropped []HostedRefusal
	// avoidableDroppedEntries counts the entries left out, one per entry
	// whatever its records (a section dropped whole: each entry it carried).
	avoidableDroppedEntries int
	// Healer: the optional officer healer section (nil: built-in policy).
	Healer        *HostedHealer
	HealerDropped []HostedRefusal
	// Night: the optional officer night section (nil: built-in mix).
	Night        *HostedNight
	NightDropped []HostedRefusal

	schema    int64
	specOrder []string // the document's spec order, for the refusal order
}

// HostedEntry is one catalogue entry, keyed by its aura (spell) id.
type HostedEntry struct {
	SpellID  int64
	Name     string
	Category string
	Groups   []string // nil when absent
	Retired  bool
}

// HostedCard is one role or spec card.
type HostedCard struct {
	Flask struct {
		Required bool
		Only     []int64 // nil when absent: any flask
	}
	Elixir struct {
		Required int64 // at least this many of Only
		Only     []string
	}
	Food, WeaponBuff, OffHandBuff, PotionShown bool
}

// HostedRefusal is one site refusal: a reason code and a JSON path.
type HostedRefusal struct{ Reason, Path string }

// HostedRulesError lists the refusals, as the site does: at most
// HostedRulesMaxRefusals, then too_many_refusals.
type HostedRulesError struct{ Refusals []HostedRefusal }

func (e *HostedRulesError) Error() string {
	parts := make([]string, 0, len(e.Refusals))
	for i, r := range e.Refusals {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(e.Refusals)-i))
			break
		}
		parts = append(parts, r.Reason+" at "+r.Path)
	}
	return "hosted raid rules refused: " + strings.Join(parts, "; ")
}

// HostedRulesMaxRefusals is the site's RAID_RULES_MAX_REFUSALS: the most
// refusals one read lists. The next refusal stops the checks (nothing after it
// runs) and the list ends with one too_many_refusals at "$", so a list has at
// most HostedRulesMaxRefusals+1 entries; exactly HostedRulesMaxRefusals are
// listed without it.
const HostedRulesMaxRefusals = 50

// hostedFull stops the checks at the refusal past HostedRulesMaxRefusals.
type hostedFull struct{}

// collectHostedRefusals runs checks and lists what they refuse, in order (the
// site's collectRefusals). Any other panic in the checks is not a refusal.
func collectHostedRefusals(checks func(no func(reason, path string))) (out []HostedRefusal) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case hostedFull:
			out = append(out, HostedRefusal{"too_many_refusals", "$"})
		default:
			panic(r)
		}
	}()
	checks(func(reason, path string) {
		if len(out) == HostedRulesMaxRefusals {
			panic(hostedFull{})
		}
		out = append(out, HostedRefusal{reason, path})
	})
	return out
}

func refuseHosted(reason, path string) error {
	return &HostedRulesError{[]HostedRefusal{{reason, path}}}
}

// ReadHostedRules reads the exact downloaded bytes: UTF-8 only, no byte-order
// mark, at most HostedRulesMaxBytes.
func ReadHostedRules(raw []byte) (*HostedRules, error) {
	if len(raw) > hostedVocab.MaxBytes {
		return nil, refuseHosted("too_large", "$")
	}
	if !utf8.Valid(raw) {
		return nil, refuseHosted("not_utf8", "$")
	}
	root, err := parseHostedJSON(raw)
	if err != nil {
		return nil, err
	}
	out := collectHostedRefusals(func(no func(reason, path string)) { hostedShape(root, hostedDocumentShape, "$", no) })
	if len(out) > 0 {
		return nil, &HostedRulesError{out}
	}
	doc := hostedDocument(root)
	out = collectHostedRefusals(func(no func(reason, path string)) { hostedContent(doc, no) })
	if len(out) > 0 {
		return nil, &HostedRulesError{out}
	}
	return doc, nil
}

// ---- strict JSON (the site's parseStrictJson) ----

type hostedNode struct {
	kind  byte // 'o' object, 'a' array, 's' string, 'n' number, 'b' bool, 'z' null
	keys  []string
	vals  []*hostedNode
	items []*hostedNode
	str   string
	raw   string
	b     bool
	// bad: raw problems inside the avoidable section (a repeated key, a
	// number out of range). They drop the entry or section that holds them
	// instead of refusing the document. An unpaired surrogate or a value
	// deeper than maxDepth is not one of them: it refuses the whole document,
	// inside the section too.
	bad []HostedRefusal
	// dupItems: the items of repeated abilities/progressBosses arrays of the
	// avoidable section, which the parser does not keep; the drop count
	// still counts them (readHostedAvoidable).
	dupItems int
	// nbad: the refusals stored in bad here and below (see hostedParser.mute).
	nbad int
	// repeated: keys of this soft object given more than once. Every
	// occurrence is dropped (dropRepeated); duplicate_key already names
	// them, so the shape check does not call them missing too.
	repeated map[string]bool
}

type hostedSyntax struct{}

type hostedParser struct {
	s    []byte
	i    int
	soft bool // inside the top-level avoidable value: see hostedNode.bad
	// mute: past the point where a refusal can still be listed, refusals are
	// left out instead of stored. Each entry (and the section's own part) is
	// read by whether it has any refusal, and its refusals form one run in
	// the drop record, which keeps only the first HostedRulesMaxRefusals of
	// it plus a marker (capDropped). So once a node below an entry holds
	// more than that many, the rest of that node cannot change what is
	// dropped or what is listed; storing them would only cost memory.
	mute bool
	// list: the value being read is the section's abilities or
	// progressBosses array, whose items are entries read one by one, so its
	// own count never mutes them.
	list bool
}

// hostedMaxPath bounds a path the parser builds and stores, so a long key
// cannot make every value under it carry a copy (memory quadratic in the
// document). Longer paths are cut on a character boundary and end in "…";
// only the text of a diagnostic changes, never what is accepted or refused.
const hostedMaxPath = 256

func clipHostedPath(s string) string {
	if len(s) <= hostedMaxPath {
		return s
	}
	cut := hostedMaxPath
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

var hostedNumber = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?`)

func parseHostedJSON(raw []byte) (root *hostedNode, err error) {
	p := &hostedParser{s: raw}
	defer func() {
		switch r := recover().(type) {
		case nil:
		case hostedSyntax:
			root, err = nil, refuseHosted("invalid_json", "$")
		case *HostedRulesError:
			root, err = nil, r
		default:
			panic(r)
		}
	}()
	root = p.value("$", 0)
	p.ws()
	if p.i != len(p.s) {
		panic(hostedSyntax{})
	}
	return root, nil
}

func (p *hostedParser) ws() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func (p *hostedParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *hostedParser) next() byte {
	c := p.peek()
	p.i++
	return c
}

func (p *hostedParser) value(path string, depth int) *hostedNode {
	p.ws()
	if depth > hostedVocab.MaxDepth {
		panic(refuseHosted("too_deep", path))
	}
	switch c := p.peek(); {
	case c == '{':
		p.i++
		n := &hostedNode{kind: 'o'}
		// Below the section's entries a node's own count may mute the rest.
		canMute := p.soft && depth >= 2
		p.list = false
		seen, repeated := map[string]bool{}, map[string]bool{}
		p.ws()
		if p.peek() == '}' {
			p.i++
			return n
		}
		for {
			p.ws()
			if p.peek() != '"' {
				panic(hostedSyntax{})
			}
			key := p.string(path + ".<key>")
			field := clipHostedPath(path + "." + key)
			// The app's uniqueKeys: a key repeated after lower-casing and
			// trimming in one object is refused.
			duplicate := seen[normalized(key)]
			if duplicate && !p.soft {
				panic(refuseHosted("duplicate_key", field))
			}
			seen[normalized(key)] = true
			if duplicate {
				repeated[normalized(key)] = true
			}
			p.ws()
			if p.next() != ':' {
				panic(hostedSyntax{})
			}
			// The top-level avoidable value is read softly: a raw problem in it
			// drops only the entry or section that holds it (readHostedAvoidable).
			soft, mute := p.soft, p.mute
			p.soft = soft || depth == 0 && (key == "avoidable" || key == "healer" || key == "night")
			p.mute = mute || canMute && n.nbad > HostedRulesMaxRefusals
			p.list = p.soft && depth == 1 && (key == "abilities" || key == "progressBosses")
			v := p.value(field, depth+1)
			p.soft, p.mute, p.list = soft, mute, false
			if duplicate {
				// A node's own refusals come first in its run (hostedBad).
				if !mute && len(n.bad) <= HostedRulesMaxRefusals {
					n.bad = append(n.bad, HostedRefusal{"duplicate_key", field})
					n.nbad++
				}
				if soft && depth == 1 && (key == "abilities" || key == "progressBosses") && v.kind == 'a' {
					n.dupItems += len(v.items)
				}
			} else {
				n.keys, n.vals = append(n.keys, key), append(n.vals, v)
				n.nbad += v.nbad
			}
			p.ws()
			switch p.next() {
			case '}':
				// A repeated key in a soft section is ambiguous: every
				// occurrence is dropped (the duplicate_key refusal names
				// it), so the built-in value applies; siblings stay.
				dropRepeated(n, repeated, p.soft, depth)
				return n
			case ',':
			default:
				panic(hostedSyntax{})
			}
		}
	case c == '[':
		p.i++
		n := &hostedNode{kind: 'a'}
		canMute := p.soft && depth >= 2 && !p.list
		p.list = false
		p.ws()
		if p.peek() == ']' {
			p.i++
			return n
		}
		for {
			mute := p.mute
			p.mute = mute || canMute && n.nbad > HostedRulesMaxRefusals
			v := p.value(clipHostedPath(fmt.Sprintf("%s[%d]", path, len(n.items))), depth+1)
			p.mute = mute
			n.items, n.nbad = append(n.items, v), n.nbad+v.nbad
			p.ws()
			switch p.next() {
			case ']':
				return n
			case ',':
			default:
				panic(hostedSyntax{})
			}
		}
	case c == '"':
		return &hostedNode{kind: 's', str: p.string(path)}
	case bytes.HasPrefix(p.s[p.i:], []byte("true")):
		p.i += len("true")
		return &hostedNode{kind: 'b', b: true}
	case bytes.HasPrefix(p.s[p.i:], []byte("false")):
		p.i += len("false")
		return &hostedNode{kind: 'b'}
	case bytes.HasPrefix(p.s[p.i:], []byte("null")):
		p.i += len("null")
		return &hostedNode{kind: 'z'}
	}
	m := hostedNumber.Find(p.s[p.i:])
	if m == nil {
		panic(hostedSyntax{})
	}
	p.i += len(m)
	// Every number is also read as a float64; one that overflows is refused.
	if f, _ := strconv.ParseFloat(string(m), 64); math.IsInf(f, 0) {
		if !p.soft {
			panic(refuseHosted("number_out_of_range", path))
		}
		if p.mute {
			return &hostedNode{kind: 'n', raw: string(m)}
		}
		return &hostedNode{kind: 'n', raw: string(m), bad: []HostedRefusal{{"number_out_of_range", path}}, nbad: 1}
	}
	return &hostedNode{kind: 'n', raw: string(m)}
}

// string reads one string token as UTF-16 units, as JavaScript does, and
// refuses an unpaired surrogate (only a \u escape can make one).
func (p *hostedParser) string(path string) string {
	p.i++ // opening quote
	var units []uint16
	for {
		if p.i >= len(p.s) {
			panic(hostedSyntax{})
		}
		c := p.s[p.i]
		switch {
		case c == '"':
			p.i++
			for k := 0; k < len(units); k++ {
				if !utf16.IsSurrogate(rune(units[k])) {
					continue
				}
				// Only a high surrogate directly followed by a low one is a pair.
				if k+1 >= len(units) || utf16.DecodeRune(rune(units[k]), rune(units[k+1])) == unicode.ReplacementChar {
					panic(refuseHosted("invalid_string", path))
				}
				k++
			}
			return string(utf16.Decode(units))
		case c < 0x20:
			panic(hostedSyntax{})
		case c == '\\':
			if p.i+1 >= len(p.s) {
				panic(hostedSyntax{})
			}
			e := p.s[p.i+1]
			if e == 'u' {
				if p.i+6 > len(p.s) {
					panic(hostedSyntax{})
				}
				v, err := strconv.ParseUint(string(p.s[p.i+2:p.i+6]), 16, 16)
				if err != nil || strings.ContainsAny(string(p.s[p.i+2:p.i+6]), "+-") {
					panic(hostedSyntax{})
				}
				units = append(units, uint16(v))
				p.i += 6
				continue
			}
			esc, ok := map[byte]uint16{'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}[e]
			if !ok {
				panic(hostedSyntax{})
			}
			units = append(units, esc)
			p.i += 2
		default:
			r, size := utf8.DecodeRune(p.s[p.i:])
			units = utf16.AppendRune(units, r)
			p.i += size
		}
	}
}

// ---- shape (the site's DOCUMENT shape, with the open-list limits) ----

type hostedShapeKind int

const (
	hsInt hostedShapeKind = iota
	hsString
	hsBool
	hsArr
	hsObj
	hsMap
	hsNumber
	hsAny // anything, null included: read on its own (the avoidable section)
)

type hostedField struct {
	name     string
	shape    *hostedShapeSpec
	optional bool
}

type hostedShapeSpec struct {
	kind    hostedShapeKind
	elem    *hostedShapeSpec // arr and map values
	fields  []hostedField    // obj, in the site's order
	keys    []string         // map: allowed keys
	unknown string           // map: reason for another key
	limit   string           // arr: the open-list limit's key, "" for none
}

var (
	hostedInt    = &hostedShapeSpec{kind: hsInt}
	hostedString = &hostedShapeSpec{kind: hsString}
	hostedBool   = &hostedShapeSpec{kind: hsBool}
)

func hostedArr(elem *hostedShapeSpec, limit string) *hostedShapeSpec {
	return &hostedShapeSpec{kind: hsArr, elem: elem, limit: limit}
}

var hostedDocumentShape = func() *hostedShapeSpec {
	card := &hostedShapeSpec{kind: hsObj, fields: []hostedField{
		{"flask", &hostedShapeSpec{kind: hsObj, fields: []hostedField{{"required", hostedBool, false}, {"only", hostedArr(hostedInt, "flaskOnly"), true}}}, false},
		{"elixir", &hostedShapeSpec{kind: hsObj, fields: []hostedField{{"required", hostedInt, false}, {"only", hostedArr(hostedString, ""), false}}}, false},
		{"food", hostedBool, false}, {"weaponBuff", hostedBool, false}, {"offHandBuff", hostedBool, false}, {"potionShown", hostedBool, false},
	}}
	entry := &hostedShapeSpec{kind: hsObj, fields: []hostedField{
		{"spellId", hostedInt, false}, {"name", hostedString, false}, {"category", hostedString, false},
		{"groups", hostedArr(hostedString, ""), true}, {"retired", hostedBool, true},
	}}
	roles := &hostedShapeSpec{kind: hsObj}
	for _, r := range hostedVocab.Roles {
		roles.fields = append(roles.fields, hostedField{r, card, false})
	}
	return &hostedShapeSpec{kind: hsObj, fields: []hostedField{
		{"schema", hostedInt, false}, {"revision", hostedInt, false}, {"saved", hostedString, false},
		{"catalogue", hostedArr(entry, "catalogue"), false},
		{"roles", roles, false},
		{"specs", &hostedShapeSpec{kind: hsMap, elem: card, keys: hostedVocab.SpecIDs, unknown: "unknown_spec"}, false},
		{"raidBuffs", hostedArr(hostedInt, "raidBuffs"), false},
		{"enchants", &hostedShapeSpec{kind: hsObj, fields: []hostedField{{"slots", hostedArr(hostedString, ""), false}}}, false},
		{"penalties", &hostedShapeSpec{kind: hsObj, fields: []hostedField{{"missingPrepItem", hostedInt, false}}}, false},
		// Shape-checked on its own by readHostedAvoidable: its problems drop
		// entries, never the document.
		{"avoidable", &hostedShapeSpec{kind: hsAny}, true},
		// Read on its own by readHostedHealer (scoring 1.10.5 section 5).
		{"healer", &hostedShapeSpec{kind: hsAny}, true},
		// Read on its own by readHostedNight (scoring 1.10.5 section 12).
		{"night", &hostedShapeSpec{kind: hsAny}, true},
	}}
}()

// An int field takes an integer literal only (no fraction, no exponent) in the
// int64 range.
var hostedIntLiteral = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)

func hostedShape(n *hostedNode, s *hostedShapeSpec, path string, no func(reason, at string)) {
	if s.kind == hsAny {
		return
	}
	if n.kind == 'z' {
		no("null_value", path)
		return
	}
	switch s.kind {
	case hsString:
		if n.kind != 's' {
			no("wrong_type", path)
		}
	case hsBool:
		if n.kind != 'b' {
			no("wrong_type", path)
		}
	case hsNumber:
		if n.kind != 'n' {
			no("wrong_type", path)
		}
	case hsInt:
		if n.kind != 'n' || !hostedIntLiteral.MatchString(n.raw) {
			no("wrong_type", path)
		} else if _, err := strconv.ParseInt(n.raw, 10, 64); err != nil {
			no("wrong_type", path)
		}
	case hsArr:
		if n.kind != 'a' {
			no("wrong_type", path)
			return
		}
		// An open list over its limit is a shape problem; its items are not read.
		if s.limit != "" && len(n.items) > hostedVocab.Lists[s.limit] {
			no("too_large", path)
			return
		}
		for k, item := range n.items {
			hostedShape(item, s.elem, fmt.Sprintf("%s[%d]", path, k), no)
		}
	case hsMap:
		if n.kind != 'o' {
			no("wrong_type", path)
			return
		}
		for k, key := range n.keys {
			if !slices.Contains(s.keys, key) {
				no(s.unknown, clipHostedPath(path+"."+key))
			} else {
				hostedShape(n.vals[k], s.elem, path+"."+key, no)
			}
		}
	case hsObj:
		if n.kind != 'o' {
			no("wrong_type", path)
			return
		}
		// Keys are case sensitive: "Revision" is an unknown key, never an alias.
		for _, key := range n.keys {
			if !slices.ContainsFunc(s.fields, func(f hostedField) bool { return f.name == key }) {
				no("unknown_key", clipHostedPath(path+"."+key))
			}
		}
		for _, f := range s.fields {
			at := slices.Index(n.keys, f.name)
			if at < 0 {
				if !f.optional && !n.repeated[normalized(f.name)] {
					no("missing_key", path+"."+f.name)
				}
				continue
			}
			hostedShape(n.vals[at], f.shape, path+"."+f.name, no)
		}
	}
}

// ---- the read document (after the shape check every value has its type) ----

func (n *hostedNode) get(key string) (*hostedNode, bool) {
	at := slices.Index(n.keys, key)
	if at < 0 {
		return nil, false
	}
	return n.vals[at], true
}

func (n *hostedNode) field(key string) *hostedNode { v, _ := n.get(key); return v }
func (n *hostedNode) integer() int64               { v, _ := strconv.ParseInt(n.raw, 10, 64); return v }
func (n *hostedNode) strings() []string {
	out := make([]string, 0, len(n.items))
	for _, it := range n.items {
		out = append(out, it.str)
	}
	return out
}
func (n *hostedNode) integers() []int64 {
	out := make([]int64, 0, len(n.items))
	for _, it := range n.items {
		out = append(out, it.integer())
	}
	return out
}

func hostedCard(n *hostedNode) HostedCard {
	var c HostedCard
	flask := n.field("flask")
	c.Flask.Required = flask.field("required").b
	if only, ok := flask.get("only"); ok {
		c.Flask.Only = only.integers()
	}
	elixir := n.field("elixir")
	c.Elixir.Required, c.Elixir.Only = elixir.field("required").integer(), elixir.field("only").strings()
	c.Food, c.WeaponBuff = n.field("food").b, n.field("weaponBuff").b
	c.OffHandBuff, c.PotionShown = n.field("offHandBuff").b, n.field("potionShown").b
	return c
}

func hostedDocument(root *hostedNode) *HostedRules {
	doc := &HostedRules{
		Revision: root.field("revision").integer(), Saved: root.field("saved").str,
		Roles: map[string]HostedCard{}, Specs: map[string]HostedCard{},
		RaidBuffs:       root.field("raidBuffs").integers(),
		EnchantSlots:    root.field("enchants").field("slots").strings(),
		MissingPrepItem: root.field("penalties").field("missingPrepItem").integer(),
	}
	for _, e := range root.field("catalogue").items {
		entry := HostedEntry{SpellID: e.field("spellId").integer(), Name: e.field("name").str, Category: e.field("category").str}
		if g, ok := e.get("groups"); ok {
			entry.Groups = g.strings()
		}
		if r, ok := e.get("retired"); ok {
			entry.Retired = r.b
		}
		doc.Catalogue = append(doc.Catalogue, entry)
	}
	roles := root.field("roles")
	for k, key := range roles.keys {
		doc.Roles[key] = hostedCard(roles.vals[k])
	}
	specs := root.field("specs")
	for k, key := range specs.keys {
		doc.Specs[key] = hostedCard(specs.vals[k])
	}
	if a, ok := root.get("avoidable"); ok {
		doc.Avoidable, doc.AvoidableDropped, doc.avoidableDroppedEntries = readHostedAvoidable(a)
	}
	if h, ok := root.get("healer"); ok {
		doc.Healer, doc.HealerDropped = readHostedHealer(h)
	}
	if n, ok := root.get("night"); ok {
		doc.Night, doc.NightDropped = readHostedNight(n)
	}
	// Content checks need the schema and the documents' spec order.
	doc.schema = root.field("schema").integer()
	doc.specOrder = slices.Clone(specs.keys)
	return doc
}

// ---- content (the site's content checks, in its order) ----

// hostedSpellID: 1 to 2^53-1, ids that stay exact in the site's JSON numbers.
func hostedSpellID(v int64) bool { return v >= 1 && v <= prepMaxID }

// hostedName: not empty, at most nameMaxUnits UTF-16 units (JavaScript length).
func hostedName(s string) bool {
	units := len(utf16.Encode([]rune(s)))
	return units > 0 && units <= hostedVocab.NameMaxUnits
}

var hostedDate = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})-([0-9]{2})$`)

// hostedDateOnly is the site's goDateOnly: a real calendar date, YYYY-MM-DD.
func hostedDateOnly(s string) bool {
	m := hostedDate.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	if mo < 1 || mo > 12 || d < 1 {
		return false
	}
	leap := y%4 == 0 && (y%100 != 0 || y%400 == 0)
	days := []int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}[mo-1]
	if mo == 2 && leap {
		days++
	}
	return d <= days
}

func hostedContent(doc *HostedRules, no func(reason, path string)) {
	if doc.schema != 1 {
		no("schema", "$.schema")
	}
	if !hostedSpellID(doc.Revision) {
		no("revision", "$.revision")
	}
	if !hostedDateOnly(doc.Saved) {
		no("saved", "$.saved")
	}
	groups := func(list []string, at string) {
		seen := map[string]bool{}
		for i, g := range list {
			if !slices.Contains(hostedVocab.ElixirGroups, g) {
				no("unknown_group", fmt.Sprintf("%s[%d]", at, i))
			} else if seen[g] {
				no("duplicate_group", fmt.Sprintf("%s[%d]", at, i))
			}
			seen[g] = true
		}
	}
	flasks, ids := map[int64]bool{}, map[int64]bool{}
	for k, e := range doc.Catalogue {
		at := fmt.Sprintf("$.catalogue[%d]", k)
		if !hostedSpellID(e.SpellID) {
			no("spell_id", at+".spellId")
		} else if ids[e.SpellID] {
			no("duplicate_spell_id", at+".spellId")
		}
		ids[e.SpellID] = true
		if !hostedName(e.Name) {
			no("name", at+".name")
		}
		if !slices.Contains(hostedVocab.Categories, e.Category) {
			no("unknown_category", at+".category")
			continue
		}
		if e.Category == "flask" {
			flasks[e.SpellID] = true
		}
		if e.Category != "other" && slices.Contains(hostedVocab.AlcoholSpellIDs, e.SpellID) {
			no("alcohol_not_other", at+".category")
		}
		if e.Groups == nil {
			continue
		}
		if e.Category != "elixir" {
			no("groups_not_elixir", at+".groups")
			continue
		}
		groups(e.Groups, at+".groups")
	}
	card := func(c HostedCard, at string) {
		if only := c.Flask.Only; only != nil {
			// An empty "only" list would make the flask unmeetable for everyone.
			if len(only) == 0 {
				no("empty_flask_only", at+".flask.only")
			}
			seen := map[int64]bool{}
			for i, id := range only {
				if !flasks[id] {
					no("flask_only", fmt.Sprintf("%s.flask.only[%d]", at, i))
				} else if seen[id] {
					no("duplicate_flask_only", fmt.Sprintf("%s.flask.only[%d]", at, i))
				}
				seen[id] = true
			}
		}
		// At least N of these groups: N from 0 up to the number listed.
		if c.Elixir.Required < 0 || c.Elixir.Required > int64(len(c.Elixir.Only)) {
			no("elixir_required", at+".elixir.required")
		}
		groups(c.Elixir.Only, at+".elixir.only")
	}
	for _, role := range hostedVocab.Roles {
		card(doc.Roles[role], "$.roles."+role)
	}
	for _, spec := range doc.specOrder {
		card(doc.Specs[spec], "$.specs."+spec)
	}
	buffs := map[int64]bool{}
	for i, id := range doc.RaidBuffs {
		if !hostedSpellID(id) {
			no("spell_id", fmt.Sprintf("$.raidBuffs[%d]", i))
		} else if buffs[id] {
			no("duplicate_raid_buff", fmt.Sprintf("$.raidBuffs[%d]", i))
		}
		buffs[id] = true
	}
	slots := map[string]bool{}
	for i, s := range doc.EnchantSlots {
		if !slices.Contains(hostedVocab.EnchantSlots, s) {
			no("unknown_slot", fmt.Sprintf("$.enchants.slots[%d]", i))
		} else if slots[s] {
			no("duplicate_slot", fmt.Sprintf("$.enchants.slots[%d]", i))
		}
		slots[s] = true
	}
	if p := doc.MissingPrepItem; p < 0 || p > hostedVocab.PenaltyMax || p%hostedVocab.PenaltyStep != 0 {
		no("penalty", "$.penalties.missingPrepItem")
	}
}

// dropRepeated removes every occurrence of a key repeated in one soft object
// (scoring 1.10.5 review: a refused duplicate must not apply). The repeated
// items of an avoidable abilities/progressBosses array still count as
// entries not applied.
func dropRepeated(n *hostedNode, repeated map[string]bool, soft bool, depth int) {
	if len(repeated) == 0 {
		return
	}
	keys, vals := n.keys[:0:0], n.vals[:0:0]
	for k, key := range n.keys {
		v := n.vals[k]
		if !repeated[normalized(key)] {
			keys, vals = append(keys, key), append(vals, v)
			continue
		}
		if soft && depth == 1 && (key == "abilities" || key == "progressBosses") && v.kind == 'a' {
			n.dupItems += len(v.items)
		}
	}
	n.keys, n.vals, n.repeated = keys, vals, repeated
}
