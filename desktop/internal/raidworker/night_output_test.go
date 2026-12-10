package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"sync"
	"testing"
	"time"
)

// Fight-only helper for independently composing the invented fixture body.
func syntheticFightSegment(t *testing.T, raw []byte) []byte {
	t.Helper()
	start := bytes.Index(raw, []byte("  ENCOUNTER_START,"))
	end := bytes.LastIndex(raw, []byte("  ENCOUNTER_END,"))
	if start < 0 || end < start {
		t.Fatal("missing fixture bounds")
	}
	start = bytes.LastIndexByte(raw[:start], '\n') + 1
	end += bytes.IndexByte(raw[end:], '\n') + 1
	return raw[start:end]
}

// R2 bounds include the file/gap prelude, not only the encounter body, and run
// through the run's last consumed line (throughRunEnd), e.g. its zone exit.
func syntheticNightSegment(t *testing.T, raw []byte) []byte {
	t.Helper()
	end := bytes.LastIndex(raw, []byte("  ENCOUNTER_END,"))
	if end < 0 {
		t.Fatal("missing fixture end")
	}
	return raw[:throughRunEnd(t, raw, end+bytes.IndexByte(raw[end:], '\n')+1)]
}

// raw plus a later session's file header, an hour on: bytes after the run's
// zone exit that no night owns, so the night is a strict part of the input.
// Its stamp (nextSession) never occurs inside the run.
func withNextSession(t *testing.T, raw []byte) []byte {
	t.Helper()
	return append(append([]byte{}, raw...), shiftedLog(t, raw[:bytes.IndexByte(raw, '\n')+1], time.Hour)...)
}

const nextSession = "1/2/2026 20:00:00"

// The later night's published copy: the file header and the previous night's
// zone exit (restored context: the parser is outside at the range's start),
// then the gap and the later night's own lines.
func laterNightSegment(t *testing.T, previous, current []byte) []byte {
	t.Helper()
	header := previous[:bytes.IndexByte(previous, '\n')+1]
	segment := syntheticNightSegment(t, previous)
	exit := zoneExitLine(t, previous, "Synthetic Town")
	if !bytes.HasSuffix(segment, exit) {
		t.Fatal("fixture: the previous night must end with its zone exit")
	}
	gap := previous[len(segment):]
	return bytes.Join([][]byte{header, exit, gap, syntheticNightSegment(t, current)}, nil)
}
func outputWithFrame(t *testing.T, frame, complete []byte) []byte {
	t.Helper()
	body := syntheticFightSegment(t, frame)
	start := bytes.Index(frame, body)
	fights := syntheticFightSegment(t, complete)
	end := bytes.Index(complete, fights) + len(fights)
	return append(append([]byte{}, frame[:start]...), complete[end-len(fights):throughRunEnd(t, complete, end)]...)
}

// The store is shared across nights, just like the site's (raw_hash, source)
// primary key. A same-hash/different-manifest start must not silently overwrite
// an earlier publication (0028:447-448); new hashes supersede the night pointer.
type nightOutputStore struct {
	mu         sync.Mutex
	manifests  map[string]Manifest
	current    map[string]string
	superseded map[string][]string
	conflicts  int
}

