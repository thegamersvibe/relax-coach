package cfg_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The shared fixture is the site's (raid-prep-rules schema 1, r3), copied byte
// for byte and pinned here; the site pins the same hashes.
var hostedFixtureSHA = map[string]string{
	"raid-prep-rules-v1.json":        "91bd2022d531b411514e38dee193f3399e3a4e698d5cd6ef3edbaa141a46d1e0",
	"raid-prep-rules-bad-cases.json": "a2d703ba2adf77c4e88b8a9c4aa6dde1aef179a52a344e7b4092731017f11d8b",
	"limits.json":                    "de777542e93c4d8f49cae724258e9e6b459e0bce388960e39810c577a8a5942d",
	"raid-prep-rules-at-limits.json": "1fcac30b0aa1f038effdf7fc4accceacd79fe9b0fe0c1cab22892f1a7e3156e5",
}

func hostedFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "hosted-rules", name))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got := hex.EncodeToString(sum[:]); got != hostedFixtureSHA[name] {
		t.Fatalf("%s: sha256 %s, want the shared fixture's %s", name, got, hostedFixtureSHA[name])
	}
	return b
}

func readHosted(raw []byte) (*cfg.HostedRules, []cfg.HostedRefusal) {
	doc, err := cfg.ReadHostedRules(raw)
	if err == nil {
		return doc, nil
	}
	var refused *cfg.HostedRulesError
	if !asHostedError(err, &refused) {
		return nil, []cfg.HostedRefusal{{Reason: "not a refusal: " + err.Error()}}
	}
	return nil, refused.Refusals
}

func asHostedError(err error, out **cfg.HostedRulesError) bool {
	e, ok := err.(*cfg.HostedRulesError)
	if ok {
		*out = e
	}
	return ok
}

func TestHostedRulesGoldenIsAccepted(t *testing.T) {
	doc, refusals := readHosted(hostedFixture(t, "raid-prep-rules-v1.json"))
	if refusals != nil {
		t.Fatalf("golden refused: %+v", refusals)
	}
	if doc.Revision != 3 || doc.Saved != "2026-12-08" || len(doc.Catalogue) != 21 || doc.MissingPrepItem != 25 {
		t.Fatalf("golden read wrongly: revision %d saved %q catalogue %d penalty %d", doc.Revision, doc.Saved, len(doc.Catalogue), doc.MissingPrepItem)
	}
	fury := doc.Specs["WARRIOR.fury"]
	if !fury.Flask.Required || !slices.Equal(fury.Flask.Only, []int64{900101, 900103}) || fury.Elixir.Required != 4 || !fury.OffHandBuff {
		t.Fatalf("spec card read wrongly: %+v", fury)
	}
	if melee := doc.Roles["melee"]; melee.Flask.Only != nil || !melee.Food || !melee.WeaponBuff || !slices.Equal(melee.Elixir.Only, []string{"agility", "strength", "attack_power"}) {
		t.Fatalf("role card read wrongly: %+v", melee)
	}
	if e := doc.Catalogue[4]; e.SpellID != 900202 || e.Category != "elixir" || !slices.Equal(e.Groups, []string{"agility", "crit"}) {
		t.Fatalf("catalogue entry read wrongly: %+v", e)
	}
	if !doc.Catalogue[2].Retired || doc.Catalogue[6].Retired {
		t.Fatal("retired read wrongly")
	}
	if !slices.Equal(doc.RaidBuffs, []int64{900801, 900802, 900803}) || !slices.Equal(doc.EnchantSlots, []string{"chest", "wrist", "hands", "feet", "back", "main_hand"}) {
		t.Fatalf("buffs or slots read wrongly: %v %v", doc.RaidBuffs, doc.EnchantSlots)
	}
}

