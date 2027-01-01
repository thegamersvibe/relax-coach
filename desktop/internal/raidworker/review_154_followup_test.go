package raidworker

// Review of #154 at 92662d2 (r6), item 1: the reviewer's probes,
// verbatim apart from gofmt. Not included: TestDeltaDistinctBoss and
// TestDeltaMonotone, whose deltaAlt fixture was not posted (the new-member
// case is pinned in fights, TestReloadNewMemberThenRosterPet). deltaStart
// was not posted either: it is rebuilt from the review's description of the
// input, and gives the review's numbers (92662d2: end 81,000, no death
// outside, 2 deaths in the source, pack and draft; main 1eab5df and fe98680:
// end 62,000, 1 outside, 1 death).

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// deltaStart is tailDeathLog with its boss START stamped ds seconds late
// and the lines after the pull's hits clock-spiked by sp seconds: the
// tail swing and death at 61,500 + (sp-1) s, two more swings at
// 61,500 + 2*sp s and 1 s later, then the END at 61,000 + sp s (still
// reporting a 60,000 ms fight), and the zone exit stamped 62,000 ms.
func deltaStart(t *testing.T, ds, sp int) []byte {
	t.Helper()
	s := func(n int) time.Duration { return time.Duration(n) * time.Second }
	var head, end, swing, death, exit []byte
	for _, l := range bytes.SplitAfter(tailDeathLog(t, true), []byte{'\n'}) {
		switch {
		case len(l) == 0:
		case bytes.Contains(l, []byte(" ENCOUNTER_START,")):
			head = append(head, shiftedLog(t, l, s(ds))...)
		case bytes.Contains(l, []byte(" ENCOUNTER_END,")):
			end = shiftedLog(t, l, s(sp))
		case bytes.Contains(l, []byte("19:01:01.500")):
			swing = l
		case bytes.Contains(l, []byte(" UNIT_DIED,")):
			death = l
		case bytes.Contains(l, []byte("Synthetic Town")):
			exit = shiftedLog(t, l, -338*time.Second)
		default:
			head = append(head, l...)
		}
	}
	return bytes.Join([][]byte{head, shiftedLog(t, swing, s(sp-1)), shiftedLog(t, death, s(sp-1)), shiftedLog(t, swing, s(2*sp)), shiftedLog(t, swing, s(2*sp+1)), end, exit}, nil)
}

func deltaCheck(t *testing.T, raw []byte, want int) {
	rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	n, e := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
	if e != nil {
		t.Fatal(e)
	}
	var ids []string
	for _, s := range rr {
		ids = append(ids, s.NightID)
	}
	for i, s := range rr {
		out, re := trimAndReparse(t, raw, s)
		g := trimmedNightEquivalent(s, re)
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		f.night = s.NightID
		if len(re) > 0 {
			f.expected, f.revision = sum(out), re[0].Revision
		}
		sharedNightSource(t, f, raw, ids)
		m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
		m.NightIDs = ids
		f.blobs["/source/1"] = z[0]
		f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
		res, e := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
		a, p, b := f.published()
		d := -1
		if b == 1 {
			d = qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
		}
		t.Logf("id=%s bosses=%d srcDeaths=%d pack=%q trim=%v merged=%d start/put/finish=%d/%d/%d draftDeaths=%d err=%v", s.NightID, s.Bosses, qDeaths(t, s.Night.Bytes), n[i].PackError, g, res.Merged, a, p, b, d, e)
	}
	if len(rr) != want {
		t.Fatalf("got %d nights want %d", len(rr), want)
	}
}

