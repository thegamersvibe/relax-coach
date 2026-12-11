package raidworker

// Review of #166 (pre-review B): synthetic-only differential probes; no
// player log or production data. TestBClockMatrix only logs measured
// results (B_MATRIX=1 runs it; B_WORKER=1 adds the worker).
import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

type bRow struct {
	ms         int64
	tag, event string
	fields     []fixture.Field
}
type bVariant struct {
	name                                                 string
	startShift, endShift, bodyShift, preShift, postShift int64
	cluster                                              int
	sparse, midboss, duplicate                           bool
}

func bVariants() []bVariant {
	v := []bVariant{{name: "control"}, {name: "sparse-body", sparse: true}, {name: "midboss", midboss: true}}
	for _, sign := range []int64{-1, 1} {
		shift := sign * 3600000
		s := fmt.Sprintf("%+dh", sign)
		v = append(v, bVariant{name: "start" + s, startShift: shift}, bVariant{name: "end" + s, endShift: shift}, bVariant{name: "both" + s, startShift: shift, endShift: shift}, bVariant{name: "trash-before" + s, preShift: shift}, bVariant{name: "trash-after" + s, postShift: shift})
		for n := 1; n <= 3; n++ {
			v = append(v, bVariant{name: fmt.Sprintf("body-cluster%d%s", n, s), bodyShift: shift, cluster: n}, bVariant{name: fmt.Sprintf("start-cluster%d%s", n, s), startShift: shift, bodyShift: shift, cluster: n - 1})
		}
	}
	v = append(v, bVariant{name: "both+1h-duplicate", startShift: 3600000, endShift: 3600000, duplicate: true}, bVariant{name: "whole-pull+1h-duplicate", startShift: 3600000, endShift: 3600000, bodyShift: 3600000, cluster: 99, duplicate: true})
	for _, ms := range []int64{-10001, -10000, -9000, 9000, 10000, 10001} {
		v = append(v, bVariant{name: fmt.Sprintf("body-edge%+d", ms), bodyShift: ms, cluster: 1})
	}
	return v
}

