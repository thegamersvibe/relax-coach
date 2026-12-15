package upload

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// #190: an applied /me answer belongs to the device link that produced it.
// Device A is testToken; device B is a replacement link made by PollLink.
const relinkTokenB = "synthetic-device-b"

const (
	relinkOfficerOn      = `{"role":"officer","isOfficer":true,"serverScoring":true}`
	relinkOfficerOff     = `{"role":"officer","isOfficer":true,"serverScoring":false}`
	relinkOfficerUnknown = `{"role":"officer","isOfficer":true}`
	relinkMember         = `{"role":"member","isOfficer":false,"serverScoring":true}`
	relinkNonMember      = `{"role":"raider","isOfficer":false,"serverScoring":true}`
	relinkMalformed      = `{"role":`
)

// relinkSite is one site with two device links: the link routes approve B,
// /me answers per device, and the raw routes are rawContractFake's. The fake
// site accepts B's raw upload too: the check under test is the client's.
type relinkSite struct {
	raw              *rawContractFake
	mu               sync.Mutex
	url              string
	me               map[string]string // device token -> /me body
	calls            map[string][]string
	holdPath         string // the next request for this path by A is held
	held             string // the held request's /me body once released
	entered, release chan struct{}
}

func newRelinkSite(t *testing.T) (*Client, *relinkSite) {
	t.Helper()
	f := &rawContractFake{t: t, objects: map[string][]byte{}, interrupt: -1, corrupt: -1}
	s := &relinkSite{raw: f, me: map[string]string{testToken: relinkOfficerOn}, calls: map[string][]string{}, entered: make(chan struct{}), release: make(chan struct{})}
	c, srv := testClient(t, s.serve)
	s.url, f.url = srv.URL, srv.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		select {
		case <-s.release:
		default:
			close(s.release)
		}
	})
	return c, s
}

func (s *relinkSite) serve(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	s.calls[token] = append(s.calls[token], r.Method+" "+r.URL.Path)
	hold := token == testToken && s.holdPath != "" && r.URL.Path == s.holdPath
	if hold {
		s.holdPath = ""
	}
	body := s.me[token]
	s.mu.Unlock()
	if hold {
		close(s.entered)
		select {
		case <-s.release:
		case <-r.Context().Done():
			return
		}
		s.mu.Lock()
		if s.held != "" {
			body = s.held
		}
		s.mu.Unlock()
	}
	switch r.URL.Path {
	case "/api/companion/link/start":
		reply(w, 200, map[string]any{"code": "ABCD2345", "pollToken": "synthetic-poll", "expiresAt": time.Now().Add(time.Minute).UTC().Format(time.RFC3339), "approveUrl": s.url + "/link?code=ABCD2345"})
		return
	case "/api/companion/link/poll":
		reply(w, 200, map[string]any{"status": "approved", "deviceToken": relinkTokenB, "deviceId": "synthetic-device-b"})
		return
	case "/api/companion/me":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
		return
	}
	if token == relinkTokenB {
		r.Header.Set("Authorization", "Bearer "+testToken)
	}
	s.raw.serve(w, r)
}

// count is the number of requests device token made whose method and path
// contain part.
func (s *relinkSite) count(token, part string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, c := range s.calls[token] {
		if strings.Contains(c, part) {
			n++
		}
	}
	return n
}

func (s *relinkSite) puts() int {
	s.raw.mu.Lock()
	defer s.raw.mu.Unlock()
	return len(s.raw.puts)
}

