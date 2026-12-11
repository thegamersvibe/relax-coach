package raidworker

// Review round 5, item 1 (the reviewer's probes, verbatim apart from gofmt
// and the extra run-1 assertion in TestQ4EarlierSession): a boss's END
// corroborates the run's clock; neither an exit stamped early nor a later
// session's header written a day earlier rolls it back and drops the death.

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"io"
	"testing"
	"time"
)

func qDeaths(t *testing.T, b []byte) int {
	t.Helper()
	var x struct {
		Players map[string]struct{ Deaths []json.RawMessage }
	}
	if err := json.Unmarshal(b, &x); err != nil {
		t.Fatal(err)
	}
	d := 0
	for _, p := range x.Players {
		d += len(p.Deaths)
	}
	return d
}
func qRun(t *testing.T, b []byte) (Analysis, []byte, []Analysis) {
	t.Helper()
	a, e := Analyze(context.Background(), bytes.NewReader(b), rules(t))
	if e != nil || len(a) != 1 {
		t.Fatalf("analyze %d %v", len(a), e)
	}
	out, rr := trimAndReparse(t, b, a[0])
	return a[0], out, rr
}
func qClock(t *testing.T, b []byte) (int64, int64) {
	t.Helper()
	var rep logfmt.ParseReport
	var es []model.Event
	for e := range logfmt.Decode(bytes.NewReader(b), &rep) {
		es = append(es, e)
	}
	r, e := fights.Build(es, pipeline.FightParams(rules(t)))
	if e != nil || len(r.Runs) != 1 {
		t.Fatalf("fights %v %d", e, len(r.Runs))
	}
	return r.Runs[0].EndMs - es[0].TimeMs, r.PlayerDeathsOutsideRuns
}
func TestQ4Reverse(t *testing.T) {
	base := tailDeathLog(t, true)
	var end, sw, death, prefix []byte
	for _, l := range bytes.SplitAfter(base, []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
			end = l
		case bytes.Contains(l, []byte("19:01:01.500")):
			sw = shiftedLog(t, l, -2*time.Second)
		case bytes.Contains(l, []byte(" UNIT_DIED,")):
			death = shiftedLog(t, l, -2*time.Second)
		case bytes.Contains(l, []byte("Synthetic Town")):
		default:
			prefix = append(prefix, l...)
		}
	}
	for _, tc := range []struct {
		name string
		ms   int64
	}{{"quiet-normal", 400000}, {"slightly-early", 60500}, {"exact-gap", 51000}, {"gap-plus-one", 50999}} {
		t.Run(tc.name, func(t *testing.T) {
			exit := shiftedLog(t, zoneExitLine(t, base, "Synthetic Town"), time.Millisecond*time.Duration(tc.ms-400000))
			raw := bytes.Join([][]byte{prefix, sw, death, end, exit}, nil)
			a, _, rr := qRun(t, raw)
			x, out := qClock(t, raw)
			d := packDeaths(t, raw)
			g := trimmedNightEquivalent(a, rr)
			t.Logf("exit=%d end=%d outside=%d srcDeaths=%d packDeaths=%d guard=%v", tc.ms, x, out, qDeaths(t, a.Night.Bytes), d, g)
			if d != 1 || out != 0 || g != nil {
				t.Fatal("lost server-duration-corroborated in-fight death")
			}
		})
	}
}
func qReverseFixture(t *testing.T, full bool) []byte {
	original := tailDeathLog(t, full)
	var prefix, end, sw, d, exit []byte
	for _, l := range bytes.SplitAfter(original, []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
			end = l
		case bytes.Contains(l, []byte("19:01:01.500")):
			sw = shiftedLog(t, l, -2*time.Second)
		case bytes.Contains(l, []byte(" UNIT_DIED,")):
			d = shiftedLog(t, l, -2*time.Second)
		case bytes.Contains(l, []byte("Synthetic Town")):
			exit = shiftedLog(t, l, (50999-400000)*time.Millisecond)
		default:
			prefix = append(prefix, l...)
		}
	}
	return bytes.Join([][]byte{prefix, sw, d, end, exit}, nil)
}
func TestQ4PublishedReverse(t *testing.T) {
	full, thin := qReverseFixture(t, true), qReverseFixture(t, false)
	a, _, _ := qRun(t, full)
	f := newFakeSite(t, full, thin)
	s, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
	starts, _, finishes := f.published()
	if err != nil || starts != 1 || finishes != 1 || s.Merged != 1 {
		t.Fatalf("merged=%d starts=%d finishes=%d err=%v", s.Merged, starts, finishes, err)
	}
	d := qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
	requireEmptyExtras(t, f.packJSON)
	t.Logf("merged=%d starts=%d finishes=%d published-canonical-deaths=%d source-id=%s", s.Merged, starts, finishes, d, a.NightID)
	if d != 1 {
		t.Fatal("uploaded draft omits genuine in-fight death")
	}
}
func TestQ4EarlierSession(t *testing.T) {
	base := tailDeathLog(t, true)
	exit := zoneExitLine(t, base, "Synthetic Town")
	first := bytes.TrimSuffix(base, exit)
	other := shiftedLog(t, bytes.ReplaceAll(syntheticLog(t, true, false), []byte("Player-999-FA001ABC"), []byte("Player-999-FA002ABC")), -24*time.Hour)
	idOnly, _, _ := qRun(t, first)
	all := bytes.Join([][]byte{first, other}, nil)
	a, err := Analyze(context.Background(), bytes.NewReader(all), rules(t))
	if err != nil || len(a) != 2 {
		t.Fatalf("runs=%d %v", len(a), err)
	}
	n, err := pipeline.Build(bytes.NewReader(all), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil || len(n) != 2 {
		t.Fatalf("pipeline runs=%d %v", len(n), err)
	}
	isolated := qDeaths(t, idOnly.Night.Bytes)
	for i := range a {
		_, rr := trimAndReparse(t, all, a[i])
		g := trimmedNightEquivalent(a[i], rr)
		t.Logf("run=%d id=%s isolated=%d source=%d status=%s packErr=%q pipeline=%d trim=%d guard=%v", i, a[i].NightID, isolated, qDeaths(t, a[i].Night.Bytes), n[i].Status, n[i].PackError, qDeaths(t, n[i].File.Bytes), qDeaths(t, rr[0].Night.Bytes), g)
		if i == 0 && (g != nil || isolated != 1 || qDeaths(t, a[i].Night.Bytes) != isolated || idOnly.NightID != a[i].NightID) {
			t.Error("appending unrelated completed session lost death")
		}
		if i == 0 && (qDeaths(t, n[i].File.Bytes) != 1 || qDeaths(t, rr[0].Night.Bytes) != 1) {
			t.Error("run 1 (the first night) must keep its death in the pipeline night and its trim")
		}
	}
}
