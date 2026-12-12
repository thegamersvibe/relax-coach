package upload

import (
	"context"
	"strings"
	"sync"
	"testing"
)

// roleTransport answers /me with an identity the test can change while the
// manager runs.
type roleTransport struct {
	*testTransport
	roleMu   sync.Mutex
	identity Identity
}

func (f *roleTransport) Me(context.Context) (Identity, error) {
	f.add("me")
	f.roleMu.Lock()
	defer f.roleMu.Unlock()
	return f.identity, nil
}
func (f *roleTransport) setRole(role string) {
	f.roleMu.Lock()
	defer f.roleMu.Unlock()
	f.identity = Identity{Role: role, IsOfficer: role == "officer" || role == "admin", ServerScoring: true}
}

// #163 (a): the officer check runs again at send time. A device that was an
// officer when the upload-only job was queued and is a member when the worker
// sends it uploads nothing; the job is handled as refused (removed, with a
// notice that stays), and a member's scored raw upload still goes out.
func TestUploadOnlyRechecksOfficerAtSend(t *testing.T) {
	f := &roleTransport{testTransport: &testTransport{linked: true}}
	f.setRole("officer")
	dir := t.TempDir()
	m, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("control: not an officer at enqueue: %v", err)
	}
	_, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	f.setRole("member")
	f.calls = nil
	m.Start()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Role == "member" })
	if calls := f.seen(); strings.Contains(calls, "raw") {
		t.Fatalf("a member's upload-only job was sent: %s", calls)
	}
	if s.Message != UploadOnlyOfficersOnly || s.PackMessage != UploadOnlyOfficersOnly {
		t.Fatalf("refusal not reported: message %q notice %q", s.Message, s.PackMessage)
	}
	if st := queuedJobs(t, dir); len(st.Jobs) != 0 || st.PackNotice != UploadOnlyOfficersOnly {
		t.Fatalf("refused upload-only job kept or notice not saved: %+v", st)
	}
	if strings.Contains(s.Message, "scores this night") || s.Message == UploadOnlyDone {
		t.Fatalf("refused job ended on the upload-only done line: %q", s.Message)
	}

	// A member's scored raw upload is unchanged.
	scored := rawInput(t, []byte("other synthetic\n"))
	if err = m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && strings.Contains(s.Message, "uploaded") })
	if calls := f.seen(); !strings.Contains(calls, "night") || !strings.Contains(calls, "raw") {
		t.Fatalf("a member's scored upload did not go out: %s", calls)
	}
}

// An upload-only job whose raw transfer already started under an officer and
// is refused at a later send is retired like any stopped raw: the site copy is
// abandoned, nothing more is sent.
func TestUploadOnlyStartedThenDemotedIsAbandoned(t *testing.T) {
	f := &roleTransport{testTransport: &testTransport{linked: true}}
	f.setRole("officer")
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
	// Persist the job as started (an interrupted officer transfer).
	m.mu.Lock()
	s := m.state
	s.Jobs = append([]queued(nil), s.Jobs...)
	frozen := s.Jobs[0].Input
	s.Jobs[0].Started, s.Jobs[0].RawInput = true, &frozen
	if err := m.saveLocked(s); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	m.mu.Unlock()
	m.Close()

	f.setRole("member")
	f.calls = nil
	again, err := newManager(dir, f, true)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	again.Start()
	waitStatus(t, again, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Role == "member" })
	again.Wake()
	waitStatus(t, again, func(Status) bool { return strings.Contains(f.seen(), "abandon") })
	if calls := f.seen(); strings.Contains(calls, "raw") {
		t.Fatalf("a demoted started upload-only job was sent: %s", calls)
	}
}

// The client sends an upload-only input only when the manager vouched, at send
// time, that the device is an officer's; a scored input needs no such word.
func TestClientRefusesUploadOnlyWithoutOfficerCheck(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	_, found := foundInput(t, []byte("synthetic\n"))
	on := context.WithValue(context.Background(), serverScoringKey{}, true)
	for _, ctx := range []context.Context{on, context.WithValue(on, uploadOnlyOfficerKey{}, false)} {
		if err := c.UploadRaw(ctx, found); err == nil || err.Error() != UploadOnlyOfficersOnly || len(f.calls) != 0 {
			t.Fatalf("client sent an upload-only input without the officer check: err=%v calls=%v", err, f.calls)
		}
	}
	if err := c.UploadRaw(context.WithValue(on, uploadOnlyOfficerKey{}, true), found); err != nil || len(f.calls) == 0 {
		t.Fatalf("client refused a vouched upload-only input: err=%v calls=%v", err, f.calls)
	}
}