// Every bad case the site refuses is refused here with the site's single
// reason and path, so both readers agree on what a document is. A case with a
// count is a list of that length whose last entry is the reason and path.
func TestHostedRulesSharedBadCases(t *testing.T) {
	t.Parallel()
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	var file struct {
		Cases []struct {
			Name, Reason, Path string
			Count              *int
			Edit               json.RawMessage
		}
	}
	if err := json.Unmarshal(hostedFixture(t, "raid-prep-rules-bad-cases.json"), &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Cases) != 80 {
		t.Fatalf("%d bad cases, want the shared 80", len(file.Cases))
	}
	counted := 0
	for _, c := range file.Cases {
		raw := applyFixtureEdit(t, golden, c.Edit)
		_, refusals := readHosted(raw)
		want := cfg.HostedRefusal{Reason: c.Reason, Path: c.Path}
		if c.Count == nil {
			if !reflect.DeepEqual(refusals, []cfg.HostedRefusal{want}) {
				t.Errorf("%s: refusals %+v, want %+v", c.Name, refusals, want)
			}
			continue
		}
		counted++
		if len(refusals) != *c.Count || len(refusals) == 0 || refusals[len(refusals)-1] != want {
			t.Errorf("%s: %d refusals ending %+v, want %d ending %+v", c.Name, len(refusals), lastRefusal(refusals), *c.Count, want)
		}
	}
	if counted != 4 {
		t.Fatalf("%d bad cases with a count, want the shared 4", counted)
	}
}

func lastRefusal(r []cfg.HostedRefusal) any {
	if len(r) == 0 {
		return nil
	}
	return r[len(r)-1]
}

// ---- the refusal cap (the site's RAID_RULES_MAX_REFUSALS) ----

var hostedMarker = cfg.HostedRefusal{Reason: "too_many_refusals", Path: "$"}

func listedRefusals(n int, reason, list string) []cfg.HostedRefusal {
	out := make([]cfg.HostedRefusal, 0, n)
	for i := range n {
		out = append(out, cfg.HostedRefusal{Reason: reason, Path: fmt.Sprintf("%s[%d]", list, i)})
	}
	return out
}

// floodedGolden is the golden with one list replaced by n copies of item.
func floodedGolden(t *testing.T, n int, item any, set func(d map[string]any, list []any)) []byte {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(hostedFixture(t, "raid-prep-rules-v1.json"), &d); err != nil {
		t.Fatal(err)
	}
	list := make([]any, n)
	for i := range list {
		list[i] = item
	}
	set(d, list)
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func setMeleeElixirs(d map[string]any, list []any) {
	d["roles"].(map[string]any)["melee"].(map[string]any)["elixir"].(map[string]any)["only"] = list
}

func setEnchantSlots(d map[string]any, list []any) {
	d["enchants"].(map[string]any)["slots"] = list
}

// One named number, the site's: 50.
func TestHostedRulesMaxRefusalsIsTheSites(t *testing.T) {
	if cfg.HostedRulesMaxRefusals != 50 {
		t.Fatalf("HostedRulesMaxRefusals = %d, site RAID_RULES_MAX_REFUSALS = 50", cfg.HostedRulesMaxRefusals)
	}
}

// Exactly 50 refusals are all listed, in document order, with no marker.
func TestHostedRulesExactlyFiftyRefusalsHaveNoMarker(t *testing.T) {
	_, got := readHosted(floodedGolden(t, cfg.HostedRulesMaxRefusals, "x", setMeleeElixirs))
	if want := listedRefusals(50, "unknown_group", "$.roles.melee.elixir.only"); !reflect.DeepEqual(got, want) {
		t.Fatalf("%d refusals %+v, want the 50 listed", len(got), lastRefusal(got))
	}
	// Shape refusals are capped the same way.
	_, got = readHosted(floodedGolden(t, cfg.HostedRulesMaxRefusals, 0, setMeleeElixirs))
	if want := listedRefusals(50, "wrong_type", "$.roles.melee.elixir.only"); !reflect.DeepEqual(got, want) {
		t.Fatalf("shape: %d refusals ending %+v, want the 50 listed", len(got), lastRefusal(got))
	}
}

// The 51st refusal ends the list: the first 50 in document order, then one
// too_many_refusals at "$". The cap counts across the whole document.
func TestHostedRulesFiftyOneRefusalsEndInTheMarker(t *testing.T) {
	for name, tc := range map[string]struct {
		raw  []byte
		want []cfg.HostedRefusal
	}{
		"content": {floodedGolden(t, 51, "x", setMeleeElixirs), append(listedRefusals(50, "unknown_group", "$.roles.melee.elixir.only"), hostedMarker)},
		"shape":   {floodedGolden(t, 51, 0, setMeleeElixirs), append(listedRefusals(50, "wrong_type", "$.roles.melee.elixir.only"), hostedMarker)},
		// 49 groups and a bad slot are 50; the bad penalty after them is the 51st.
		"across the document": {bytes.Replace(bytes.Replace(floodedGolden(t, 49, "x", setMeleeElixirs), []byte(`"main_hand"]`), []byte(`"main_hand","off_hand"]`), 1), []byte(`"missingPrepItem":25`), []byte(`"missingPrepItem":101`), 1),
			append(append(listedRefusals(49, "unknown_group", "$.roles.melee.elixir.only"), cfg.HostedRefusal{Reason: "unknown_slot", Path: "$.enchants.slots[6]"}), hostedMarker)},
	} {
		if _, got := readHosted(tc.raw); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %d refusals ending %+v, want %d ending %+v", name, len(got), lastRefusal(got), len(tc.want), lastRefusal(tc.want))
		}
	}
}

