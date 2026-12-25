package prepread

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Synthetic stores for the excerpt (EXTRACTION-CONTRACT v1 section 8). Every
// name, guild and value here is invented.

type xRef struct {
	key string
	at  int64
	idx int
}
type xWin struct {
	opened int64
	refs   []xRef
}
type xNight struct {
	day    int64
	bodies map[string][]string
	wins   []xWin
}

const (
	xA = "Aela-Testrealm"
	xB = "Borin-Testrealm"
	xC = "Cyra-Testrealm"
)

func xBody(name, reason string, clock int64, consumables string) string {
	return strings.Join([]string{"1", "0.2.0", name, "MAGE", "60", "143", reason, strconv.FormatInt(clock, 10), consumables, "-", "-"}, "\t")
}

// xSave renders a store with private canaries at every level the reader
// tolerates: comments, ranks, settings, a death recap and unknown keys.
func xSave(nights ...xNight) []byte {
	var b strings.Builder
	b.WriteString("-- CANARY_COMMENT_TOP\nRelaxRaidDB = {\n\tversion = 1,\n")
	b.WriteString("\tranks = {[\"officer-testrealm\"] = {result = \"officer\", guild = \"CANARY_GUILD\", readAt = 1800000000}},\n")
	b.WriteString("\tsettings = {canary = \"CANARY_SETTING\"},\n\trecap = {[1] = \"CANARY_RECAP\"},\n")
	b.WriteString("\tprep = {\n\t\tversion = 2, unknownPrep = \"CANARY_PREP_KEY\", -- CANARY_COMMENT_INNER\n\t\tnights = {\n")
	for _, n := range nights {
		b.WriteString("\t\t\t{day = " + strconv.FormatInt(n.day, 10) + ", unknownNight = \"CANARY_NIGHT_KEY\", windows = {\n")
		for _, w := range n.wins {
			b.WriteString("\t\t\t\t{openedAt = " + strconv.FormatInt(w.opened, 10) + ", unknownWindow = \"CANARY_WINDOW_KEY\", reports = {")
			for _, r := range w.refs {
				b.WriteString("[" + strconv.Quote(r.key) + "] = {receivedAt = " + strconv.FormatInt(r.at, 10) + ", report = " + strconv.Itoa(r.idx) + ", unknownRef = \"CANARY_REF_KEY\"}, ")
			}
			b.WriteString("}},\n")
		}
		b.WriteString("\t\t\t}, reports = {\n")
		keys := make([]string, 0, len(n.bodies))
		for k := range n.bodies {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString("\t\t\t\t[" + strconv.Quote(k) + "] = {")
			for _, body := range n.bodies[k] {
				b.WriteString(luaQuote(body) + ", ")
			}
			b.WriteString("},\n")
		}
		b.WriteString("\t\t\t}},\n")
	}
	b.WriteString("\t\t},\n\t},\n}\n")
	return []byte(b.String())
}

func luaQuote(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	return "\"" + strings.ReplaceAll(s, "\t", "\\t") + "\""
}

func key(name string) string { return nameKey(name) }

// xRun is a declared run whose fights span [first,last] server seconds.
func xRun(first, last int64, names ...string) ExcerptRun {
	return ExcerptRun{Declared: true, FirstS: first, LastS: last, Names: names}
}

// baseStore: Aela (in roster) reported in the run's window, Cyra (outsider)
// in the same window, and an unrelated day bucket three days before.
func baseStore() []byte {
	return xSave(
		xNight{day: 20830, bodies: map[string][]string{key(xA): {xBody(xA, "ready", epoch-86400*3, "flask,13512,1")}},
			wins: []xWin{{opened: epoch - 86400*3, refs: []xRef{{key(xA), epoch - 86400*3, 1}}}}},
		xNight{day: 20833, bodies: map[string][]string{
			key(xA): {xBody(xA, "ready", epoch-60, "flask,13512,1;potion,13444,5")},
			key(xC): {xBody(xC, "join", epoch-50, "-")},
		}, wins: []xWin{{opened: epoch - 120, refs: []xRef{{key(xA), epoch - 60, 1}, {key(xC), epoch - 50, 1}}}}},
	)
}