func (s *nightOutputStore) serve(f *fakeSite, w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	var control struct {
		Action   string
		RawHash  string
		Manifest Manifest
	}
	_ = json.Unmarshal(body, &control)
	s.mu.Lock()
	defer s.mu.Unlock()
	if control.Action == "start" {
		m := control.Manifest
		if old, ok := s.manifests[m.RawHash]; ok && !reflect.DeepEqual(old, m) {
			s.conflicts++
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"upload_conflict"}`)
			return
		}
	}
	recorder := httptest.NewRecorder()
	f.serve(recorder, r)
	if recorder.Code == http.StatusOK {
		switch control.Action {
		case "start":
			s.manifests[control.Manifest.RawHash] = control.Manifest
		case "finish":
			if previous := s.current[f.night]; previous != "" && previous != control.RawHash {
				s.superseded[f.night] = append(s.superseded[f.night], previous)
			}
			s.current[f.night] = control.RawHash
		}
	}
	for key, values := range recorder.Header() {
		w.Header()[key] = values
	}
	w.WriteHeader(recorder.Code)
	_, _ = w.Write(recorder.Body.Bytes())
}

func newNightOutputStore() *nightOutputStore {
	return &nightOutputStore{manifests: map[string]Manifest{}, current: map[string]string{}, superseded: map[string][]string{}}
}

func outputConfig(t *testing.T, f *fakeSite, store *nightOutputStore, expected []byte) Config {
	t.Helper()
	analyses, err := Analyze(context.Background(), bytes.NewReader(expected), rules(t))
	if err != nil || len(analyses) != 1 || !analyses[0].matches(f.night) {
		t.Fatalf("expected segment not independently scoreable: %v runs=%d", err, len(analyses))
	}
	f.expected, f.revision = sum(expected), analyses[0].Revision
	c := mergeConfig(t, f)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		store.serve(f, w, r)
	}))
	t.Cleanup(srv.Close)
	c.SiteURL = srv.URL
	return c
}

func sharedNightSource(t *testing.T, f *fakeSite, raw []byte, ids []string) {
	t.Helper()
	m, z := fixtureManifest(raw)
	m.NightIDs = append([]string{}, ids...)
	path := "/source/shared"
	f.blobs[path] = z[0]
	f.sources[0] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: path, SignedURL: f.server.URL + path}}}
}

func assertNightOutput(t *testing.T, f *fakeSite, want, foreign []byte, roots []string) {
	t.Helper()
	got := unzipForTest(t, f.blobs["/put/raw/read"])
	if !bytes.Equal(got, want) || bytes.Contains(got, foreign) {
		t.Fatal("published whole reference or foreign-night line instead of exact night segment")
	}
	if f.manifest.RawHash != sum(got) || f.manifest.RawBytes != int64(len(got)) || !reflect.DeepEqual(f.manifest.NightIDs, []string{f.night}) {
		t.Fatal("output hash/length/single-night manifest not bound to published bytes")
	}
	actual, err := Analyze(context.Background(), bytes.NewReader(got), rules(t))
	if err != nil || len(actual) != 1 || !bytes.Equal(actual[0].Night.Bytes, unzipForTest(t, f.blobs["/put/draft/read"])) {
		t.Fatal("score(trimmed output) differs from the published canonical night", err)
	}
	// Cross-check the unchanged batch scoring path too, not just worker Analyze.
	legacy, err := analyzeLegacy(context.Background(), bytes.NewReader(got), rules(t))
	if err != nil || len(legacy) != 1 || !bytes.Equal(legacy[0].Night.Bytes, actual[0].Night.Bytes) {
		t.Fatal("trimmed streaming/batch score mismatch", err)
	}
	sort.Strings(roots)
	if !reflect.DeepEqual(f.coverage, roots) || len(f.reports) != 2 {
		t.Fatalf("lost verified provenance: roots=%v reports=%v", f.coverage, f.reports)
	}
	for _, report := range f.reports {
		if report.Status != "verified" {
			t.Fatal("a matching input was not verified", report)
		}
	}
}

func secondNightLog(t *testing.T, raw []byte) []byte {
	t.Helper()
	// A distinct roster gives distinct complete-boss identities, just as the
	// unchanged engine requires for independently addressable source nights.
	raw = bytes.ReplaceAll(raw, []byte("Player-999-FA001ABC"), []byte("Player-999-FA002ABC"))
	return shiftedLog(t, raw, 24*time.Hour)
}

func TestTwoNightReferencePublishesTrimmedOutputsAndResumes(t *testing.T) {
	first := syntheticLog(t, true, false)
	second := secondNightLog(t, syntheticLog(t, true, true))
	shared := append(append([]byte{}, first...), second...)
	firstSite := newFakeSite(t, first, syntheticLog(t, false, false))
	secondSite := newFakeSite(t, second, secondNightLog(t, syntheticLog(t, false, true)))
	ids := []string{firstSite.night, secondSite.night}
	store := newNightOutputStore()
	for i, f := range []*fakeSite{firstSite, secondSite} {
		t.Run([]string{"first", "second"}[i], func(t *testing.T) {
			sharedNightSource(t, f, shared, ids)
			want := syntheticNightSegment(t, first)
			if i == 1 {
				want = laterNightSegment(t, first, second)
			}
			c := outputConfig(t, f, store, want)
			f.failAt = "put"
			if _, err := Run(context.Background(), c, io.Discard); err == nil {
				t.Fatal("lost PUT reply did not interrupt publication")
			}
			st, err := openState(c.StateDir)
			if err != nil || st.pending[sum(want)].NightID != f.night {
				t.Fatalf("trimmed output intent not durable: %v", err)
			}
			firstManifest := f.manifest
			// The durable journal must rebuild the identical output without waiting.
			f.ready = false
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 1 || f.starts != 1 || f.puts != 3 || !reflect.DeepEqual(firstManifest, f.manifest) {
				t.Fatalf("non-deterministic or non-resumable trimmed publication: %+v %v starts=%d puts=%d", s, err, f.starts, f.puts)
			}
			foreign := []byte("Player-999-FA002ABC")
			if i == 1 {
				foreign = []byte("Player-999-FA001ABC")
			}
			assertNightOutput(t, f, want, foreign, []string{sum(shared), f.sources[1].Manifest.RawHash})
			st, err = openState(c.StateDir)
			if err != nil || len(st.pending) != 0 {
				t.Fatal("settled output still pending", err)
			}
		})
	}
	if store.conflicts != 0 || len(store.manifests) != 2 || len(store.current) != 2 || store.current[ids[0]] == store.current[ids[1]] {
		t.Fatalf("cross-night publication identity collision: %+v", store)
	}
}

func TestTwoNightOutputsGrowUnderNewHashesAndSupersede(t *testing.T) {
	first := syntheticLog(t, true, true, false)
	second := secondNightLog(t, first)
	shared := append(append([]byte{}, first...), second...)
	sites := []*fakeSite{
		newFakeSite(t, first, syntheticLog(t, false, true)),
		newFakeSite(t, second, secondNightLog(t, syntheticLog(t, false, true))),
	}
	ids := []string{sites[0].night, sites[1].night}
	store := newNightOutputStore()
	for i, f := range sites {
		sharedNightSource(t, f, shared, ids)
		want := syntheticNightSegment(t, first)
		if i == 1 {
			want = laterNightSegment(t, first, second)
		}
		c := outputConfig(t, f, store, want)
		s, err := Run(context.Background(), c, io.Discard)
		if err != nil || s.Merged != 1 {
			t.Fatalf("initial night %d: %+v %v", i, s, err)
		}
	}
	if len(store.current) != 2 || len(store.manifests) != 2 {
		t.Fatal("both original publications must exist before either grows")
	}
	for i, previous := range sites {
		oldHash := store.current[previous.night]
		baseline := unzipForTest(t, previous.blobs["/put/raw/read"])
		incoming := shiftedLog(t, syntheticLog(t, false, true, true), 2*time.Second)
		want := syntheticLog(t, true, true, true)
		foreign := []byte("Player-999-FA002ABC")
		if i == 1 {
			incoming, want = secondNightLog(t, incoming), secondNightLog(t, want)
			foreign = []byte("Player-999-FA001ABC")
		}
		grown := newFakeSite(t, baseline, incoming)
		// Retention has removed the original rows: the last published segment
		// is now the required baseline, carrying both original roots.
		grown.sources[0].Role = "baseline"
		grown.sources[0].Coverage = append([]string{}, previous.coverage...)
		want = outputWithFrame(t, baseline, want)
		c := outputConfig(t, grown, store, want)
		s, err := Run(context.Background(), c, io.Discard)
		if err != nil || s.Merged != 1 || s.Fallbacks != 0 || grown.night != previous.night {
			t.Fatalf("grown night %d: %+v %v", i, s, err)
		}
		roots := append(append([]string{}, previous.coverage...), sum(incoming))
		assertNightOutput(t, grown, want, foreign, roots)
		newHash := grown.manifest.RawHash
		if newHash == oldHash || store.current[grown.night] != newHash || !reflect.DeepEqual(store.superseded[grown.night], []string{oldHash}) {
			t.Fatal("growth did not publish new bytes and supersede the previous night pointer")
		}
		if store.manifests[oldHash].RawHash != oldHash {
			t.Fatal("growth rewrote or deleted immutable prior publication")
		}
		// An unchanged poll is not another publication.
		if s, err := Run(context.Background(), c, io.Discard); err != nil || s.Merged != 0 || grown.finishes != 1 {
			t.Fatalf("grown publication was repeated: %+v %v", s, err)
		}
	}
	if store.conflicts != 0 || len(store.manifests) != 4 || len(store.current) != 2 {
		t.Fatalf("growth collided across nights: manifests=%d current=%d conflicts=%d", len(store.manifests), len(store.current), store.conflicts)
	}
}

// A boss night with trash before it and a trailing trash pull plus tail lines
// after it, ended by the synthetic log's zone exit at 400 s. ending is appended
// after that exit. Returns the log and the run's lines through its last swing.
func trashPartialTailLog(t *testing.T, ending []byte) (raw, fightLines []byte) {
	t.Helper()
	raw = syntheticLog(t, true, false)
	var swing []byte
	for _, line := range bytes.SplitAfter(raw, []byte("\n")) {
		if bytes.Contains(line, []byte("  SWING_DAMAGE_LANDED,")) {
			swing = line
		}
	}
	if len(swing) == 0 {
		t.Fatal("fixture missing swing")
	}
	leading := shiftedLog(t, swing, -30500*time.Millisecond)
	tail := shiftedLog(t, swing, 31*time.Second)
	trailing := shiftedLog(t, swing, 59*time.Second)
	core := syntheticFightSegment(t, raw)
	lines := append(append(append(append([]byte{}, leading...), core...), tail...), trailing...)
	raw = append(bytes.Replace(raw, core, lines, 1), ending...)
	fightLines = append(append([]byte{}, raw[:bytes.Index(raw, leading)]...), lines...)
	return raw, fightLines
}

// The trim keeps the trash pulls, the partial and tail lines, and the zone exit
// that ended the run. With that exit the final trash pull ends with the run, as
// in the whole source, so the night publishes with the whole source's score.
// (16c8b69 refused this case while the trim stopped at the last fight line.)
func TestNightOutputKeepsTrashPartialAndTailLines(t *testing.T) {
	raw, fightLines := trashPartialTailLog(t, nil)
	want := raw[:throughRunEnd(t, raw, len(fightLines))]
	if !bytes.Equal(want, raw) || !bytes.HasPrefix(want, fightLines) {
		t.Fatal("fixture: the run must end with its zone exit right after the trailing pull")
	}
	whole, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(whole) != 1 {
		t.Fatal(err)
	}
	types, partial := nightPullFlags(t, whole[0].Night.Bytes)
	if len(types) != 3 || types[2] != "pull" || partial[2] {
		t.Fatalf("fixture: the source's final trash pull must be complete: %v %v", types, partial)
	}
	got, _ := trimAndAnalyze(t, raw, whole[0])
	if !bytes.Equal(got, want) {
		t.Fatal("night boundary dropped trash/partial/tail bytes or the run's zone exit")
	}
	f := newFakeSite(t, raw, syntheticLog(t, false, false))
	c := outputConfig(t, f, newNightOutputStore(), want)
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 {
		t.Fatalf("trimmed night with its zone exit was not published: %+v %v", s, err)
	}
	assertNightOutput(t, f, want, []byte(nextSession), []string{f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash})
	published := Analysis{Night: whole[0].Night}
	published.Night.Bytes = unzipForTest(t, f.blobs["/put/draft/read"])
	assertWholeNightEqual(t, whole[0], published)
	if _, partial := nightPullFlags(t, published.Night.Bytes); partial[2] {
		t.Fatal("published final trash pull is partial")
	}
}

// A re-entry within ReentryGapMs cancels the zone exit and the log then ends.
// The run goes on through the re-entry, its last consumed line, so the range
// keeps the exit and the re-entry: the final trash pull ends at that exit, as
// in the whole source, and the night publishes with the source's score.
// (dcf40ab refused this case: its range kept an exit only if uncancelled.)
func TestNightOutputPublishesAfterCancelledExit(t *testing.T) {
	plain, _ := trashPartialTailLog(t, nil)
	exit := plain[bytes.LastIndex(plain[:len(plain)-1], []byte("\n"))+1:]
	back := shiftedLog(t, bytes.Replace(exit, []byte(`ZONE_CHANGE,0,"Synthetic Town",0`), []byte(`ZONE_CHANGE,555,"Synthetic Hall",1`), 1), time.Duration(rules(t).Scoring.Fights.ReentryGapMs/2)*time.Millisecond)
	if bytes.Equal(back, exit) {
		t.Fatal("fixture: no re-entry line")
	}
	raw, fightLines := trashPartialTailLog(t, back)
	want := raw[:throughRunEnd(t, raw, len(fightLines))]
	if !bytes.Equal(want, raw) || !bytes.HasSuffix(want, append(append([]byte{}, exit...), back...)) {
		t.Fatal("fixture: the run must end with the exit and its re-entry")
	}
	whole, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(whole) != 1 {
		t.Fatal(err)
	}
	types, partial := nightPullFlags(t, whole[0].Night.Bytes)
	if len(types) != 3 || types[2] != "pull" || partial[2] {
		t.Fatalf("fixture: the source's final trash pull must be complete: %v %v", types, partial)
	}
	got, _ := trimAndAnalyze(t, raw, whole[0])
	if !bytes.Equal(got, want) {
		t.Fatal("night boundary stopped before the run's last line (the re-entry)")
	}
	f := newFakeSite(t, raw, syntheticLog(t, false, false))
	c := outputConfig(t, f, newNightOutputStore(), want)
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || f.starts != 1 {
		t.Fatalf("trimmed night through its re-entry was not published: %+v %v", s, err)
	}
	assertNightOutput(t, f, want, []byte(nextSession), []string{f.sources[0].Manifest.RawHash, f.sources[1].Manifest.RawHash})
	published := Analysis{Night: whole[0].Night}
	published.Night.Bytes = unzipForTest(t, f.blobs["/put/draft/read"])
	assertWholeNightEqual(t, whole[0], published)
}

// trashPartialTailLog with its zone exit replaced by line (a line naming
// nothing the run consumes), so line alone ends the run. Returns the log and
// the run's lines through its last swing (the range a trim can keep).
func trashTailEndedBy(t *testing.T, line string) (raw, fightLines []byte) {
	t.Helper()
	plain, fightLines := trashPartialTailLog(t, nil)
	exit := []byte(`ZONE_CHANGE,0,"Synthetic Town",0`)
	cut := bytes.LastIndex(plain[:len(plain)-1], []byte("\n")) + 1
	if !bytes.Contains(plain[cut:], exit) || !bytes.Equal(plain[:cut], fightLines) {
		t.Fatal("fixture: the run must end with its zone exit right after the trailing pull")
	}
	raw = append(append([]byte{}, plain[:cut]...), bytes.Replace(plain[cut:], exit, []byte(line), 1)...)
	if bytes.Equal(raw, plain) {
		t.Fatal("fixture: ending not replaced")
	}
	return raw, fightLines
}

// Positive control for the trim guard: a genuinely lossy trim is still refused.
// Another instance's zone-in ends the run right after the final trash pull, with
// no exit. That line (cut=false) closed the pull in the whole source, but it is
// the next run's zone-in, not this run's line, so the range stops at the pull's
// last swing and the trimmed bytes read as a log cut mid-pull.
func TestNightOutputRefusesLossyTrim(t *testing.T) {
	raw, fightLines := trashTailEndedBy(t, `ZONE_CHANGE,556,"Synthetic Crypt",1`)
	whole, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if err != nil || len(whole) != 1 {
		t.Fatal(err)
	}
	types, partial := nightPullFlags(t, whole[0].Night.Bytes)
	if len(types) != 3 || types[2] != "pull" || partial[2] {
		t.Fatalf("fixture: the source's final trash pull must be complete: %v %v", types, partial)
	}
	got, _ := trimAndAnalyze(t, raw, whole[0])
	if !bytes.Equal(got, fightLines) {
		t.Fatal("the next run's zone-in entered the published range")
	}
	f := newFakeSite(t, raw, syntheticLog(t, false, false))
	c := mergeConfig(t, f)
	s, err := Run(context.Background(), c, io.Discard)
	if s.Merged != 0 || f.starts != 0 || err == nil || err.Error() != "trimmed night differs from source: fights[2].partial" {
		t.Fatalf("lossy trim with a changed partial state was published: %+v %v", s, err)
	}
}

func TestUnchangedMultiNightBaselineStillTrims(t *testing.T) {
	first := syntheticLog(t, true, false)
	second := secondNightLog(t, syntheticLog(t, true, true))
	shared := append(append([]byte{}, first...), second...)
	f := newFakeSite(t, first, syntheticLog(t, false, false))
	sharedNightSource(t, f, shared, []string{f.night})
	old := []string{sum([]byte("old root one")), sum([]byte("old root two"))}
	f.sources[0].Role, f.sources[0].Coverage = "baseline", old
	want := syntheticNightSegment(t, first)
	c := outputConfig(t, f, newNightOutputStore(), want)
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || s.Fallbacks != 0 {
		t.Fatalf("unchanged baseline did not trim: %+v %v", s, err)
	}
	assertNightOutput(t, f, want, []byte("1/3/2026"), append(old, f.sources[1].Manifest.RawHash))
}

func TestCompositionEqualToInputStillPublishesOnlyNight(t *testing.T) {
	baseline := withNextSession(t, syntheticLog(t, true, true, false))
	complete := withNextSession(t, syntheticLog(t, true, true, true))
	f := newFakeSite(t, baseline, complete)
	old := []string{sum([]byte("prior root one")), sum([]byte("prior root two"))}
	f.sources[0].Role, f.sources[0].Coverage = "baseline", old
	want := syntheticNightSegment(t, complete)
	c := outputConfig(t, f, newNightOutputStore(), want)
	s, err := Run(context.Background(), c, io.Discard)
	if err != nil || s.Merged != 1 || s.Fallbacks != 0 || f.manifest.RawHash == sum(complete) {
		t.Fatalf("input-equal composition fell back to whole input: %+v %v", s, err)
	}
	assertNightOutput(t, f, want, []byte(nextSession), append(old, sum(complete)))
}

func TestTrimmedOutputRefusesChangedNightIdentity(t *testing.T) {
	first := syntheticLog(t, true, false)
	// The frozen engine numbers identical boss identities across a whole file.
	// A later repeated identity must not be silently relabelled after slicing.
	shared := append(append([]byte{}, first...), shiftedLog(t, first, 24*time.Hour)...)
	analyses, err := Analyze(context.Background(), bytes.NewReader(shared), rules(t))
	if err != nil || len(analyses) != 2 {
		t.Fatal("fixture must contain two engine runs", err)
	}
	f := newFakeSite(t, first, syntheticLog(t, false, false))
	f.night = analyses[1].NightID
	sharedNightSource(t, f, shared, []string{f.night})
	m, z := fixtureManifest(append(append([]byte{}, shared...), '\n'))
	m.NightIDs = []string{f.night}
	f.blobs["/source/1"] = z[0]
	f.sources[1] = Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "/source/1", SignedURL: f.server.URL + "/source/1"}}}
	_, err = Run(context.Background(), mergeConfig(t, f), io.Discard)
	if err != ErrNightIdentity || f.starts != 0 {
		t.Fatalf("changed segment identity was published: %v starts=%d", err, f.starts)
	}
}

func TestNightOutputStoreRejectsSameHashDifferentManifest(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	store := newNightOutputStore()
	m := f.sources[0].Manifest
	store.manifests[m.RawHash] = m
	m.NightIDs = []string{sum([]byte("different night"))}
	body, _ := json.Marshal(map[string]any{"action": "start", "manifest": m})
	w := httptest.NewRecorder()
	store.serve(f, w, httptest.NewRequest(http.MethodPost, workerBase+"upload", bytes.NewReader(body)))
	if w.Code != 409 || !bytes.Contains(w.Body.Bytes(), []byte("upload_conflict")) || store.conflicts != 1 || f.starts != 0 {
		t.Fatal("fake store failed to enforce immutable same-hash manifest")
	}
}