// The review's floods: 61,456 items under the byte cap list 50 refusals and
// the marker, never 61,456.
func TestHostedRulesFloodsListFiftyOne(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		list, reason string
		item         any
		set          func(map[string]any, []any)
	}{
		{"$.roles.melee.elixir.only", "unknown_group", "x", setMeleeElixirs},
		{"$.enchants.slots", "unknown_slot", "x", setEnchantSlots},
		{"$.roles.melee.elixir.only", "wrong_type", 0, setMeleeElixirs},
	} {
		raw := floodedGolden(t, 61456, tc.item, tc.set)
		if len(raw) > cfg.HostedRulesMaxBytes() {
			t.Fatalf("%s flood is %d bytes, over the cap", tc.list, len(raw))
		}
		_, got := readHosted(raw)
		if want := append(listedRefusals(50, tc.reason, tc.list), hostedMarker); !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s: %d refusals ending %+v, want 51 ending the marker", tc.list, tc.reason, len(got), lastRefusal(got))
		}
	}
}

// The site's shared at-limits document (every list exactly at its limit) is
// accepted at the read stage: the app's reader may not be stricter.
func TestHostedRulesAtLimitsDocumentIsAccepted(t *testing.T) {
	doc, refusals := readHosted(hostedFixture(t, "raid-prep-rules-at-limits.json"))
	if refusals != nil {
		t.Fatalf("at-limits document refused: %d refusals, first %+v", len(refusals), refusals[0])
	}
	limits := cfg.HostedRulesListLimits()
	if len(doc.Catalogue) != limits["catalogue"] || len(doc.RaidBuffs) != limits["raidBuffs"] || len(doc.Roles) != limits["roles"] ||
		len(doc.Specs) != limits["specs"] || len(doc.EnchantSlots) != limits["enchantSlots"] {
		t.Fatalf("at-limits document read wrongly: catalogue %d buffs %d roles %d specs %d slots %d", len(doc.Catalogue), len(doc.RaidBuffs), len(doc.Roles), len(doc.Specs), len(doc.EnchantSlots))
	}
	for name, card := range doc.Specs {
		if len(card.Flask.Only) != limits["flaskOnly"] || len(card.Elixir.Only) != limits["elixirOnly"] {
			t.Fatalf("%s: flask %d elixir %d", name, len(card.Flask.Only), len(card.Elixir.Only))
		}
	}
}