func TestDeltaDoublePack(t *testing.T) {
	for _, ds := range []int{0, 45} {
		t.Run(fmt.Sprint(ds), func(t *testing.T) {
			base := tailDeathLog(t, true)
			raw := deltaStart(t, ds, 20)
			var legit, info []byte
			for _, l := range bytes.SplitAfter(base, []byte{'\n'}) {
				if bytes.Contains(l, []byte(" COMBATANT_INFO,")) {
					info = shiftedLog(t, l, -901*time.Millisecond)
				}
				if bytes.Contains(l, []byte("19:01:01.500")) || bytes.Contains(l, []byte(" UNIT_DIED,")) {
					legit = append(legit, shiftedLog(t, l, -2*time.Second)...)
				}
			}
			var v []byte
			for _, l := range bytes.SplitAfter(raw, []byte{'\n'}) {
				if bytes.Contains(l, []byte(" ENCOUNTER_START,")) {
					v = append(v, info...)
				}
				if bytes.Contains(l, []byte("19:01:20.500")) {
					v = append(v, legit...)
				}
				if bytes.Contains(l, []byte("19:00:29.999")) || bytes.Contains(l, []byte("19:00:30.000")) || bytes.Contains(l, []byte("19:00:31.000")) {
					l = shiftedLog(t, l, 20*time.Second)
				}
				v = append(v, l...)
			}
			refusedForDeaths(t, v, rules(t), 0)
			v = withoutLastDeath(t, v) // nothing after the run's end: published
			end, out := qClock(t, v)
			p := packDeaths(t, v)
			t.Logf("clock=%d outside=%d packDeaths=%d", end, out, p)
			deltaCheck(t, v, 1)
			if out != 0 || p != 1 {
				t.Errorf("spiked duplicate death counted")
			}
		})
	}
}

func TestDeltaDouble(t *testing.T) {
	for _, ds := range []int{0, 45} {
		t.Run(fmt.Sprint(ds), func(t *testing.T) {
			base := tailDeathLog(t, true)
			raw := deltaStart(t, ds, 20)
			var legit, info []byte
			for _, l := range bytes.SplitAfter(base, []byte{'\n'}) {
				if bytes.Contains(l, []byte(" COMBATANT_INFO,")) {
					info = shiftedLog(t, l, -901*time.Millisecond)
				}
				if bytes.Contains(l, []byte("19:01:01.500")) || bytes.Contains(l, []byte(" UNIT_DIED,")) {
					legit = append(legit, shiftedLog(t, l, -2*time.Second)...)
				}
			}
			var v []byte
			for _, l := range bytes.SplitAfter(raw, []byte{'\n'}) {
				if bytes.Contains(l, []byte(" ENCOUNTER_START,")) {
					v = append(v, info...)
				}
				if bytes.Contains(l, []byte("19:01:20.500")) {
					v = append(v, legit...)
				}
				if bytes.Contains(l, []byte("19:00:29.999")) || bytes.Contains(l, []byte("19:00:30.000")) || bytes.Contains(l, []byte("19:00:31.000")) {
					l = shiftedLog(t, l, 20*time.Second)
				}
				v = append(v, l...)
			}
			refusedForDeaths(t, v, rules(t), 0)
			v = withoutLastDeath(t, v) // nothing after the run's end: published
			end, out := qClock(t, v)
			t.Logf("clock=%d outside=%d", end, out)
			deltaCheck(t, v, 1)
			if out != 0 {
				t.Errorf("spiked duplicate death counted")
			}
		})
	}
}

func TestDeltaStartControl(t *testing.T) {
	for _, ds := range []int{0, 20, 26, 28} {
		t.Run(fmt.Sprint(ds), func(t *testing.T) {
			raw := deltaStart(t, ds, 20)
			base := tailDeathLog(t, true)
			var info []byte
			for _, l := range bytes.SplitAfter(base, []byte{'\n'}) {
				if bytes.Contains(l, []byte(" COMBATANT_INFO,")) {
					info = shiftedLog(t, l, -901*time.Millisecond)
				}
			}
			ix := bytes.Index(raw, []byte(" ENCOUNTER_START,"))
			ix = bytes.LastIndexByte(raw[:ix], '\n') + 1
			raw = bytes.Join([][]byte{raw[:ix], info, raw[ix:]}, nil)
			refusedForDeaths(t, raw, rules(t), 0)
			raw = withoutLastDeath(t, raw) // nothing after the run's end: published
			end, out := qClock(t, raw)
			t.Logf("clock=%d outside=%d", end, out)
			deltaCheck(t, raw, 1)
			if end > 62000 {
				t.Error(strings.TrimSpace("spiked end trusted"))
			}
		})
	}
}

