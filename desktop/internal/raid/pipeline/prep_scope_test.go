package pipeline

import (
	"bytes"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
)

// withOffset rewrites every line's UTC offset suffix (fixture.Write writes 0)
// to hours, as a client in that zone logs it.
func withOffset(raw []byte, hours int) []byte {
	re := regexp.MustCompile(`(?m)^(\S+ \d+:\d\d:\d\d\.\d{3})0  `)
	return re.ReplaceAll(raw, []byte("${1}"+strconv.Itoa(hours)+"  "))
}

type scopeReport struct {
	name   string
	at     int64
	clock  int64
	stocks string
}

// scopeSave is an invented RelaxRaid save: one day bucket per receipt day,
// one window per report, ranks and settings canaries beside the prep store.
func scopeSave(reports []scopeReport) []byte {
	type night struct {
		day     int64
		windows []string
		bodies  map[string][]string
		order   []string
	}
	var nights []*night
	byDay := map[int64]*night{}
	for _, r := range reports {
		day := (r.at + 43200) / 86400
		n := byDay[day]
		if n == nil {
			n = &night{day: day, bodies: map[string][]string{}}
			byDay[day] = n
			nights = append(nights, n)
		}
		key := strings.ToLower(r.name)
		if n.bodies[key] == nil {
			n.order = append(n.order, key)
		}
		body := strings.Join([]string{"1", "0.2.0", r.name, "MAGE", "60", "143", "ready", strconv.FormatInt(r.clock, 10), r.stocks, "-", "-"}, "\t")
		n.bodies[key] = append(n.bodies[key], body)
		n.windows = append(n.windows, "{openedAt="+strconv.FormatInt(r.at, 10)+",reports={["+strconv.Quote(key)+"]={receivedAt="+strconv.FormatInt(r.at, 10)+",report="+strconv.Itoa(len(n.bodies[key]))+"}}}")
	}
	var b strings.Builder
	b.WriteString("RelaxRaidDB = {version=1,ranks={[\"x\"]={guild=\"CANARY_GUILD\"}},settings={canary=\"CANARY\"},prep={version=2,nights={")
	for _, n := range nights {
		b.WriteString("{day=" + strconv.FormatInt(n.day, 10) + ",windows={" + strings.Join(n.windows, ",") + "},reports={")
		for _, k := range n.order {
			b.WriteString("[" + strconv.Quote(k) + "]={")
			for _, body := range n.bodies[k] {
				b.WriteString(strconv.Quote(body) + ",")
			}
			b.WriteString("},")
		}
		b.WriteString("}},")
	}
	b.WriteString("}}}\n")
	return []byte(b.String())
}

