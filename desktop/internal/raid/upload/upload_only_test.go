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
	f := &testTransport{linked: true}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.SetServerScoring(true)
	if !m.Status().ServerScoring {
		t.Fatal("status does not carry the server-scoring flag")
	}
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
		t.Fatal("this release must ship with server scoring off")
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

// An upload-only job is a raid job: a restart keeps it.
func TestUploadOnlyJobSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	f := &testTransport{linked: true}
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	m.SetServerScoring(true)
	_, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	m.Close()
	again, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if again.Status().Pending != 1 {
		t.Fatalf("restart dropped the upload-only job: %+v", again.Status())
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
