package result

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// The site reader (#82) refuses a night whose explain breaks its caps: at
// most 8 lines per array, each line 1..240 characters counted as a JS string
// length (UTF-16 code units), never an empty object. The writer trims to them:
// empty lines dropped, the first 8 kept in their order, a long line cut on a
// rune boundary with an ellipsis that still fits.

// jsLen is the site's count: JavaScript String.length.
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

func units(lines []string) []int {
	out := make([]int, len(lines))
	for i, l := range lines {
		out[i] = jsLen(l)
	}
	return out
}

func tail(s string) string {
	r := []rune(s)
	return string(r[max(0, len(r)-3):])
}

type writtenExplain struct {
	Why  []string `json:"why"`
	Next []string `json:"next"`
}

func encodeExplain(t *testing.T, e Explanation) (*writtenExplain, []byte) {
	t.Helper()
	in := syntheticNight(t)
	actor := in.NightRoster()[0]
	in.Explain = map[string]Explanation{actor.ID: e}
	file, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Players map[string]struct {
			Explain *writtenExplain `json:"explain"`
		} `json:"players"`
	}
	if err := json.Unmarshal(file.Bytes, &out); err != nil {
		t.Fatal(err)
	}
	return out.Players[actor.Name].Explain, file.Bytes
}

func assertSiteCaps(t *testing.T, e *writtenExplain) {
	t.Helper()
	if e == nil {
		return
	}
	if len(e.Why)+len(e.Next) == 0 {
		t.Error("empty explain object written; the site refuses it")
	}
	for name, lines := range map[string][]string{"why": e.Why, "next": e.Next} {
		if len(lines) > 8 {
			t.Errorf("%s: %d lines, the site accepts at most 8", name, len(lines))
		}
		for i, l := range lines {
			if n := jsLen(l); n < 1 || n > 240 {
				t.Errorf("%s[%d]: %d UTF-16 units, the site accepts 1..240", name, i, n)
			}
		}
	}
}

func TestNightExplainCapsLineCountKeepsOrder(t *testing.T) {
	var why, next []string
	for i := range 11 {
		why = append(why, "Why line "+string(rune('a'+i)))
		next = append(next, "Next line "+string(rune('a'+i)))
	}
	e, _ := encodeExplain(t, Explanation{Why: why, Next: next})
	if e == nil {
		t.Fatal("explain omitted")
	}
	assertSiteCaps(t, e)
	if !slices.Equal(e.Why, why[:8]) || !slices.Equal(e.Next, next[:8]) {
		t.Errorf("trim must keep the first 8 lines in order:\nwhy=%q\nnext=%q", e.Why, e.Next)
	}
}

func TestNightExplainCapsEmptyLinesDropped(t *testing.T) {
	why := []string{"", "first", "", "second"}
	for i := range 8 {
		why = append(why, "more "+string(rune('a'+i)))
	}
	e, _ := encodeExplain(t, Explanation{Why: why, Next: []string{""}})
	if e == nil {
		t.Fatal("explain omitted")
	}
	assertSiteCaps(t, e)
	want := append([]string{"first", "second"}, why[4:10]...)
	if !slices.Equal(e.Why, want) {
		t.Errorf("why=%q, want empties dropped before the 8-line trim %q", e.Why, want)
	}
	if len(e.Next) != 0 {
		t.Errorf("next=%q, want the empty line dropped", e.Next)
	}
}

func TestNightExplainCapsOnlyEmptyLinesOmitField(t *testing.T) {
	in := syntheticNight(t)
	legacy, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	e, raw := encodeExplain(t, Explanation{Why: []string{"", ""}, Next: []string{""}})
	if e != nil {
		t.Fatalf("explain=%+v, want the field omitted when no line survives", e)
	}
	if !bytes.Equal(raw, legacy.Bytes) {
		t.Error("an all-empty explanation changed the night bytes")
	}
}

func TestNightExplainCapsLineLengthUTF16(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"240 ASCII kept", strings.Repeat("a", 240), strings.Repeat("a", 240)},
		{"241 ASCII cut", strings.Repeat("a", 241), strings.Repeat("a", 239) + "…"},
		{"long ASCII cut", strings.Repeat("a", 1000), strings.Repeat("a", 239) + "…"},
		// 200 two-byte characters: 400 bytes, 200 UTF-16 units. Kept.
		{"BMP counted in units not bytes", strings.Repeat("é", 200), strings.Repeat("é", 200)},
		// 238 + a non-BMP character (2 units) = 240 units: kept exactly.
		{"non-BMP at the limit kept", strings.Repeat("c", 238) + "\U0001F600", strings.Repeat("c", 238) + "\U0001F600"},
		// 121 non-BMP characters: 121 runes but 242 units: cut to 119 + "…" (239).
		{"non-BMP counted as two units", strings.Repeat("\U0001F600", 121), strings.Repeat("\U0001F600", 119) + "…"},
		// The cut never splits a surrogate pair: 238 + pair + more would need
		// 241 with the ellipsis, so the pair goes and the line is 239 units.
		{"cut on a rune boundary", strings.Repeat("d", 238) + "\U0001F600" + strings.Repeat("e", 10), strings.Repeat("d", 238) + "…"},
		{"Arabic line kept", strings.Repeat("ب", 240), strings.Repeat("ب", 240)},
		{"Arabic line cut", strings.Repeat("ب", 241), strings.Repeat("ب", 239) + "…"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e, _ := encodeExplain(t, Explanation{Why: []string{c.in}, Next: []string{"short", c.in}})
			if e == nil {
				t.Fatal("explain omitted")
			}
			assertSiteCaps(t, e)
			if !slices.Equal(e.Why, []string{c.want}) || !slices.Equal(e.Next, []string{"short", c.want}) {
				t.Errorf("got why units=%v next units=%v, want %d units ending %q", units(e.Why), units(e.Next), jsLen(c.want), tail(c.want))
			}
		})
	}
}

// A line that already fits leaves the night bytes exactly as before the caps.
func TestNightExplainCapsNoOpWithinLimits(t *testing.T) {
	in := Explanation{Why: []string{strings.Repeat("w", 240)}, Next: []string{"n1", strings.Repeat("\U0001F600", 120)}}
	for range 7 {
		in.Why = append(in.Why, "x")
	}
	e, _ := encodeExplain(t, in)
	if e == nil || !slices.Equal(e.Why, in.Why) || !slices.Equal(e.Next, in.Next) {
		t.Fatalf("lines within the caps changed: %+v", e)
	}
}

// Invalid UTF-8 is refused by the canonical encoder as before; the cut must
// not panic or slice past the line on the way there.
func TestNightExplainCapsInvalidUTF8StillRefused(t *testing.T) {
	in := syntheticNight(t)
	in.Explain = map[string]Explanation{in.NightRoster()[0].ID: {Why: []string{strings.Repeat("a", 238) + "\xff\xff\xff\xff"}}}
	if _, err := Encode(in); err == nil || !strings.Contains(err.Error(), "invalid UTF-8") {
		t.Fatalf("err=%v, want the invalid UTF-8 refusal", err)
	}
}
