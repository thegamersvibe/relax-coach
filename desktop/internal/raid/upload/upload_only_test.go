package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// identityTransport answers /me with a chosen identity.
type identityTransport struct {
	*testTransport
	identity Identity
	meErr    error
}

func (f *identityTransport) Me(context.Context) (Identity, error) {
	f.add("me")
	return f.identity, f.meErr
}

// foundInput is the upload-only twin of rawInput: the same log, night id,
// logger and source digest, named by the find pass instead of a night file.
func foundInput(t *testing.T, b []byte) (RawInput, RawInput) {
	t.Helper()
	scored := rawInput(t, b)
	return scored, RawInput{Path: scored.Path, Found: &Found{NightIDs: []string{strings.Repeat("a", 64)}, Logger: "Example-Logger-Realm", Source: Digest{SHA256: sum(b), Bytes: int64(len(b))}}}
}

// The manifest the site binds (ids, logger, hash, parts) is the same whether
// the nights come from night files or from the find pass.
func TestFoundManifestEqualsNightFileManifest(t *testing.T) {
	raw := []byte(strings.Repeat("synthetic combat line\r\n", 300000))
	scored, found := foundInput(t, raw)
	scored.Boundaries = []int64{int64(len("synthetic combat line\r\n")) * 3}
	found.Boundaries = scored.Boundaries
	a, err := Prepare(context.Background(), t.TempDir(), scored, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Prepare(context.Background(), t.TempDir(), found, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if !reflect.DeepEqual(a.Manifest, b.Manifest) || len(a.Manifest.NightIDs) != 1 {
		t.Fatalf("manifests differ:\n%+v\n%+v", a.Manifest, b.Manifest)
	}
}

// A found input is checked as strictly as a night file's header.
func TestFoundInputRefusals(t *testing.T) {
	_, good := foundInput(t, []byte("synthetic\n"))
	mutate := map[string]func(*RawInput){
		"no ids":           func(in *RawInput) { in.Found.NightIDs = nil },
		"bad id":           func(in *RawInput) { in.Found.NightIDs = []string{"A" + strings.Repeat("a", 63)} },
		"no logger":        func(in *RawInput) { in.Found.Logger = "" },
		"long logger":      func(in *RawInput) { in.Found.Logger = strings.Repeat("x", 257) },
		"no source":        func(in *RawInput) { in.Found.Source = Digest{} },
		"oversized source": func(in *RawInput) { in.Found.Source.Bytes = RawMaxBytes + 1 },
		"too many nights": func(in *RawInput) {
			in.Found.NightIDs = nil
			for i := 0; i < 101; i++ {
				in.Found.NightIDs = append(in.Found.NightIDs, sum([]byte{byte(i)}))
			}
		},
		"night files too": func(in *RawInput) { scored, _ := foundInput(t, []byte("synthetic\n")); in.Nights = scored.Nights },
	}
	for name, change := range mutate {
		in := good
		f := *good.Found
		f.NightIDs = append([]string(nil), f.NightIDs...)
		in.Found = &f
		change(&in)
		if _, _, _, err := inputMetadata(in); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	in := good
	in.Found = &Found{NightIDs: []string{strings.Repeat("c", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)}, Logger: good.Found.Logger, Source: good.Found.Source}
	ids, source, logger, err := inputMetadata(in)
	if err != nil || !reflect.DeepEqual(ids, []string{strings.Repeat("b", 64), strings.Repeat("c", 64)}) || source != good.Found.Source || logger != good.Found.Logger {
		t.Fatalf("ids=%v source=%v logger=%q err=%v", ids, source, logger, err)
	}
}

// A scored input's persisted shape (and so its job id) is unchanged.
func TestScoredInputJSONHasNoFoundKey(t *testing.T) {
	scored, _ := foundInput(t, []byte("synthetic\n"))
	data, err := json.Marshal(scored)
	if err != nil || strings.Contains(string(data), `"Found"`) {
		t.Fatalf("%s %v", data, err)
	}
}

// With server scoring live, an upload-only job sends the raw log alone (no
// night file, no pack) and ends on the one upload-only line.
func TestUploadOnlyJobSendsRawOnly(t *testing.T) {
	f := &identityTransport{testTransport: &testTransport{linked: true}, identity: Identity{Role: "officer", IsOfficer: true, ServerScoring: true}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.SetServerScoring(true)
	siteAnswered(t, m)
	if !m.Status().ServerScoring {
		t.Fatal("status does not carry the server-scoring flag")
	}
	f.calls = nil
	_, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	m.Start()
	s := waitStatus(t, m, func(s Status) bool {
		return s.Pending == 0 && !s.Busy && s.Message != "" && !strings.HasPrefix(s.Message, "Waiting")
	})
	if s.Message != UploadOnlyDone || f.seen() != "me,raw" {
		t.Fatalf("message %q calls %s", s.Message, f.seen())
	}
}

// With server scoring off (this release), the manager refuses an upload-only
// input, and a scored upload never shows the upload-only line.
func TestServerScoringOffRefusesUploadOnly(t *testing.T) {
	if ServerScoringLive {
		t.Skip("flag-on build (-tags serverscoringlive); TestServerScoringFlagIsABuildTag pins the default off")
	}
	f := &testTransport{linked: true}
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Status().ServerScoring {
		t.Fatal("a new manager starts with server scoring on")
	}
	scored, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err == nil || m.Status().Pending != 0 {
		t.Fatalf("upload-only queued with server scoring off: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "upload-state.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a refused upload-only input was persisted")
	}
	if err = m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && strings.Contains(s.Message, "uploaded") })
	if s.Message == UploadOnlyDone || strings.Contains(s.Message, "scores this night") {
		t.Fatalf("upload-only line shown with server scoring off: %q", s.Message)
	}
}

// foundQueue persists one upload-only job as a build with server scoring on
// queues it, and returns the queue directory.
func foundQueue(t *testing.T, f *testTransport) string {
	t.Helper()
	f.site = true
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	siteAnswered(t, m)
	_, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	m.Close()
	return dir
}

// queuedJobs reads the persisted queue.
func queuedJobs(t *testing.T, dir string) uploadState {
	t.Helper()
	var st uploadState
	data, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if err != nil || json.Unmarshal(data, &st) != nil {
		t.Fatal("upload state", err)
	}
	return st
}

// An upload-only job is a raid job: a restart with server scoring on keeps it.
func TestUploadOnlyJobSurvivesRestart(t *testing.T) {
	f := &testTransport{linked: true}
	dir := foundQueue(t, f)
	again, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if s := again.Status(); s.Pending != 1 || s.PackMessage != "" {
		t.Fatalf("restart with server scoring on dropped the upload-only job: %+v", s)
	}
}

// A queue a build with server scoring on wrote, loaded by a build with it off
// (a downgrade): the upload-only job is removed at load, the removal is saved
// with a notice, and nothing is uploaded. The local log is untouched.
func TestServerScoringOffDropsQueuedUploadOnlyJob(t *testing.T) {
	f := &testTransport{linked: true}
	dir := foundQueue(t, f)
	f.calls = nil
	m, err := newManager(dir, f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if s := m.Status(); s.Pending != 0 || s.PackMessage != UploadOnlyRemoved {
		t.Fatalf("server scoring off kept the upload-only job: pending=%d notice=%q", s.Pending, s.PackMessage)
	}
	if st := queuedJobs(t, dir); len(st.Jobs) != 0 || st.PackNotice != UploadOnlyRemoved {
		t.Fatalf("removal not saved: %+v", st)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Role != "" && !s.Busy })
	if calls := f.seen(); strings.Contains(calls, "raw") || strings.Contains(calls, "night") {
		t.Fatalf("removed upload-only job was uploaded: %s", calls)
	}
}

// Removing upload-only jobs keeps every scored job queued beside them.
func TestServerScoringOffKeepsScoredJobs(t *testing.T) {
	f := &testTransport{linked: true}
	dir := foundQueue(t, f)
	on, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	scored := rawInput(t, []byte("other synthetic\n"))
	if err = on.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	on.Close()
	off, err := newManager(dir, f, false)
	if err != nil {
		t.Fatal(err)
	}
	defer off.Close()
	st := queuedJobs(t, dir)
	if off.Status().Pending != 1 || len(st.Jobs) != 1 || st.Jobs[0].Input.Path != scored.Path || st.Jobs[0].Input.Found != nil {
		kinds := []string{}
		for _, j := range st.Jobs {
			kinds = append(kinds, map[bool]string{true: "upload-only", false: "scored"}[j.Input.Found != nil])
		}
		t.Fatalf("want the scored job alone, queue holds %v", kinds)
	}
}

// Defence in depth: a manager whose switch turns off with an upload-only job
// already loaded never runs it.
func TestServerScoringOffNeverRunsUploadOnlyJob(t *testing.T) {
	f := &testTransport{linked: true, site: true}
	m, err := newManager(t.TempDir(), f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	siteAnswered(t, m)
	_, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	m.SetServerScoring(false)
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Role != "" && !s.Busy })
	time.Sleep(50 * time.Millisecond)
	if calls := f.seen(); strings.Contains(calls, "raw") {
		t.Fatalf("upload-only job ran with server scoring off: %s", calls)
	}
}

// Defence in depth: the client refuses an upload-only input before any site
// call unless the manager's switch says server scoring is on.
func TestClientRefusesUploadOnlyWhenOff(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	_, found := foundInput(t, []byte("synthetic\n"))
	for _, ctx := range []context.Context{context.Background(), context.WithValue(context.Background(), serverScoringKey{}, false)} {
		if err := c.UploadRaw(ctx, found); err == nil || err.Error() != UploadOnlyOff || len(f.calls) != 0 {
			t.Fatalf("client sent an upload-only input with server scoring off: err=%v calls=%v", err, f.calls)
		}
	}
	if err := c.UploadRaw(context.WithValue(context.WithValue(context.Background(), serverScoringKey{}, true), uploadOnlyOfficerKey{}, true), found); err != nil || len(f.calls) == 0 {
		t.Fatalf("client refused an upload-only input with server scoring on: err=%v calls=%v", err, f.calls)
	}
}

// Officer is the device link's officer role, read fresh from the site.
func TestManagerOfficerUsesLinkRole(t *testing.T) {
	for _, c := range []struct {
		id   Identity
		err  error
		want bool
	}{
		{Identity{Role: "officer", IsOfficer: true}, nil, true},
		{Identity{Role: "admin", IsOfficer: true}, nil, true},
		{Identity{Role: "member", IsOfficer: false}, nil, false},
		{Identity{Role: "member", IsOfficer: true}, nil, false},
		{Identity{Role: "officer", IsOfficer: false}, nil, false},
		{Identity{}, errors.New("offline"), false},
	} {
		f := &identityTransport{testTransport: &testTransport{linked: true}, identity: c.id, meErr: c.err}
		m, err := NewManager(t.TempDir(), f)
		if err != nil {
			t.Fatal(err)
		}
		got, err := m.Officer(context.Background())
		m.Close()
		if got != c.want || (c.err != nil) != (err != nil) || f.seen() != "me" {
			t.Errorf("%+v: officer=%v err=%v calls=%s", c.id, got, err, f.seen())
		}
	}
	m, err := NewManager(t.TempDir(), &identityTransport{testTransport: &testTransport{linked: false}, identity: Identity{Role: "officer", IsOfficer: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if ok, err := m.Officer(context.Background()); ok || err == nil {
		t.Fatal("an unlinked app passed the officer check")
	}
}