// relinkB completes a link for device B, as Settings' link flow does
// (PollLink saves the new device token), and sets B's /me answer.
func relinkB(t *testing.T, c *Client, s *relinkSite, bMe string) {
	t.Helper()
	s.mu.Lock()
	s.me[relinkTokenB] = bMe
	s.mu.Unlock()
	link, err := c.StartLink(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if done, err := c.PollLink(context.Background(), link); err != nil || !done {
		t.Fatalf("link B: %t %v", done, err)
	}
}

func relinkWaitEntered(t *testing.T, s *relinkSite) {
	t.Helper()
	select {
	case <-s.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("held request never arrived")
	}
}

// relinkQueue links A (officer/on), queues an upload-only log and returns the
// manager, not started. The backoff is an hour: no timer sends anything.
func relinkQueue(t *testing.T, c Transport) (*Manager, RawInput) {
	t.Helper()
	m, err := newManager(t.TempDir(), c, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	m.retryBase = time.Hour
	if ok, err := m.Officer(context.Background()); !ok || err != nil {
		t.Fatalf("A officer/on: %t %v", ok, err)
	}
	_, found := foundInput(t, []byte("synthetic\n"))
	if err := m.Enqueue(found); err != nil {
		t.Fatal(err)
	}
	return m, found
}

// relinkCase is one answer of B's /me and what the queued upload-only job
// must then do.
type relinkCase struct {
	name, me string
	send     bool // only B member/on or officer/on uploads
}

var relinkCases = []relinkCase{
	{"non-member", relinkNonMember, false},
	{"officer-off", relinkOfficerOff, false},
	{"officer-unknown", relinkOfficerUnknown, false},
	{"officer-on", relinkOfficerOn, true},
	{"member-on", relinkMember, true},
}

// relinkVerdict waits for the job to be decided, then checks it: only B member or
// officer/on starts a raw upload and PUTs it; a refusal is B's own /me's.
func relinkVerdict(t *testing.T, m *Manager, s *relinkSite, tc relinkCase) {
	t.Helper()
	// Watch the site, not Status, until B is asked or a raw PUT lands:
	// Status also notices a relink, and the worker and client must on their own.
	for deadline := time.Now().Add(5 * time.Second); s.puts() == 0 && s.count(relinkTokenB, "/api/companion/me") == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	settle(m, 5*time.Second, func(st Status) bool {
		if st.Busy {
			return false
		}
		if tc.send {
			return st.Pending == 0
		}
		return s.count(relinkTokenB, "/api/companion/me") != 0 && (st.Pending == 0 || tc.me == relinkOfficerUnknown)
	})
	time.Sleep(200 * time.Millisecond) // a late send would show here
	st := m.Status()
	bMe, bStarts, aStarts, puts := s.count(relinkTokenB, "/api/companion/me"), s.count(relinkTokenB, "/upload/start"), s.count(testToken, "/upload/start"), s.puts()
	got := func() string {
		return fmt.Sprintf("%s: A_me=%d B_me=%d A_starts=%d B_starts=%d PUTs=%d pending=%d message=%q", tc.name, s.count(testToken, "/api/companion/me"), bMe, aStarts, bStarts, puts, st.Pending, st.Message)
	}
	if aStarts != 0 {
		t.Fatalf("A's link started a raw upload: %s", got())
	}
	if tc.send {
		if bStarts != 1 || puts != 1 || st.Pending != 0 {
			t.Fatalf("B officer/on control did not upload: %s", got())
		}
		return
	}
	if bStarts != 0 || puts != 0 {
		t.Fatalf("an old link's answer authorized B's upload-only send: %s", got())
	}
	if bMe == 0 {
		t.Fatalf("B's /me was never asked: %s", got())
	}
	if tc.me == relinkOfficerUnknown && st.Pending != 1 {
		t.Fatalf("B officer/unknown did not hold the job: %s", got())
	}
	if tc.me != relinkOfficerUnknown && st.Pending != 0 {
		t.Fatalf("B's refusal left the job queued: %s", got())
	}
}

// buiden's sequence (#190): A officer/on queues an upload-only log; the
// worker's /me is held; a newer Officer check answers A officer/on and the same
// log is enqueued again; a link for device B completes, then Wake; A's held
// /me returns a body the client cannot read. The superseded failure falls back
// to the newest applied answer, which is A's: it must not authorize B's send.
// B's own /me decides: a non-member role, officer/off and officer/unknown send nothing;
// officer/on and member/on (the controls) upload.
func TestUploadOnlyRelinkMalformedMeRefusesB(t *testing.T) {
	for _, tc := range relinkCases {
		t.Run(tc.name, func(t *testing.T) {
			c, s := newRelinkSite(t)
			m, found := relinkQueue(t, c)
			s.mu.Lock()
			s.holdPath, s.held = "/api/companion/me", relinkMalformed
			s.mu.Unlock()
			m.Start()
			relinkWaitEntered(t, s)
			if ok, err := m.Officer(context.Background()); !ok || err != nil {
				t.Fatalf("newer A officer/on: %t %v", ok, err)
			}
			if err := m.Enqueue(found); err != nil {
				t.Fatal(err)
			}
			relinkB(t, c, s, tc.me)
			m.Wake()
			close(s.release)
			relinkVerdict(t, m, s, tc)
		})
	}
}

// The same window with A's held /me succeeding (officer/on) after the link
// changed to B: A's answer is not B's and must not authorize B's send.
func TestUploadOnlyRelinkHeldMeSucceedsRefusesB(t *testing.T) {
	for _, tc := range relinkCases {
		t.Run(tc.name, func(t *testing.T) {
			c, s := newRelinkSite(t)
			m, _ := relinkQueue(t, c)
			s.mu.Lock()
			s.holdPath, s.held = "/api/companion/me", relinkOfficerOn
			s.mu.Unlock()
			m.Start()
			relinkWaitEntered(t, s)
			relinkB(t, c, s, tc.me)
			m.Wake()
			close(s.release)
			relinkVerdict(t, m, s, tc)
		})
	}
}

// relinkAtRaw relinks to device B just before the raw upload starts: after
// the worker's last check of A's answer, before the client sends anything.
type relinkAtRaw struct {
	*Client
	once   sync.Once
	relink func()
}

func (r *relinkAtRaw) UploadRaw(ctx context.Context, in RawInput) error {
	r.once.Do(r.relink)
	return r.Client.UploadRaw(ctx, in)
}

// A's /me answered officer/on and the link changes to B right before the raw
// upload: the raw upload is bound to the link that answered, so it refuses
// instead of sending with B's token, and B's own /me decides.
func TestUploadOnlyRelinkBeforeRawRefusesB(t *testing.T) {
	for _, tc := range relinkCases {
		t.Run(tc.name, func(t *testing.T) {
			c, s := newRelinkSite(t)
			tr := &relinkAtRaw{Client: c}
			tr.relink = func() { relinkB(t, c, s, tc.me) }
			m, _ := relinkQueue(t, tr)
			m.Start()
			relinkVerdict(t, m, s, tc)
		})
	}
}

// The client binds an upload-only transfer to the token it started with, as
// night and pack uploads do: a link that changes while the transfer runs stops
// it at the next site request; no control request goes out with B's token.
func TestUploadOnlyRawBindsToken(t *testing.T) {
	c, s := newRelinkSite(t)
	_, found := foundInput(t, []byte("synthetic\n"))
	s.mu.Lock()
	s.holdPath = "/api/raid-logs/upload/start"
	s.mu.Unlock()
	ctx := context.WithValue(context.WithValue(context.Background(), serverScoringKey{}, true), uploadOnlyMemberKey{}, true)
	done := make(chan error, 1)
	go func() { done <- c.UploadRaw(ctx, found) }()
	relinkWaitEntered(t, s)
	relinkB(t, c, s, relinkOfficerOn)
	close(s.release)
	var err error
	select {
	case err = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("upload did not return")
	}
	if err == nil || s.count(relinkTokenB, "/api/raid-logs/") != 0 {
		t.Fatalf("an upload-only transfer went on with a changed link: err=%v B=%v", err, s.calls[relinkTokenB])
	}
}

// A relink forgets the old link's answer at once: Settings no longer shows
// A's role or switch, and the next Officer check asks B.
func TestUploadOnlyRelinkForgetsOldAnswer(t *testing.T) {
	c, s := newRelinkSite(t)
	m, _ := relinkQueue(t, c)
	relinkB(t, c, s, relinkMember)
	if st := m.Status(); st.ServerScoring || st.IsOfficer || st.Role != "" {
		t.Fatalf("status keeps the old link's answer after a relink: %+v", st)
	}
	if ok, err := m.Officer(context.Background()); ok || err != nil || s.count(relinkTokenB, "/api/companion/me") != 1 {
		t.Fatalf("Officer after a relink: %t %v B_me=%d", ok, err, s.count(relinkTokenB, "/api/companion/me"))
	}
}

// A's /me left the upload-only job held (site unknown) with an hour's
// backoff; a relink then Wake asks B's /me now, and B officer/on uploads.
func TestUploadOnlyRelinkAsksNewLinkDespiteHold(t *testing.T) {
	c, s := newRelinkSite(t)
	m, _ := relinkQueue(t, c)
	s.mu.Lock()
	s.me[testToken] = relinkOfficerUnknown
	s.mu.Unlock()
	m.Start()
	waitStatus(t, m, func(st Status) bool { return !st.Busy && st.Message == UploadOnlySiteHeld })
	relinkB(t, c, s, relinkOfficerOn)
	m.Wake()
	relinkVerdict(t, m, s, relinkCase{"held-then-relink", relinkOfficerOn, true})
	if s.count(relinkTokenB, "/api/companion/me") == 0 {
		t.Fatal("B's /me was never asked")
	}
}

// An Officer check whose /me was asked for A and answers officer/on after the
// link changed to B: the answer is A's, so it neither reports nor applies.
func TestUploadOnlyRelinkOfficerAnswerNotApplied(t *testing.T) {
	c, s := newRelinkSite(t)
	m, err := newManager(t.TempDir(), c, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	s.mu.Lock()
	s.holdPath = "/api/companion/me"
	s.mu.Unlock()
	type answer struct {
		ok  bool
		err error
	}
	done := make(chan answer, 1)
	go func() { ok, err := m.Officer(context.Background()); done <- answer{ok, err} }()
	relinkWaitEntered(t, s)
	relinkB(t, c, s, relinkMember)
	close(s.release)
	var a answer
	select {
	case a = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Officer did not return")
	}
	if st := m.Status(); a.ok || st.ServerScoring || st.IsOfficer || st.Role != "" {
		t.Fatalf("A's answer applied after the relink: ok=%t err=%v status=%+v", a.ok, a.err, st)
	}
}