func treeKeys(t *testing.T, v any) []string {
	t.Helper()
	tab, ok := v.(table)
	if !ok {
		t.Fatalf("not a table: %T", v)
	}
	var out []string
	for k := range tab {
		if s, ok := k.(string); ok {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// assertAllowlist walks the excerpt and fails on any key outside the
// contract's table (section 4).
func assertAllowlist(t *testing.T, out []byte) {
	t.Helper()
	root, err := parseLiteral(out)
	if err != nil {
		t.Fatalf("excerpt does not parse: %v", err)
	}
	if got := treeKeys(t, root); !reflect.DeepEqual(got, []string{"prep", "version"}) || root["version"] != float64(1) {
		t.Fatalf("root keys %v version %v", got, root["version"])
	}
	prep := root["prep"].(table)
	if got := treeKeys(t, prep); !reflect.DeepEqual(got, []string{"nights", "version"}) || prep["version"] != float64(2) {
		t.Fatalf("prep keys %v version %v", got, prep["version"])
	}
	for _, n := range prep["nights"].(table) {
		if got := treeKeys(t, n); !reflect.DeepEqual(got, []string{"day", "reports", "windows"}) {
			t.Fatalf("night keys %v", got)
		}
		for _, w := range n.(table)["windows"].(table) {
			if got := treeKeys(t, w); !reflect.DeepEqual(got, []string{"openedAt", "reports"}) {
				t.Fatalf("window keys %v", got)
			}
			for _, r := range w.(table)["reports"].(table) {
				if got := treeKeys(t, r); !reflect.DeepEqual(got, []string{"receivedAt", "report"}) {
					t.Fatalf("reference keys %v", got)
				}
			}
		}
	}
}

func TestExcerptPrivacyAllowlistAndCanaries(t *testing.T) {
	src := baseStore()
	orig := append([]byte(nil), src...)
	out, rep := Excerpt(src, []ExcerptRun{xRun(epoch, epoch+3600, xA, xB)})
	if out == nil {
		t.Fatalf("no excerpt: %+v", rep)
	}
	if !bytes.Equal(src, orig) {
		t.Fatal("source bytes changed")
	}
	if bytes.Contains(out, []byte("CANARY")) || bytes.Contains(out, []byte("--")) || bytes.Contains(out, []byte(xC)) || bytes.Contains(out, []byte(key(xC))) {
		t.Fatalf("private bytes in excerpt:\n%s", out)
	}
	assertAllowlist(t, out)
	if rep.Nights != 1 || rep.Windows != 1 || rep.Bodies != 1 {
		t.Fatalf("counts %+v", rep)
	}
	// A tiny store that is already only one report is still rebuilt, never
	// passed through.
	tiny := xSave(xNight{day: 20833, bodies: map[string][]string{key(xA): {xBody(xA, "ready", epoch, "-")}},
		wins: []xWin{{opened: epoch, refs: []xRef{{key(xA), epoch, 1}}}}})
	out, _ = Excerpt(tiny, []ExcerptRun{xRun(epoch, epoch+10, xA)})
	if out == nil || bytes.Equal(out, tiny) || bytes.Contains(out, []byte("CANARY")) {
		t.Fatalf("tiny store passed through:\n%s", out)
	}
	assertAllowlist(t, out)
}

func TestExcerptGolden(t *testing.T) {
	src := xSave(xNight{day: 20833, bodies: map[string][]string{
		key(xA): {xBody(xA, "join", epoch-100, "flask,13512,1"), xBody(xA, "ready", epoch-10, "flask,13512,1;potion,13444,4")},
		key(xB): {xBody(xB, "encounter", epoch+5, "u")},
	}, wins: []xWin{
		{opened: epoch - 120, refs: []xRef{{key(xA), epoch - 100, 1}}},
		{opened: epoch - 15, refs: []xRef{{key(xA), epoch - 10, 2}, {key(xB), epoch + 5, 1}}},
	}})
	out, rep := Excerpt(src, []ExcerptRun{xRun(epoch, epoch+3600, xA, xB)})
	want, err := os.ReadFile(filepath.Join("testdata", "excerpt-golden.lua"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, want) {
		t.Fatalf("golden mismatch (%+v):\n got %q\nwant %q", rep, out, want)
	}
	if !bytes.HasSuffix(out, []byte("}\n")) || bytes.Count(out, []byte("\n")) != 1 {
		t.Fatal("excerpt must end with exactly one LF")
	}
}

// The addon's persisted diagnostic ledger (RelaxRaidDB.prep.diag) is real
// addon output next to the nights, and it never travels: the excerpt is the
// allowlisted tree only, and the reports read back equal the full store's.
func TestExcerptDropsAddonDiagnostics(t *testing.T) {
	src := fixture(t, "diag")
	if !bytes.Contains(src, []byte(`["diag"]=`)) || !bytes.Contains(src, []byte(`["blocked_outgoingRestricted"]=`)) {
		t.Fatalf("fixture lacks the addon's diag ledger:\n%s", src)
	}
	run := xRun(epoch, epoch+3600, "Alia-Stone-PvP-EU")
	out, rep := Excerpt(src, []ExcerptRun{run})
	if out == nil {
		t.Fatalf("no excerpt: %+v", rep)
	}
	for _, canary := range []string{"diag", "blocked_", "armed", "putRefused_", "expired"} {
		if bytes.Contains(out, []byte(canary)) {
			t.Fatalf("diagnostic %q in excerpt:\n%s", canary, out)
		}
	}
	assertAllowlist(t, out)
	full, _ := Parse(src, run.FirstS, run.LastS)
	got, d := Parse(out, run.FirstS, run.LastS)
	if len(full) != 1 || !reflect.DeepEqual(got, full) {
		t.Fatalf("round trip differs (%+v):\n got %+v\nfull %+v", d, got, full)
	}
}

// The excerpt read back by the unchanged reader gives the very reports the
// full store gives for the run's roster, stamps and fields included.
func TestExcerptRoundTripMatchesFullStore(t *testing.T) {
	src := xSave(xNight{day: 20833, bodies: map[string][]string{
		key(xA): {xBody(xA, "join", epoch-100, "flask,13512,1"), xBody(xA, "ready", epoch-10, "flask,13512,2"), xBody(xA, "join", epoch-5, "flask,13512,1")},
		key(xB): {xBody(xB, "encounter", epoch+5, "u")},
	}, wins: []xWin{
		{opened: epoch - 120, refs: []xRef{{key(xA), epoch - 100, 1}}},
		{opened: epoch - 15, refs: []xRef{{key(xA), epoch - 10, 2}, {key(xB), epoch + 5, 1}}},
		{opened: epoch - 6, refs: []xRef{{key(xA), epoch - 5, 3}}},
	}})
	run := xRun(epoch, epoch+3600, xA, xB)
	out, rep := Excerpt(src, []ExcerptRun{run})
	if out == nil {
		t.Fatalf("no excerpt %+v", rep)
	}
	full, _ := Parse(src, run.FirstS, run.LastS)
	got, d := Parse(out, run.FirstS, run.LastS)
	if len(full) != 4 || !reflect.DeepEqual(got, full) {
		t.Fatalf("round trip differs (%+v):\n got %+v\nfull %+v", d, got, full)
	}
}

func TestExcerptTimeEdges(t *testing.T) {
	first, last := epoch, epoch+1000
	lb := limits.LookbackSeconds
	body := func(n int64) string { return xBody(xA, "ready", n, "flask,13512,1") }
	for _, tc := range []struct {
		at   int64
		kept bool
	}{
		{first - lb, true}, {last, true}, {first - lb - 1, false}, {last + 1, false},
	} {
		src := xSave(xNight{day: 20833, bodies: map[string][]string{key(xA): {body(tc.at)}},
			wins: []xWin{{opened: tc.at, refs: []xRef{{key(xA), tc.at, 1}}}}})
		out, rep := Excerpt(src, []ExcerptRun{xRun(first, last, xA)})
		if (out != nil) != tc.kept {
			t.Fatalf("receipt %d (F=%d L=%d): kept=%v rep=%+v", tc.at, first, last, out != nil, rep)
		}
		if tc.kept && !bytes.Contains(out, []byte("receivedAt="+strconv.FormatInt(tc.at, 10)+",")) {
			t.Fatalf("receipt %d not kept in seconds:\n%s", tc.at, out)
		}
	}
	// The lookback is applied once: FirstS is the fight start, not F-7200.
	src := xSave(xNight{day: 20833, bodies: map[string][]string{key(xA): {body(first - 2*lb)}},
		wins: []xWin{{opened: first - 2*lb, refs: []xRef{{key(xA), first - 2*lb, 1}}}}})
	if out, _ := Excerpt(src, []ExcerptRun{xRun(first, last, xA)}); out != nil {
		t.Fatalf("double lookback:\n%s", out)
	}
}

// Two declared raids with a gap: a report only in the gap travels with
// neither; each raid keeps its own report.
func TestExcerptTwoRunsUnionNotSpan(t *testing.T) {
	lb := limits.LookbackSeconds
	r1 := xRun(epoch, epoch+3600, xA)
	r2 := xRun(epoch+86400, epoch+86400+3600, xA)
	gap := epoch + 3600 + 10
	if gap >= r2.FirstS-lb {
		t.Fatal("bad fixture")
	}
	src := xSave(xNight{day: 20833, bodies: map[string][]string{key(xA): {
		xBody(xA, "ready", epoch-5, "flask,13512,1"), xBody(xA, "ready", gap, "flask,13512,9"), xBody(xA, "ready", r2.FirstS-5, "flask,13512,2"),
	}}, wins: []xWin{
		{opened: epoch - 5, refs: []xRef{{key(xA), epoch - 5, 1}}},
		{opened: gap, refs: []xRef{{key(xA), gap, 2}}},
		{opened: r2.FirstS - 5, refs: []xRef{{key(xA), r2.FirstS - 5, 3}}},
	}})
	out, rep := Excerpt(src, []ExcerptRun{r1, r2})
	if out == nil || rep.Bodies != 2 || rep.Windows != 2 {
		t.Fatalf("rep %+v\n%s", rep, out)
	}
	if bytes.Contains(out, []byte("13512,9")) || bytes.Contains(out, []byte(strconv.FormatInt(gap, 10))) {
		t.Fatalf("gap report travelled:\n%s", out)
	}
}

func TestExcerptIdentity(t *testing.T) {
	const accented = "Éowyn-Testrealm"
	mk := func(name string) []byte {
		return xSave(xNight{day: 20833, bodies: map[string][]string{key(name): {xBody(name, "ready", epoch, "-")}},
			wins: []xWin{{opened: epoch, refs: []xRef{{key(name), epoch, 1}}}}})
	}
	for _, tc := range []struct {
		label, report string
		roster        []string
		refused       []string
		kept          bool
	}{
		{"exact qualified", xA, []string{xA}, nil, true},
		{"unique ascii case", "aela-testrealm", []string{xA}, nil, true},
		{"ambiguous case collision", "aela-testrealm", []string{xA, "AELA-Testrealm"}, nil, false},
		{"accented preserved", accented, []string{accented}, nil, true},
		{"accented case is not unicode folded", "éowyn-Testrealm", []string{accented}, nil, false},
		{"bare name refused", "Aela-Otherrealm", []string{"Aela"}, nil, false},
		{"same name other realm refused", "Aela-Otherrealm", []string{xA}, nil, false},
		{"same name two guids refused", xA, []string{xA}, []string{xA}, false},
		{"outsider", xC, []string{xA, xB}, nil, false},
	} {
		run := xRun(epoch, epoch+10, tc.roster...)
		run.Refused = tc.refused
		out, rep := Excerpt(mk(tc.report), []ExcerptRun{run})
		if (out != nil) != tc.kept {
			t.Fatalf("%s: kept=%v rep=%+v", tc.label, out != nil, rep)
		}
		if out != nil && !bytes.Contains(out, []byte(tc.report)) {
			t.Fatalf("%s: stored name not kept verbatim:\n%s", tc.label, out)
		}
	}
}

// A report that could belong to two runs of the raw, declared or not, is
// left out; a dungeon run never receives one.
func TestExcerptAmbiguousRuns(t *testing.T) {
	src := baseStore()
	raid := xRun(epoch, epoch+3600, xA)
	dungeon := ExcerptRun{FirstS: epoch + 100, LastS: epoch + 200, Names: []string{xA}}
	out, rep := Excerpt(src, []ExcerptRun{raid, dungeon})
	if out != nil || rep.Reason != ExcerptNoReports || rep.Omitted[ExcerptAmbiguousRun] != 1 {
		t.Fatalf("ambiguous report kept: %+v\n%s", rep, out)
	}
	out, rep = Excerpt(src, []ExcerptRun{raid, xRun(epoch+100, epoch+200, xA)})
	if out != nil || rep.Omitted[ExcerptAmbiguousRun] != 1 {
		t.Fatalf("report shared by two declared runs kept: %+v", rep)
	}
	// A dungeon alone never receives one, and a dungeon whose roster does not
	// match leaves the raid's report alone.
	if out, rep = Excerpt(src, []ExcerptRun{dungeon}); out != nil || rep.Reason != ExcerptScopeInvalid {
		t.Fatalf("undeclared run received prep: %+v", rep)
	}
	dungeon.Names = []string{xB}
	if out, _ = Excerpt(src, []ExcerptRun{raid, dungeon}); out == nil {
		t.Fatal("unrelated dungeon removed the raid report")
	}
}

func TestExcerptChronology(t *testing.T) {
	lb := limits.LookbackSeconds
	run := xRun(epoch, epoch+3600, xA, xB)
	// Aela's body was first received long before the run and refreshed inside
	// it: its earliest receipt is outside, so it is left out, never retimed.
	old := epoch - lb - 500
	src := xSave(xNight{day: 20833, bodies: map[string][]string{
		key(xA): {xBody(xA, "ready", old, "flask,13512,1")},
		key(xB): {xBody(xB, "ready", epoch, "-")},
	}, wins: []xWin{
		{opened: old, refs: []xRef{{key(xA), old, 1}}},
		{opened: epoch, refs: []xRef{{key(xA), epoch + 10, 1}, {key(xB), epoch, 1}}},
	}})
	out, rep := Excerpt(src, []ExcerptRun{run})
	if out == nil || rep.Omitted[ExcerptChronology] != 1 || bytes.Contains(out, []byte(xA)) || bytes.Contains(out, []byte(strconv.FormatInt(old, 10))) {
		t.Fatalf("outside-earliest body exported: %+v\n%s", rep, out)
	}
	// A-B-A: three stored bodies, the middle one outside; indices compact and
	// the references follow them.
	a1, b1, a2 := xBody(xA, "ready", epoch-30, "flask,13512,1"), xBody(xA, "ready", old, "-"), xBody(xA, "ready", epoch-20, "flask,13512,1")
	src = xSave(xNight{day: 20833, bodies: map[string][]string{key(xA): {a1, b1, a2}}, wins: []xWin{
		{opened: old, refs: []xRef{{key(xA), old, 2}}},
		{opened: epoch - 30, refs: []xRef{{key(xA), epoch - 30, 1}}},
		{opened: epoch - 20, refs: []xRef{{key(xA), epoch - 20, 3}}},
	}})
	out, rep = Excerpt(src, []ExcerptRun{run})
	want := "RelaxRaidDB = {version=1,prep={version=2,nights={[1]={day=20833,windows={[1]={openedAt=" + strconv.FormatInt(epoch-30, 10) + ",reports={[\"aela-testrealm\"]={receivedAt=" + strconv.FormatInt(epoch-30, 10) + ",report=1}}},[2]={openedAt=" + strconv.FormatInt(epoch-20, 10) + ",reports={[\"aela-testrealm\"]={receivedAt=" + strconv.FormatInt(epoch-20, 10) + ",report=2}}}},reports={[\"aela-testrealm\"]={[1]=" + quote(a1) + ",[2]=" + quote(a2) + "}}}}}}\n"
	if string(out) != want {
		t.Fatalf("A-B-A compaction (%+v):\n got %q\nwant %q", rep, out, want)
	}
	got, _ := Parse(out, run.FirstS, run.LastS)
	if len(got) != 2 {
		t.Fatalf("A-B-A reparse %+v", got)
	}
}

func TestExcerptRefusesInvalidInput(t *testing.T) {
	run := xRun(epoch, epoch+3600, xA)
	good := baseStore()
	for _, tc := range []struct {
		label string
		data  []byte
		runs  []ExcerptRun
		why   string
	}{
		{"corrupt literal", good[:len(good)/2], []ExcerptRun{run}, ExcerptStoreInvalid},
		{"executable lua", []byte("RelaxRaidDB = os.execute(\"x\")\n"), []ExcerptRun{run}, ExcerptStoreInvalid},
		{"future store", bytes.Replace(good, []byte("version = 2,"), []byte("version = 3,"), 1), []ExcerptRun{run}, ExcerptStoreInvalid},
		{"duplicate key", bytes.Replace(good, []byte("version = 1,"), []byte("version = 1, version = 1,"), 1), []ExcerptRun{run}, ExcerptStoreInvalid},
		{"dangling reference elsewhere", bytes.Replace(good, []byte("report = 1, unknownRef"), []byte("report = 9, unknownRef"), 1), []ExcerptRun{run}, ExcerptStoreInvalid},
		{"empty", nil, []ExcerptRun{run}, ExcerptStoreInvalid},
		{"inverted bounds", good, []ExcerptRun{xRun(epoch, epoch-1, xA)}, ExcerptScopeInvalid},
		{"negative bound", good, []ExcerptRun{xRun(-1, epoch, xA)}, ExcerptScopeInvalid},
		{"bound past the stamp limit", good, []ExcerptRun{xRun(epoch, limits.MaxStamp+1, xA)}, ExcerptScopeInvalid},
		{"no run", good, nil, ExcerptScopeInvalid},
		{"no matching report", good, []ExcerptRun{xRun(epoch, epoch+3600, xB)}, ExcerptNoReports},
	} {
		out, rep := Excerpt(tc.data, tc.runs)
		if out != nil || rep.Reason != tc.why {
			t.Fatalf("%s: out=%q reason=%q want %q", tc.label, out, rep.Reason, tc.why)
		}
	}
	// An invalid body is skipped as the reader skips it: never passed on.
	bad := xSave(xNight{day: 20833, bodies: map[string][]string{key(xA): {strings.Replace(xBody(xA, "ready", epoch, "-"), "\tready\t", "\tbogus\t", 1)}},
		wins: []xWin{{opened: epoch, refs: []xRef{{key(xA), epoch, 1}}}}})
	if out, rep := Excerpt(bad, []ExcerptRun{run}); out != nil || rep.Reason != ExcerptNoReports {
		t.Fatalf("invalid body passed through: %+v %q", rep, out)
	}
}

func TestExcerptEscapedStringsRoundTrip(t *testing.T) {
	name := "O'Neil-Testrealm"
	body := strings.Join([]string{"1", `v"1\2`, name, "unreadable", "u", "u", "ready", strconv.FormatInt(epoch, 10), "u", "n", "n"}, "\t")
	src := xSave(xNight{day: 20833, bodies: map[string][]string{key(name): {body}},
		wins: []xWin{{opened: epoch, refs: []xRef{{key(name), epoch, 1}}}}})
	run := xRun(epoch, epoch+10, name)
	out, rep := Excerpt(src, []ExcerptRun{run})
	if out == nil {
		t.Fatalf("no excerpt %+v", rep)
	}
	got, _ := Parse(out, run.FirstS, run.LastS)
	want, _ := Parse(src, run.FirstS, run.LastS)
	if len(got) != 1 || !reflect.DeepEqual(got, want) || got[0].AddonVersion != `v"1\2` || got[0].Class != "" || got[0].Level != 0 || !got[0].ConsumablesUnreadable || got[0].GearChecked {
		t.Fatalf("escaped round trip %+v want %+v", got, want)
	}
	for c := 0; c < 256; c++ {
		s := "x" + string([]byte{byte(c)}) + "9"
		p := literalParser{s: quote(s)}
		if v := p.value(0); p.err != nil || v != s {
			t.Fatalf("quote(%q) reads back %q (%v)", s, v, p.err)
		}
	}
}

var _ = model.PrepReport{}