// workerNight is what the worker publishes for one night of raw (its own
// fake site, the night's trimmed source shared as the probes do).
type workerNight struct {
	id                    string
	source, draft         int
	merged, starts, finis int
	trim                  error
}

func publishNights(t *testing.T, raw []byte) []workerNight {
	t.Helper()
	rr, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range rr {
		ids = append(ids, s.NightID)
	}
	var out []workerNight
	for _, s := range rr {
		trimmed, re := trimAndReparse(t, raw, s)
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		f.night = s.NightID
		if len(re) > 0 {
			f.expected, f.revision = sum(trimmed), re[0].Revision
		}
		sharedNightSource(t, f, raw, ids)
		m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
		m.NightIDs = ids
		f.blobs["/source/1"] = z[0]
		f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
		res, err := Run(context.Background(), pipelineMergeConfig(t, f), io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		starts, _, finishes := f.published()
		n := workerNight{id: s.NightID, source: qDeaths(t, s.Night.Bytes), draft: -1, merged: res.Merged, starts: starts, finis: finishes, trim: trimmedNightEquivalent(s, re)}
		if finishes == 1 {
			n.draft = qDeaths(t, unzipForTest(t, f.blobs["/put/draft/read"]))
		}
		out = append(out, n)
	}
	return out
}

// spikedStartLog is TestDeltaDoublePack's input: deltaStart with the clock
// set by a combatant line at 100 ms, the pull's hits at 49,999 to
// 51,000 ms, and the genuine swing and death at 59,500 / 59,550 ms.
func spikedStartLog(t *testing.T, ds int) []byte {
	t.Helper()
	var legit, info, v []byte
	for _, l := range bytes.SplitAfter(tailDeathLog(t, true), []byte{'\n'}) {
		if bytes.Contains(l, []byte(" COMBATANT_INFO,")) {
			info = shiftedLog(t, l, -901*time.Millisecond)
		}
		if bytes.Contains(l, []byte("19:01:01.500")) || bytes.Contains(l, []byte(" UNIT_DIED,")) {
			legit = append(legit, shiftedLog(t, l, -2*time.Second)...)
		}
	}
	for _, l := range bytes.SplitAfter(deltaStart(t, ds, 20), []byte{'\n'}) {
		if bytes.Contains(l, []byte(" ENCOUNTER_START,")) {
			v = append(v, info...)
		}
		if bytes.Contains(l, []byte("19:01:20.500")) {
			v = append(v, legit...)
		}
		if bytes.Contains(l, []byte("19:00:29.999")) || bytes.Contains(l, []byte("19:00:30.000")) || bytes.Contains(l, []byte("19:00:31.000")) {
			l = shiftedLog(t, l, 20*time.Second)
		}
		v = append(v, l...)
	}
	return v
}

// A spiked copy of the death lies after the run's end, so the night is refused
// whatever the START's stamp. Without the copy the worker publishes the death
// once: the night's source, its pack and the uploaded draft hold one death, and
// the run ends at the exit. At 92662d2 the START at 46,000 ms published it twice.
func TestSpikedStartPublishesDeathOnce(t *testing.T) {
	for _, ds := range []int{0, 20, 45} {
		t.Run(fmt.Sprint("start+", ds, "s"), func(t *testing.T) {
			raw := spikedStartLog(t, ds)
			refusedForDeaths(t, raw, rules(t), 0)
			raw = withoutLastDeath(t, raw)
			end, outside := qClock(t, raw)
			got := publishNights(t, raw)
			if len(got) != 1 {
				t.Fatalf("nights=%d want 1", len(got))
			}
			n := got[0]
			if end != 62000 || outside != 0 || n.source != 1 || packDeaths(t, raw) != 1 || n.draft != 1 || n.trim != nil || n.merged != 1 || n.starts != 1 || n.finis != 1 {
				t.Fatalf("end=%d outside=%d %+v pack=%d want the run to end at the exit with one death published", end, outside, n, packDeaths(t, raw))
			}
		})
	}
}