func raidPages(t *testing.T, raw, save []byte) map[string][]byte {
	t.Helper()
	pages, err := ReadPages(bytes.NewReader(raw), save, testConfig(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, p := range pages {
		if p.Kind() == model.RunRaid && len(p.NightFile.Bytes) > 0 {
			out[p.NightFile.Name] = p.NightFile.Bytes
		}
	}
	return out
}

// The scope's windows are Prep's, for UTC+4, UTC and UTC-5 logs: reports at
// exactly F-7200 and L are kept, one second outside are not, and the
// excerpt scores every raid night byte for byte as the full save does.
func TestPrepScopeWindowsAndProjectionParity(t *testing.T) {
	// Fight start 19:00:01 wall clock (pull at 1000 ms), end 60 s later.
	wall := time.Date(2026, 1, 2, 19, 0, 1, 0, time.UTC).Unix()
	for _, hours := range []int{4, 0, -5} {
		raw := withOffset(syntheticNightLog(t, 0, []pullSpec{{555, 700001, 40, 1000, true, true}}), hours)
		refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
		if err != nil || len(refs) != 1 {
			t.Fatalf("UTC%+d: refs %v %v", hours, refs, err)
		}
		runs, source, err := PrepScope(bytes.NewReader(raw), testConfig(t), Options{}, []string{refs[0].ID})
		if err != nil || len(runs) != 1 || !runs[0].Declared || source != refs[0].Source {
			t.Fatalf("UTC%+d: scope %+v %v", hours, runs, err)
		}
		first := wall - int64(hours)*3600
		run := runs[0]
		if run.FirstS != first || run.LastS < first+59 || run.LastS > first+61 {
			t.Fatalf("UTC%+d: window [%d,%d], want first %d", hours, run.FirstS, run.LastS, first)
		}
		a, b := nightPlayerA.Name, nightPlayerB.Name
		save := scopeSave([]scopeReport{
			{a, first - 7200, first - 9000, "flask,13512,1"},
			{a, first - 7201, first - 9000, "flask,13512,7"},
			{b, run.LastS, first, "flask,13512,2;potion,13444,3"},
			{b, run.LastS + 1, first, "flask,13512,8"},
			{a, first + 10, first + 10, "flask,13512,3"},
			{"Outsider-TestRealm", first, first, "flask,13512,1"},
		})
		out, rep := prepread.Excerpt(save, runs)
		if out == nil {
			t.Fatalf("UTC%+d: no excerpt %+v", hours, rep)
		}
		if rep.Bodies != 3 || bytes.Contains(out, []byte("13512,7")) || bytes.Contains(out, []byte("13512,8")) || bytes.Contains(out, []byte("Outsider")) || bytes.Contains(out, []byte("CANARY")) {
			t.Fatalf("UTC%+d: excerpt %+v\n%s", hours, rep, out)
		}
		full, cut, none := raidPages(t, raw, save), raidPages(t, raw, out), raidPages(t, raw, nil)
		if len(full) != 1 {
			t.Fatalf("UTC%+d: %d raid pages", hours, len(full))
		}
		for name, want := range full {
			if bytes.Equal(want, none[name]) {
				t.Fatalf("UTC%+d: prep does not change the night file; parity would be vacuous", hours)
			}
			if !bytes.Equal(cut[name], want) {
				t.Fatalf("UTC%+d: excerpt night differs from the full save's", hours)
			}
		}
	}
}

func TestPrepScopeRunsAndRefusals(t *testing.T) {
	raw := syntheticNightLog(t, 0, []pullSpec{{329, 700004, 5, 1000, true, true}, {555, 700001, 40, 2000000, true, true}, {556, 700002, 40, 5000000, true, true}})
	refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
	if err != nil || len(refs) != 2 {
		t.Fatalf("refs %v %v", refs, err)
	}
	runs, _, err := PrepScope(bytes.NewReader(raw), testConfig(t), Options{}, []string{refs[1].ID})
	if err != nil || len(runs) != 3 {
		t.Fatalf("runs %+v %v", runs, err)
	}
	// The dungeon and the undeclared raid are scope for ambiguity only.
	if runs[0].Declared || runs[1].Declared || !runs[2].Declared {
		t.Fatalf("declared flags %+v", runs)
	}
	for _, r := range runs {
		if len(r.Names) == 0 || len(r.Refused) != 0 {
			t.Fatalf("roster %+v", r)
		}
	}
	for _, ids := range [][]string{nil, {strings.Repeat("c", 64)}, {refs[0].ID, strings.Repeat("c", 64)}} {
		if _, _, err := PrepScope(bytes.NewReader(raw), testConfig(t), Options{}, ids); err == nil {
			t.Fatalf("scope for undeclared ids %v", ids)
		}
	}
	// One logged name with two GUIDs in a run is refused.
	dup := bytes.ReplaceAll(raw, []byte(nightPlayerB.Name), []byte(nightPlayerA.Name))
	runs, _, err = PrepScope(bytes.NewReader(dup), testConfig(t), Options{}, []string{refs[1].ID})
	if err != nil {
		// The night id may follow the roster; take the one the find pass names.
		r2, _ := NightIDs(bytes.NewReader(dup), testConfig(t), Options{})
		if len(r2) != 2 {
			t.Fatalf("dup refs %v", r2)
		}
		runs, _, err = PrepScope(bytes.NewReader(dup), testConfig(t), Options{}, []string{r2[1].ID})
	}
	if err != nil || len(runs[2].Refused) == 0 || runs[2].Refused[0] != nightPlayerA.Name {
		t.Fatalf("same name, two GUIDs not refused: %+v %v", runs, err)
	}
}