func bLog(t *testing.T, v bVariant, gap int64, tail string, midnight bool) []byte {
	t.Helper()
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	var rows []bRow
	add := func(ms int64, tag, event string, fields ...fixture.Field) {
		rows = append(rows, bRow{ms, tag, event, fields})
	}
	info := func(ms int64, tag string) {
		add(ms, tag, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
	}
	swing := func(ms int64, tag string) {
		f := append(fixture.Actor(boss), fixture.Actor(p)...)
		f = append(f, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
		add(ms, tag, "SWING_DAMAGE_LANDED", f...)
	}
	died := func(ms int64, tag string) {
		f := append(fixture.Actor(model.Actor{}), fixture.Actor(p)...)
		add(ms, tag, "UNIT_DIED", append(f, "0")...)
	}
	header := func(ms int64) {
		add(ms, "header", "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	}
	zone := func(ms int64, id, name, diff string) {
		add(ms, "zone", "ZONE_CHANGE", fixture.Field(id), fixture.Text(name), fixture.Field(diff))
	}
	pull := func(start, id int64, second bool) {
		ss, es := int64(0), int64(0)
		if second {
			ss, es = v.startShift, v.endShift
		}
		add(start+ss, "start", "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "555")
		before := len(rows)
		if !second || !v.sparse {
			info(start+1, "info1")
			info(start+2, "info2")
			swing(start+3, "swing-early")
		}
		f := append(fixture.Actor(p), fixture.Actor(boss)...)
		f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
		add(start+28999, "cast", "SPELL_CAST_SUCCESS", f...)
		f = append(f, fixture.Advanced(model.Event{InfoUnit: boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		f = append(f, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
		add(start+29000, "damage", "SPELL_DAMAGE", f...)
		swing(start+30000, "swing-late")
		if second {
			died(start+30500, "death")
		}
		if second {
			for i := before; i < len(rows) && i < before+v.cluster; i++ {
				rows[i].ms += v.bodyShift
			}
			if v.duplicate {
				swing(start+30000+3600000, "duplicate-swing")
				died(start+30500+3600000, "duplicate-death")
			}
		}
		if !second || !v.midboss {
			add(start+60000+es, "end", "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
		}
	}
	header(0)
	zone(1, "555", "Synthetic Hall", "1")
	info(100, "pre-anchor")
	pull(1000, 700001, false)
	if v.preShift != 0 {
		swing(62000+v.preShift, "trash-before")
		swing(62001+v.preShift, "trash-before")
	}
	start := 61000 + gap
	pull(start, 700002, true)
	if v.postShift != 0 {
		swing(start+65000+v.postShift, "trash-after")
		swing(start+65001+v.postShift, "trash-after")
	}
	earlier := 61000 + gap/2
	switch tail {
	case "none":
	case "eof-earlier":
		info(earlier, "tail")
	case "exit-earlier":
		zone(earlier, "0", "Synthetic Town", "0")
	case "header-earlier":
		header(earlier)
		zone(earlier+1, "0", "Synthetic Town", "0")
	case "session-earlier":
		header(-3600000)
		zone(-3599999, "555", "Synthetic Hall", "1")
		// A separate roster makes the session independently addressable.
		p.ID, p.Name = "Player-999-FA002ABC", "SampleB-TestRealm"
		info(-3599900, "pre-anchor")
		pull(-3599000, 700003, false)
		zone(-3500000, "0", "Synthetic Town", "0")
	}
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	if midnight {
		at = time.Date(2026, 1, 2, 23, 59, 30, 0, time.UTC)
	}
	var b bytes.Buffer
	for _, r := range rows {
		if err := fixture.Write(&b, at.Add(time.Duration(r.ms)*time.Millisecond), 0, r.event, r.fields...); err != nil {
			t.Fatal(err)
		}
	}
	return b.Bytes()
}

type bNight struct {
	ID                             string
	Bosses                         int
	Source, Trim, Pack, Draft      int
	Guard, PackError, WorkerError  string
	Merged, Starts, Puts, Finishes int
}
type bRefusal struct {
	ID, Status, Error, WorkerError string
	Starts, Finishes               int
}
type bResult struct {
	Name         string
	Ends         []int64
	Outside      int64
	Nights       []bNight
	Refused      []bRefusal
	AnalyzeError string
}

func bProbe(t *testing.T, name string, raw []byte, worker bool) bResult {
	t.Helper()
	c := rules(t)
	var es []model.Event
	var report logfmt.ParseReport
	for e := range logfmt.Decode(bytes.NewReader(raw), &report) {
		es = append(es, e)
	}
	if report.ReadError != nil {
		t.Fatal(report.ReadError)
	}
	fr, err := fights.Build(es, pipeline.FightParams(c))
	if err != nil {
		t.Fatal(err)
	}
	out := bResult{Name: name, Outside: fr.PlayerDeathsOutsideRuns}
	for _, r := range fr.Runs {
		out.Ends = append(out.Ends, r.EndMs-es[0].TimeMs)
	}
	rr, err := Analyze(context.Background(), bytes.NewReader(raw), c)
	if err != nil {
		out.AnalyzeError = err.Error()
		return out
	}
	var ids []string
	for _, r := range rr {
		ids = append(ids, r.NightID)
	}
	if len(rr) != len(fr.Runs) {
		ns, e := pipeline.Build(bytes.NewReader(raw), nil, c, pipeline.Options{Engine: Version, PackFormats: []int{2}})
		if e != nil {
			t.Fatal(e)
		}
		for i, r := range fr.Runs {
			found := false
			for _, a := range rr {
				if a.NightID == r.NightID {
					found = true
				}
			}
			if found {
				continue
			}
			reject := bRefusal{ID: r.NightID}
			if i < len(ns) {
				reject.Status, reject.Error = string(ns[i].Status), ns[i].Error
			}
			if worker {
				f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
				f.night = r.NightID
				claimed := []string{r.NightID}
				sharedNightSource(t, f, raw, claimed)
				m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
				m.NightIDs = claimed
				f.blobs["/source/1"] = z[0]
				f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
				_, e := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
				if e != nil {
					reject.WorkerError = e.Error()
				}
				reject.Starts, _, reject.Finishes = f.published()
			}
			out.Refused = append(out.Refused, reject)
		}
	}
	for _, s := range rr {
		trim, re := trimAndReparse(t, raw, s)
		n := bNight{ID: s.NightID, Bosses: int(s.Bosses), Source: qDeaths(t, s.Night.Bytes), Trim: -1, Pack: -1, Draft: -1}
		if len(re) == 1 {
			n.Trim = qDeaths(t, re[0].Night.Bytes)
		}
		if e := trimmedNightEquivalent(s, re); e != nil {
			n.Guard = e.Error()
		}
		if worker {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			f.night = s.NightID
			if len(re) > 0 {
				f.expected, f.revision = sum(trim), re[0].Revision
			}
			sharedNightSource(t, f, raw, ids)
			m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
			m.NightIDs = ids
			f.blobs["/source/1"] = z[0]
			f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
			res, e := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
			if e != nil {
				n.WorkerError = e.Error()
			}
			n.Merged = res.Merged
			n.Starts, n.Puts, n.Finishes = f.published()
			if n.Finishes == 1 {
				n.Draft = qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
			}
			n.Pack, n.PackError = bPack(t, raw, s.NightID)
		}
		out.Nights = append(out.Nights, n)
	}
	return out
}
func bPack(t *testing.T, raw []byte, id string) (int, string) {
	t.Helper()
	ns, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if err != nil {
		return -1, err.Error()
	}
	for _, n := range ns {
		if n.Status != pipeline.StatusPublished {
			continue
		}
		var doc struct{ NightID string }
		if err := json.Unmarshal(n.File.Bytes, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.NightID != id {
			continue
		}
		if n.PackError != "" {
			return -1, n.PackError
		}
		total := 0
		for _, p := range n.Packs {
			for _, part := range p.Parts {
				if !strings.Contains(part.Path, "fight-") {
					continue
				}
				var s struct{ Deaths []json.RawMessage }
				if err := json.Unmarshal(gunzipAll(t, part.Gzip), &s); err != nil {
					t.Fatal(err)
				}
				total += len(s.Deaths)
			}
		}
		return total, ""
	}
	return -1, "night absent from pipeline"
}

func TestBClockMatrix(t *testing.T) {
	if os.Getenv("B_MATRIX") != "1" {
		t.Skip("logs measured results only; B_MATRIX=1 runs it")
	}
	worker := os.Getenv("B_WORKER") == "1"
	for _, gap := range []int64{9000, 10000, 11000, 60000} {
		for _, v := range bVariants() {
			for _, tail := range []string{"none", "eof-earlier", "exit-earlier", "header-earlier", "session-earlier"} {
				name := fmt.Sprintf("%s/gap%d/%s", v.name, gap, tail)
				t.Run(name, func(t *testing.T) {
					raw := bLog(t, v, gap, tail, false)
					got := bProbe(t, name, raw, worker)
					b, err := json.Marshal(got)
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("BCLOCK %s", b)
				})
			}
		}
	}
	for _, v := range []bVariant{{name: "control"}, {name: "body-cluster1-1h", bodyShift: -3600000, cluster: 1}, {name: "start+1h", startShift: 3600000}, {name: "midboss", midboss: true}} {
		for _, tail := range []string{"none", "eof-earlier", "header-earlier"} {
			name := v.name + "/midnight/" + tail
			t.Run(name, func(t *testing.T) {
				got := bProbe(t, name, bLog(t, v, 60000, tail, true), worker)
				b, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				t.Logf("BCLOCK %s", b)
			})
		}
	}
}

// Fail-closed regression assertion used only for a chosen case. Source output
// must retain the legitimate death or refuse; silently publishing zero is not OK.
func TestBClockRetainsOrRefuses(t *testing.T) {
	for _, tail := range []string{"eof-earlier", "exit-earlier", "header-earlier"} {
		t.Run(tail, func(t *testing.T) {
			v := bVariant{name: "body-cluster1-1h", bodyShift: -3600000, cluster: 1}
			got := bProbe(t, v.name+"/"+tail, bLog(t, v, 60000, tail, false), true)
			b, _ := json.Marshal(got)
			t.Logf("BCLOCK %s", b)
			if len(got.Nights) == 0 && len(got.Refused) == 1 && got.Refused[0].Status == "refused" && got.Refused[0].Starts == 0 && got.Refused[0].Finishes == 0 {
				return
			}
			if len(got.Nights) != 1 {
				t.Fatalf("nights=%d refused=%v", len(got.Nights), got.Refused)
			}
			n := got.Nights[0]
			if n.Finishes > 0 && n.Draft != 1 {
				t.Fatalf("published %d deaths; expected one or explicit refusal", n.Draft)
			}
		})
	}
}

// bRetainsOrRefuses: the night publishes exactly want deaths, or the
// pipeline refuses it and the worker publishes nothing.
func bRetainsOrRefuses(t *testing.T, got bResult, want int) {
	t.Helper()
	b, _ := json.Marshal(got)
	t.Logf("BCLOCK %s", b)
	if len(got.Nights) == 0 && len(got.Refused) == 1 && got.Refused[0].Status == "refused" && got.Refused[0].Starts == 0 && got.Refused[0].Finishes == 0 {
		return
	}
	if len(got.Nights) != 1 || len(got.Refused) != 0 {
		t.Fatalf("nights=%d refused=%v", len(got.Nights), got.Refused)
	}
	if n := got.Nights[0]; n.Finishes != 1 || n.Draft != want || n.Source != want {
		t.Fatalf("published %+v; expected %d deaths or an explicit refusal", n, want)
	}
}

// B2: a quiet boss with no line within pull_gap_ms after its START and an
// earlier-stamped ending keeps its death or is refused (never published
// without it); with no early ending it publishes its death.
func TestBClockSparseBossRetainsOrRefuses(t *testing.T) {
	for _, tail := range []string{"none", "eof-earlier", "exit-earlier", "header-earlier"} {
		for _, gap := range []int64{11000, 60000} {
			t.Run(fmt.Sprint(tail, "/gap", gap), func(t *testing.T) {
				v := bVariant{name: "sparse-body", sparse: true}
				got := bProbe(t, v.name+"/"+tail, bLog(t, v, gap, tail, false), true)
				bRetainsOrRefuses(t, got, 1)
				if tail == "none" && len(got.Nights) != 1 {
					t.Fatalf("no early ending: %+v want the night published", got)
				}
			})
		}
	}
}

// Keep strings imported while optionally narrowing generated cases locally.
var _ = strings.Contains
