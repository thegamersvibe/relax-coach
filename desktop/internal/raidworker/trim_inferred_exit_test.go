package raidworker

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const outdoorWarden = "Field Warden" // an outdoor boss; never in a night

// An outdoor boss pull naming map 1 with a difficulty (instances.json does
// not list 1): outside, it opens no run.
func (l *clockLog) wardenPull(start int64) {
	warden := model.Actor{ID: "Creature-0-0-0-0-700009-00000009", Name: outdoorWarden, Flags: 0xa48}
	hit := append(fixture.Actor(l.p), fixture.Actor(warden)...)
	hit = append(hit, "900001", fixture.Text("Practice Bolt"), "0x4")
	hit = append(hit, fixture.Advanced(model.Event{InfoUnit: warden.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	hit = append(hit, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	l.line(start, "ENCOUNTER_START", "700009", fixture.Text(outdoorWarden), "1", "40", "1")
	l.line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
	l.line(start+29000, "SPELL_DAMAGE", hit...)
	l.line(start+60000, "ENCOUNTER_END", "700009", fixture.Text(outdoorWarden), "1", "40", "1", "60000")
}

// Review repro (c): a header and no zone line, Hyjal boss 3337 (the instance
// is inferred from its pull), an open-world map line (map 9, difficulty 0),
// the outdoor Field Warden pull, then the Hyjal zone-in after ReentryGapMs,
// boss 3338 and a legacy exit. Two Hyjal nights without the Warden.
// Variants: "legacy_line" adds an instance-0 zone line after the map line,
// "header" a new header after the Warden pull, "encounter_entry" drops the
// Hyjal zone-in (boss 3338 alone names the listed instance).
func inferredExitThenOutdoorBossLog(t *testing.T, variant string) []byte {
	t.Helper()
	l := newClockLog(t)
	l.header(0)
	l.hyjalPull(1000, 3337)
	l.zone(130000, 9, "Outside", 0)
	if variant == "legacy_line" {
		l.zone(140000, 0, "Synthetic Graveyard", 0)
	}
	l.wardenPull(730000)
	if variant == "header" {
		l.header(14520000)
	}
	if variant != "encounter_entry" {
		l.zone(14530000, 2981, "Hyjal Summit", 242)
	}
	l.hyjalPull(14531000, 3338)
	l.zone(14730000, 0, "Exit", 0)
	return l.b.Bytes()
}

var inferredExitVariants = []string{"zone_in", "legacy_line", "header", "encounter_entry"}

// The second night's trimmed copy starts outside, as the source does after
// the inferred run's exit, so it reads the same one run without the Warden.
func TestInferredRunExitTrimKeepsOutdoorBossOut(t *testing.T) {
	for _, variant := range inferredExitVariants {
		t.Run(variant, func(t *testing.T) {
			raw := inferredExitThenOutdoorBossLog(t, variant)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 2 {
				t.Fatalf("runs=%d want 2 err=%v", len(runs), err)
			}
			for i, run := range runs {
				if run.Bosses != 1 || bytes.Contains(run.Night.Bytes, []byte(outdoorWarden)) {
					t.Fatalf("run %d: bosses=%d, or the outdoor boss in the night", i, run.Bosses)
				}
			}
			checkRunsAndTrims(t, raw, []int64{1, 1})
			trimmed, _ := trimAndReparse(t, raw, runs[1])
			for _, line := range []string{"ENCOUNTER_START,3337,", "ENCOUNTER_END,3337,", outdoorWarden} {
				if bytes.Contains(trimmed, []byte(line)) {
					t.Fatalf("trimmed copy holds %q", line)
				}
			}
		})
	}
}

// The same log through the worker on the fake site: the second Hyjal night
// trims to its own one run and publishes (one start, merged).
func TestInferredRunExitNightPublishes(t *testing.T) {
	raw := inferredExitThenOutdoorBossLog(t, "zone_in")
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs=%d want 2 err=%v", len(runs), err)
	}
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.night = runs[1].NightID
	trimmed, reparsed := trimAndReparse(t, raw, runs[1])
	f.expected, f.revision = sum(trimmed), runs[1].Revision
	for _, a := range reparsed {
		if a.matches(f.night) {
			f.revision = a.Revision // the pack is the trimmed copy's
		}
	}
	sharedNightSource(t, f, raw, []string{runs[0].NightID, f.night})
	m, z := fixtureManifest(append(append([]byte{}, raw...), '\n'))
	m.NightIDs = []string{runs[0].NightID, f.night}
	f.blobs["/source/1"] = z[0]
	f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
	s, err := Run(context.Background(), mergeConfig(t, f), io.Discard)
	if starts, _, _ := f.published(); err != nil || s.Merged != 1 || starts != 1 {
		t.Fatalf("merged=%d starts=%d err=%v", s.Merged, starts, err)
	}
	got := unzipForTest(t, f.blobs["/put/raw/read"])
	if !bytes.Equal(got, trimmed) {
		t.Fatal("published bytes are not the trimmed night")
	}
	after, err := Analyze(context.Background(), bytes.NewReader(got), rules(t))
	if err != nil || len(after) != 1 || !after[0].matches(f.night) || bytes.Contains(after[0].Night.Bytes, []byte(outdoorWarden)) {
		t.Fatalf("published copy reads as %d runs err=%v", len(after), err)
	}
}

// What the second night's copy carries: the file header, then the source's
// own bytes from the Hyjal zone-in to the range's end. No line of the first
// boss (no ENCOUNTER_START or END of 3337, not even a partial one) and no
// rewritten or invented line is copied: the lines the source read outside
// after the inferred run's exit (the Warden pull) are left out, since the
// source read none of them into a run.
func TestInferredRunExitTrimCopiesNoBossLine(t *testing.T) {
	raw := inferredExitThenOutdoorBossLog(t, "zone_in")
	runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(runs) != 2 {
		t.Fatalf("runs=%d want 2 err=%v", len(runs), err)
	}
	trimmed, _ := trimAndReparse(t, raw, runs[1])
	header := raw[:bytes.IndexByte(raw, '\n')+1]
	zoneIn := bytes.Index(raw, []byte(`ZONE_CHANGE,2981,"Hyjal Summit",242`))
	zoneIn = bytes.LastIndexByte(raw[:zoneIn], '\n') + 1
	want := append(append([]byte{}, header...), raw[zoneIn:runs[1].offset+runs[1].length]...)
	if !bytes.Equal(trimmed, want) {
		t.Fatalf("trimmed copy is not the header plus the source from the Hyjal zone-in:\n%s", trimmed)
	}
	for _, line := range []string{"ENCOUNTER_START,3337,", "ENCOUNTER_END,3337,", outdoorWarden, `"Outside"`} {
		if bytes.Contains(trimmed, []byte(line)) {
			t.Fatalf("trimmed copy holds %q", line)
		}
	}
}