// The open lists hold exactly their limit; the bad cases above prove limit+1.
func TestHostedRulesOpenListsAtTheirLimit(t *testing.T) {
	limits := hostedLimits(t)
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	var flasks []any
	for i := range limits["flaskOnly"] {
		flasks = append(flasks, map[string]any{"spellId": 910100 + i, "name": fmt.Sprintf("Synthetic Flask %d", i), "category": "flask"})
	}
	only := make([]any, 0, limits["flaskOnly"])
	for i := range limits["flaskOnly"] {
		only = append(only, 910100+i)
	}
	for name, edit := range map[string]func(map[string]any){
		"catalogue": func(d map[string]any) {
			cat := d["catalogue"].([]any)
			for i := len(cat); i < limits["catalogue"]; i++ {
				cat = append(cat, map[string]any{"spellId": 910000 + i, "name": "Synthetic Item", "category": "other"})
			}
			d["catalogue"] = cat
		},
		"role flask list": func(d map[string]any) {
			d["catalogue"] = append(d["catalogue"].([]any), flasks...)
			d["roles"].(map[string]any)["melee"].(map[string]any)["flask"] = map[string]any{"required": true, "only": only}
		},
		"spec flask list": func(d map[string]any) {
			d["catalogue"] = append(d["catalogue"].([]any), flasks...)
			d["specs"].(map[string]any)["WARRIOR.fury"].(map[string]any)["flask"] = map[string]any{"required": true, "only": only}
		},
		"raid buffs": func(d map[string]any) {
			var buffs []any
			for i := range limits["raidBuffs"] {
				buffs = append(buffs, 920000+i)
			}
			d["raidBuffs"] = buffs
		},
	} {
		var d map[string]any
		if err := json.Unmarshal(golden, &d); err != nil {
			t.Fatal(err)
		}
		edit(d)
		raw, err := json.Marshal(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, refusals := readHosted(raw); refusals != nil {
			t.Errorf("%s at its limit refused: %+v", name, refusals)
		}
	}
}

// The reader's limits are the site's RAID_RULES_LIST_LIMITS, number for number;
// a closed list's limit is its vocabulary's size.
func TestHostedRulesLimitsMatchTheSite(t *testing.T) {
	want := hostedLimits(t)
	got := cfg.HostedRulesListLimits()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list limits %v, site %v", got, want)
	}
	if got["catalogueGroups"] != len(cfg.HostedRulesElixirGroups()) || got["elixirOnly"] != len(cfg.HostedRulesElixirGroups()) || got["specs"] != len(cfg.HostedRulesSpecIDs()) {
		t.Fatalf("closed-list limits %v do not match their vocabularies", got)
	}
	if cfg.HostedRulesMaxBytes() != 256*1024 {
		t.Fatalf("byte cap %d, site 262144", cfg.HostedRulesMaxBytes())
	}
}

func TestHostedRulesByteCapAndEncoding(t *testing.T) {
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	pad := func(n int) []byte {
		return append(bytes.Repeat([]byte(" "), n-len(golden)), golden...)
	}
	if _, refusals := readHosted(pad(cfg.HostedRulesMaxBytes())); refusals != nil {
		t.Fatalf("a document at the byte cap refused: %+v", refusals)
	}
	for name, tc := range map[string]struct {
		raw  []byte
		want cfg.HostedRefusal
	}{
		"one byte over":    {pad(cfg.HostedRulesMaxBytes() + 1), cfg.HostedRefusal{Reason: "too_large", Path: "$"}},
		"not UTF-8":        {append([]byte{0xff}, golden...), cfg.HostedRefusal{Reason: "not_utf8", Path: "$"}},
		"byte-order mark":  {append([]byte("\ufeff"), golden...), cfg.HostedRefusal{Reason: "invalid_json", Path: "$"}},
		"trailing data":    {append(slices.Clone(golden), []byte("{}")...), cfg.HostedRefusal{Reason: "invalid_json", Path: "$"}},
		"lone surrogate":   {bytes.Replace(golden, []byte(`"Synthetic R.O.I.D.S."`), []byte(`"Synthetic \ud800"`), 1), cfg.HostedRefusal{Reason: "invalid_string", Path: "$.catalogue[20].name"}},
		"number too large": {bytes.Replace(golden, []byte(`"revision": 3`), []byte(`"revision": 1e999`), 1), cfg.HostedRefusal{Reason: "number_out_of_range", Path: "$.revision"}},
		// The parser stops 16 levels down, as the site's does.
		"too deep": {bytes.Replace(golden, []byte(`"raidBuffs": [900801, 900802, 900803]`), []byte(`"raidBuffs": `+strings.Repeat("[", 18)+strings.Repeat("]", 18)), 1),
			cfg.HostedRefusal{Reason: "too_deep", Path: "$.raidBuffs" + strings.Repeat("[0]", 16)}},
	} {
		_, refusals := readHosted(tc.raw)
		if !reflect.DeepEqual(refusals, []cfg.HostedRefusal{tc.want}) {
			t.Errorf("%s: refusals %+v, want %+v", name, refusals, tc.want)
		}
	}
}

