package raidworker

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Review round 5, items 2 and 3: the trimmed copy of a night rebuilds the
// splitter's context on its own, and for these logs it decides differently
// from the source. Until the trim chooses its span with the splitter itself
// (the follow-up issue), the identity and equivalence guards must refuse
// them: the worker merges nothing and starts no publication. These pins
// fail closed; the follow-up flips them to "publishes the source's night".

// refusedNight runs the worker on raw for night s and requires the guard to
// refuse with want: trimmedNightEquivalent fails, merged=0, no start.
func refusedNight(t *testing.T, raw []byte, runs []Analysis, s Analysis, merge bool, want string) {
	t.Helper()
	out, reparsed := trimAndReparse(t, raw, s)
	if err := trimmedNightEquivalent(s, reparsed); err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("trim guard=%v want %q", err, want)
	}
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.night = s.NightID
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.NightID)
	}
	sharedNightSource(t, f, raw, ids)
	m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
	m.NightIDs = ids
	f.blobs["/source/1"] = z[0]
	f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
	c := mergeConfig(t, f)
	if !merge {
		c = outputConfig(t, f, newNightOutputStore(), out)
	}
	res, err := Run(context.Background(), c, io.Discard)
	starts, puts, finishes := f.published()
	if err == nil || !strings.Contains(err.Error(), want) || res.Merged != 0 || starts != 0 || puts != 0 || finishes != 0 || len(f.uploaded) != 0 {
		t.Fatalf("merged=%d starts=%d puts=%d finishes=%d uploads=%d err=%v want refused with %q and nothing published", res.Merged, starts, puts, finishes, len(f.uploaded), err, want)
	}
	// Nothing was started, so the publication journal holds nothing.
	if b, err := os.ReadFile(filepath.Join(c.StateDir, "pending.json")); err == nil && strings.TrimSpace(string(b)) != "{}" || err != nil && !os.IsNotExist(err) {
		t.Fatalf("publication journal after the refusal: %q err=%v want none", b, err)
	}
	// The refusal is the night's own: a sibling night of the same source
	// still trims to its own content and publishes.
	for _, sib := range runs {
		if sib.NightID == s.NightID {
			continue
		}
		out, reparsed := trimAndReparse(t, raw, sib)
		if err := trimmedNightEquivalent(sib, reparsed); err != nil {
			t.Fatalf("sibling %s: trim guard=%v", sib.NightID, err)
		}
		g := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		g.night = sib.NightID
		g.expected, g.revision = sum(out), reparsed[0].Revision
		sharedNightSource(t, g, raw, ids)
		g.blobs["/source/1"] = z[0]
		g.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: g.server.URL + "/source/1"}}}
		gs, err := Run(context.Background(), mergeConfig(t, g), io.Discard)
		gStarts, _, gFinishes := g.published()
		if err != nil || gs.Merged != 1 || gStarts != 1 || gFinishes != 1 || !bytes.Equal(unzipForTest(t, g.blobs["/put/draft/read"]), reparsed[0].Night.Bytes) {
			t.Fatalf("sibling %s: merged=%d starts=%d finishes=%d err=%v want it published with its own night", sib.NightID, gs.Merged, gStarts, gFinishes, err)
		}
	}
}

// Item 2: a Hyjal night with a /reload after an encounter-only entry. The
// source joins the reload (bosses 3338 and 3339 in one night); the copy
// starts at the first fight, misses the known-zone state that let the
// reload join, and splits into two one-boss nights.
func TestTrimGapReloadAfterEncounterEntryRefused(t *testing.T) {
	for _, v := range []string{"legacy-repeat", "reload-after-encounter-entry", "repeat-map-after-entry"} {
		t.Run(v, func(t *testing.T) {
			l := newClockLog(t)
			l.header(0)
			l.hyjalPull(1000, 3337)
			l.zone(130000, 9, "Outside", 0)
			exit := int64(30000000)
			if v == "legacy-repeat" {
				l.zone(140000, 0, "Graveyard", 0)
				exit = 14730000
			}
			l.wardenPull(730000)
			l.hyjalPull(14531000, 3338)
			if v == "repeat-map-after-entry" {
				l.zone(14600000, 2981, "Hyjal Summit", 0)
			} else {
				l.header(14600000)
				l.zone(14601000, 2981, "Hyjal Summit", 242)
			}
			l.hyjalPull(14602000, 3339)
			l.zone(exit, 0, "Exit", 0)
			raw := l.b.Bytes()
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 2 || runs[1].Bosses != 2 {
				t.Fatalf("source runs=%d err=%v want the reload joined into the second night", len(runs), err)
			}
			refusedNight(t, raw, runs, runs[1], true, "night identity changes when trimmed")
		})
	}
}

// Item 3: a terminal clock spike (+1 h on the last swing and death of the
// tail-death log), then the line that ends the run: a copy of the opening
// header at 400 s, or another instance's zone line. The death lies after the
// run's end, so the night is refused. Without the death the header's night is
// published; the copy of the zone line's still reads the fight as cut.
func TestTrimGapEndingLineAfterSpikeRefused(t *testing.T) {
	base := tailDeathLog(t, true)
	for _, tc := range []struct{ name, want string }{
		{"header", ""},
		{"instance", "trimmed night differs from source: fights[1].partial"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var raw []byte
			for _, l := range bytes.SplitAfter(base, []byte{'\n'}) {
				if bytes.Contains(l, []byte("19:01:01.500")) || bytes.Contains(l, []byte(" UNIT_DIED,")) {
					l = shiftedLog(t, l, time.Hour)
				}
				if bytes.Contains(l, []byte("Synthetic Town")) {
					if tc.name == "header" {
						l = shiftedLog(t, base[:bytes.IndexByte(base, '\n')+1], 400*time.Second)
					} else {
						l = bytes.Replace(l, []byte(`0,"Synthetic Town",0`), []byte(`2981,"Hyjal Summit",242`), 1)
					}
				}
				raw = append(raw, l...)
			}
			refusedForDeaths(t, raw, rules(t), 0)
			raw = withoutLastDeath(t, raw)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 1 || nightDeaths(t, runs[0].Night.Bytes) != 0 {
				t.Fatalf("source runs=%d err=%v want one night without a death", len(runs), err)
			}
			if tc.want == "" {
				checkRunsAndTrims(t, raw, []int64{1})
				return
			}
			refusedNight(t, raw, runs, runs[0], false, tc.want)
		})
	}
}
