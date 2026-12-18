package result

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func splitFixture() Input {
	in := example()
	in.Breakdowns = map[string]Breakdown{}
	for _, a := range in.NightRoster() {
		b := Breakdown{Role: "healer"}
		for i, k := range BreakdownParts() {
			b.Parts = append(b.Parts, BreakdownPart{Part: k, Weight: []int64{2250, 2250, 1800, 1800, 900, 1000}[i], State: "measured", Tenths: model.Some(875), Coverage: 76})
		}
		in.Breakdowns[a.ID] = b
	}
	return in
}

func TestBreakdownPlayerOnlyAndOff(t *testing.T) {
	in := splitFixture()
	// 1.10.6 COMPILED D10: site main 1080824 accepts mana and nightMode (#127)
	// and refuses breakdown, so mana and nightMode publish and breakdown waits.
	if BreakdownReady || !ManaReaderReady || !NightModeReaderReady {
		t.Fatal("the reader contract is breakdown off, mana and nightMode on (COMPILED D10)")
	}
	legacy, err := Encode(example())
	if err != nil {
		t.Fatal(err)
	}
	off, err := Encode(in)
	if err != nil || !bytes.Equal(legacy.Bytes, off.Bytes) {
		t.Fatal("off changed bytes", err)
	}
	in.IncludeBreakdown = true
	file, e := Encode(in)
	after := decodeFile(t, file, e)
	before := decodeFile(t, legacy, nil)
	for name, v := range after["players"].(map[string]any) {
		row := v.(map[string]any)
		split, ok := row["breakdown"].(map[string]any)
		if !ok {
			t.Fatal("no breakdown")
		}
		raw, _ := json.Marshal(split)
		for _, p := range in.Roster {
			if bytes.Contains(raw, []byte(p.ID)) || bytes.Contains(raw, []byte(strings.Split(p.Name, "-")[0])) {
				t.Fatal("player in breakdown")
			}
		}
		total := row["night"].(map[string]any)
		if split["score"] != total["score"] || split["coverage"] != total["coverage"] {
			t.Error("mismatched night total", name)
		}
		delete(row, "breakdown")
	}
	delete(before, "contentHash")
	delete(after, "contentHash")
	if !reflect.DeepEqual(before, after) {
		t.Fatal("non-player key changed")
	}
	in.Kind = model.RunDungeon
	in.Explain = map[string]Explanation{in.Roster[0].ID: {Why: []string{"fixture"}}}
	file, e = Encode(in)
	if e != nil || bytes.Contains(file.Bytes, []byte(`"breakdown"`)) || bytes.Contains(file.Bytes, []byte(`"explain"`)) {
		t.Error("dungeon", e)
	}
}

func TestBreakdownPublicationGuard(t *testing.T) {
	for _, bad := range []func(*Breakdown){
		func(b *Breakdown) { b.Role = "InventedRoster" },
		func(b *Breakdown) { b.Parts[0].Part = "InventedRoster" },
		func(b *Breakdown) { b.Parts[1] = BreakdownPart{Part: "activity", State: "InventedRoster"} },
		func(b *Breakdown) { b.Parts[2].Weight = 10001 },
		func(b *Breakdown) { b.Parts[2].Coverage = 101 },
		func(b *Breakdown) { b.Parts[2].Coverage = 0 },
		func(b *Breakdown) { b.Parts[2].Tenths = model.Some(1001) },
		func(b *Breakdown) { b.Parts[2].Tenths = model.Opt{} },
		func(b *Breakdown) { b.Parts[2].State = "notBuilt" },
		func(b *Breakdown) { b.Parts = slices.Clone(b.Parts[:3]) },
		func(b *Breakdown) { b.Parts = append(b.Parts, b.Parts[0]) },
		func(b *Breakdown) { b.Parts[1], b.Parts[2] = b.Parts[2], b.Parts[1] },
	} {
		in := splitFixture()
		id := in.Roster[0].ID
		b := in.Breakdowns[id]
		bad(&b)
		in.Breakdowns[id] = b
		in.IncludeBreakdown = true
		if _, err := Encode(in); err == nil {
			t.Error("published invalid breakdown", b)
		}
	}
	in := splitFixture()
	in.IncludeBreakdown = true
	delete(in.Breakdowns, in.Roster[0].ID)
	if _, err := Encode(in); err == nil {
		t.Error("missing player")
	}
}

func TestBreakdownBoundAndUTF16(t *testing.T) {
	// At most six bytes per UTF-16 unit (a canonical escaped control).
	line := strings.Repeat("\x01", ExplainMaxLineUnits)
	lines := slices.Repeat([]string{line}, ExplainMaxLines+1)
	in := splitFixture()
	in.Explain = map[string]Explanation{}
	for _, a := range in.Roster {
		in.Explain[a.ID] = Explanation{Why: lines, Next: lines}
	}
	base, e := Encode(example())
	if e != nil {
		t.Fatal(e)
	}
	in.IncludeBreakdown = true
	out, e := Encode(in)
	if e != nil {
		t.Fatal(e)
	}
	maxLine := 6*ExplainMaxLineUnits + len(`"",`)
	explain := len(`,"explain":{"next":[],"why":[]}`) + 2*ExplainMaxLines*maxLine
	part := len(`{"coverage":1.00,"part":"preparation","points":100.0,"possible":100,"state":"notMeasured","weight":100.00},`)
	split := len(`,"breakdown":{"coverage":1.00,"parts":[],"role":"healer","score":100.0}`) + len(BreakdownParts())*part
	t.Logf("per player: explain <= %d, breakdown <= %d; 40 players <= %d", explain, split, 40*(explain+split))
	if len(out.Bytes)-len(base.Bytes) > (explain+split)*len(in.Roster) {
		t.Fatal("bound")
	}
	for _, prefix := range []string{strings.Repeat("é", 237), strings.Repeat("界", 238)} {
		l := capExplainLine(prefix + "🛡🛡🛡")
		if !utf8.ValidString(l) || jsLen(l) > 240 || !strings.HasSuffix(l, "…") || strings.ContainsRune(l, '�') {
			t.Error("bad boundary", l)
		}
	}
}