// Names are measured in UTF-16 units, as the site's JavaScript length.
func TestHostedRulesNameLengthInUTF16Units(t *testing.T) {
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	name := func(n int) []byte {
		// One non-BMP character is two units.
		s := strings.Repeat("x", n-2) + "\U0001F600"
		return bytes.Replace(golden, []byte(`"Synthetic R.O.I.D.S."`), []byte(strconv.Quote(s)), 1)
	}
	if _, refusals := readHosted(name(256)); refusals != nil {
		t.Fatalf("256 units refused: %+v", refusals)
	}
	if _, refusals := readHosted(name(257)); !reflect.DeepEqual(refusals, []cfg.HostedRefusal{{Reason: "name", Path: "$.catalogue[20].name"}}) {
		t.Fatalf("257 units: %+v", refusals)
	}
}

// Shape problems are listed alone and before any content check, in the
// site's order: unknown keys of an object first, then its fields in order.
func TestHostedRulesShapeBeforeContent(t *testing.T) {
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	raw := bytes.Replace(golden, []byte(`"schema": 1,`), []byte(`"schema": 2, "extra": 1,`), 1)
	raw = bytes.Replace(raw, []byte(`"revision": 3,`), []byte(`"revision": "3",`), 1)
	_, refusals := readHosted(raw)
	want := []cfg.HostedRefusal{{Reason: "unknown_key", Path: "$.extra"}, {Reason: "wrong_type", Path: "$.revision"}}
	if !reflect.DeepEqual(refusals, want) {
		t.Fatalf("refusals %+v, want %+v", refusals, want)
	}
	raw = bytes.Replace(golden, []byte(`"schema": 1,`), []byte(`"schema": 2,`), 1)
	raw = bytes.Replace(raw, []byte(`"missingPrepItem": 25`), []byte(`"missingPrepItem": 7`), 1)
	_, refusals = readHosted(raw)
	want = []cfg.HostedRefusal{{Reason: "schema", Path: "$.schema"}, {Reason: "penalty", Path: "$.penalties.missingPrepItem"}}
	if !reflect.DeepEqual(refusals, want) {
		t.Fatalf("content refusals %+v, want %+v", refusals, want)
	}
}

func hostedLimits(t *testing.T) map[string]int {
	t.Helper()
	var file struct {
		Limits []struct {
			Key   string
			Limit int
		}
	}
	if err := json.Unmarshal(hostedFixture(t, "limits.json"), &file); err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, l := range file.Limits {
		if prior, ok := out[l.Key]; ok && prior != l.Limit {
			t.Fatalf("limits.json: %s has two limits", l.Key)
		}
		out[l.Key] = l.Limit
	}
	return out
}

// ---- the shared edit language (set, remove, append, text), order-preserving ----

type jsonNode struct {
	obj   bool
	keys  []string
	vals  []*jsonNode
	arr   bool
	items []*jsonNode
	raw   json.RawMessage // scalars, as written
}

func parseNode(t *testing.T, d *json.Decoder) *jsonNode {
	t.Helper()
	tok, err := d.Token()
	if err != nil {
		t.Fatal(err)
	}
	switch tok {
	case json.Delim('{'):
		n := &jsonNode{obj: true}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				t.Fatal(err)
			}
			n.keys = append(n.keys, k.(string))
			n.vals = append(n.vals, parseNode(t, d))
		}
		if _, err := d.Token(); err != nil {
			t.Fatal(err)
		}
		return n
	case json.Delim('['):
		n := &jsonNode{arr: true, items: []*jsonNode{}}
		for d.More() {
			n.items = append(n.items, parseNode(t, d))
		}
		if _, err := d.Token(); err != nil {
			t.Fatal(err)
		}
		return n
	}
	b, err := json.Marshal(tok)
	if err != nil {
		t.Fatal(err)
	}
	return &jsonNode{raw: b}
}

func nodeFrom(t *testing.T, raw []byte) *jsonNode {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	n := parseNode(t, d)
	if _, err := d.Token(); err != io.EOF {
		t.Fatal("trailing data in a fixture value")
	}
	return n
}

func (n *jsonNode) write(b *bytes.Buffer) {
	switch {
	case n.obj:
		b.WriteByte('{')
		for i, k := range n.keys {
			if i > 0 {
				b.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			b.Write(kb)
			b.WriteByte(':')
			n.vals[i].write(b)
		}
		b.WriteByte('}')
	case n.arr:
		b.WriteByte('[')
		for i, v := range n.items {
			if i > 0 {
				b.WriteByte(',')
			}
			v.write(b)
		}
		b.WriteByte(']')
	default:
		b.Write(n.raw)
	}
}

func applyFixtureEdit(t *testing.T, golden []byte, edit json.RawMessage) []byte {
	t.Helper()
	var e struct {
		Op, Find, Replace string
		Path              []any
		Value             json.RawMessage
	}
	d := json.NewDecoder(bytes.NewReader(edit))
	d.UseNumber()
	if err := d.Decode(&e); err != nil {
		t.Fatal(err)
	}
	if e.Op == "text" {
		if !bytes.Contains(golden, []byte(e.Find)) {
			t.Fatalf("text edit: %q not in the fixture", e.Find)
		}
		return bytes.Replace(golden, []byte(e.Find), []byte(e.Replace), 1)
	}
	root := nodeFrom(t, golden)
	parent := root
	for _, step := range e.Path[:len(e.Path)-1] {
		parent = child(t, parent, step)
	}
	last := e.Path[len(e.Path)-1]
	switch e.Op {
	case "set":
		value := nodeFrom(t, e.Value)
		if parent.arr {
			i := index(t, last)
			parent.items[i] = value
			break
		}
		key := last.(string)
		if at := slices.Index(parent.keys, key); at >= 0 {
			parent.vals[at] = value
		} else {
			parent.keys, parent.vals = append(parent.keys, key), append(parent.vals, value)
		}
	case "remove":
		at := slices.Index(parent.keys, last.(string))
		if at < 0 {
			t.Fatalf("remove: no key %v", last)
		}
		parent.keys, parent.vals = slices.Delete(parent.keys, at, at+1), slices.Delete(parent.vals, at, at+1)
	case "append":
		target := child(t, parent, last)
		target.items = append(target.items, nodeFrom(t, e.Value))
	default:
		t.Fatalf("unknown edit op %q", e.Op)
	}
	var b bytes.Buffer
	root.write(&b)
	return b.Bytes()
}

func child(t *testing.T, n *jsonNode, step any) *jsonNode {
	t.Helper()
	if n.arr {
		return n.items[index(t, step)]
	}
	at := slices.Index(n.keys, step.(string))
	if at < 0 {
		t.Fatalf("no key %v", step)
	}
	return n.vals[at]
}

func index(t *testing.T, step any) int {
	t.Helper()
	i, err := strconv.Atoi(string(step.(json.Number)))
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// An empty groups list is still a groups list: on a flask it is refused.
func TestHostedRulesEmptyGroupsOnAFlask(t *testing.T) {
	golden := hostedFixture(t, "raid-prep-rules-v1.json")
	raw := bytes.Replace(golden, []byte(`"Synthetic Flask of the Titans", "category": "flask" }`), []byte(`"Synthetic Flask of the Titans", "category": "flask", "groups": [] }`), 1)
	if _, refusals := readHosted(raw); !reflect.DeepEqual(refusals, []cfg.HostedRefusal{{Reason: "groups_not_elixir", Path: "$.catalogue[0].groups"}}) {
		t.Fatalf("refusals %+v", refusals)
	}
}
