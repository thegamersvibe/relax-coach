package upload

import (
	"context"
	"testing"
	"time"
)

// #190 round 2: a relink stops the old link's upload-only transfer before its
// storage PUT, and a refusal to a request made under the new link keeps its
// normal handling (a quota refusal arms the six-hour wait).

func relinkStored(s *relinkSite) int {
	s.raw.mu.Lock()
	defer s.raw.mu.Unlock()
	return len(s.raw.objects)
}

// buiden's probe: A's start is held, B links (officer/unknown) and an Officer
// check answers it; A's start then returns. No byte of the log may reach
// storage after the site said unknown, and the job stays held.
func TestUploadOnlyRelinkNoPutAfterUnknown(t *testing.T) {
	c, s := newRelinkSite(t)
	m, _ := relinkQueue(t, c)
	s.mu.Lock()
	s.holdPath = "/api/raid-logs/upload/start"
	s.mu.Unlock()
	m.Start()
	relinkWaitEntered(t, s)
	relinkB(t, c, s, relinkOfficerUnknown)
	m.Wake()
	if ok, e := m.Officer(context.Background()); !ok || e != nil || m.ServerScoring() {
		t.Fatal(ok, e)
	}
	close(s.release)
	waitStatus(t, m, func(st Status) bool { return !st.Busy })
	time.Sleep(200 * time.Millisecond) // a late PUT would show here
	pending := m.Status().Pending
	m.Close()
	if s.puts() != 0 || relinkStored(s) != 0 || pending != 1 {
		t.Fatalf("PUT began after the relink: PUTs=%d stored=%d pending=%d", s.puts(), relinkStored(s), pending)
	}
}

// The same with no Officer call: B's own /me (a non-member role, officer/off,
// officer/unknown) decides, and A's started transfer sends no PUT.
func TestUploadOnlyRelinkNoPutWithoutOfficer(t *testing.T) {
	for _, tc := range relinkCases {
		if tc.send {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			c, s := newRelinkSite(t)
			m, _ := relinkQueue(t, c)
			s.mu.Lock()
			s.holdPath = "/api/raid-logs/upload/start"
			s.mu.Unlock()
			m.Start()
			relinkWaitEntered(t, s)
			relinkB(t, c, s, tc.me)
			m.Wake()
			close(s.release)
			settled := settle(m, 5*time.Second, func(st Status) bool {
				return !st.Busy && s.count(relinkTokenB, "/api/companion/me") != 0
			})
			if settled.Busy || s.count(relinkTokenB, "/api/companion/me") == 0 {
				t.Fatal("worker did not settle after asking the new link")
			}
			time.Sleep(200 * time.Millisecond) // a late PUT would show here
			st := m.Status()
			if s.puts() != 0 || relinkStored(s) != 0 || s.count(relinkTokenB, "/upload/start") != 0 {
				t.Fatalf("%s: PUT after the relink: PUTs=%d stored=%d B_starts=%d pending=%d message=%q", tc.name, s.puts(), relinkStored(s), s.count(relinkTokenB, "/upload/start"), st.Pending, st.Message)
			}
		})
	}
}

// The client checks the link again right before the storage PUT: a relink
// while the start request was out sends no part to storage.
func TestUploadOnlyRawNoPutAfterRelink(t *testing.T) {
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
	if err == nil || s.puts() != 0 || relinkStored(s) != 0 {
		t.Fatalf("a storage PUT went out after the relink: err=%v PUTs=%d stored=%d", err, s.puts(), relinkStored(s))
	}
}

// blockingRaw holds an upload-only transfer until its context ends.
type blockingRaw struct {
	*Client
	entered, stopped chan struct{}
}

func (b *blockingRaw) UploadRaw(ctx context.Context, _ RawInput) error {
	close(b.entered)
	<-ctx.Done()
	close(b.stopped)
	return ctx.Err()
}

// The manager stops a running upload-only transfer as soon as it sees the
// link change, as a site rollback does.
func TestUploadOnlyRelinkCancelsTransfer(t *testing.T) {
	c, s := newRelinkSite(t)
	tr := &blockingRaw{Client: c, entered: make(chan struct{}), stopped: make(chan struct{})}
	m, _ := relinkQueue(t, tr)
	m.Start()
	select {
	case <-tr.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("transfer never started")
	}
	relinkB(t, c, s, relinkOfficerUnknown)
	_ = m.Status()
	select {
	case <-tr.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the old link's upload-only transfer kept running after the relink")
	}
}

// buiden's probe: A's night request is out when B links; the pass then sends
// the scored raw upload with B's token, which the site refuses for quota. The
// refusal is B's own: the six-hour wait arms and nothing retries at once.
func TestRelinkQuotaUnderNewLinkWaits(t *testing.T) {
	c, s := newRelinkSite(t)
	m, e := newManager(t.TempDir(), c, true)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.Enqueue(rawInput(t, []byte("scored"))); e != nil {
		t.Fatal(e)
	}
	s.raw.mu.Lock()
	s.raw.quota = true
	s.raw.mu.Unlock()
	s.mu.Lock()
	s.holdPath = "/api/raid-nights/upload-url"
	s.mu.Unlock()
	m.Start()
	relinkWaitEntered(t, s)
	relinkB(t, c, s, relinkOfficerOn)
	m.Wake()
	close(s.release)
	waitStatus(t, m, func(st Status) bool { return !st.Busy && st.Message == QuotaNotice })
	time.Sleep(200 * time.Millisecond) // an immediate retry would show here
	if n := s.count(relinkTokenB, "/upload/start"); n != 1 {
		t.Fatal("B starts", n)
	}
	m.mu.Lock()
	until := m.state.QuotaUntil
	m.mu.Unlock()
	if remaining := time.Until(until); remaining < 6*time.Hour-time.Minute || remaining > 6*time.Hour {
		t.Fatalf("quota wait must be six hours, remaining=%v", remaining)
	}
	m.Wake()
	time.Sleep(200 * time.Millisecond)
	if n := s.count(relinkTokenB, "/upload/start"); n != 1 {
		t.Fatal("wake bypassed the new link's quota wait; B starts", n)
	}
}

// A relink can happen inside UploadRaw, after the manager sampled the
// generation but before the HTTP client selected its token. The refusal must
// follow the token actually sent, not that earlier snapshot.
func TestRelinkQuotaAtRawTokenSelectionWaits(t *testing.T) {
	c, s := newRelinkSite(t)
	tr := &relinkAtRaw{Client: c, relink: func() { relinkB(t, c, s, relinkOfficerOn) }}
	m, err := newManager(t.TempDir(), tr, true)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Enqueue(rawInput(t, []byte("synthetic scored"))); err != nil {
		t.Fatal(err)
	}
	s.raw.mu.Lock()
	s.raw.quota = true
	s.raw.mu.Unlock()
	m.Start()
	waitStatus(t, m, func(st Status) bool { return !st.Busy && st.Message == QuotaNotice })
	if n := s.count(relinkTokenB, "/upload/start"); n != 1 {
		t.Fatal("new-token refusal misattributed to old generation; B starts", n)
	}
	m.mu.Lock()
	until := m.state.QuotaUntil
	m.mu.Unlock()
	if remaining := time.Until(until); remaining < 6*time.Hour-time.Minute || remaining > 6*time.Hour {
		t.Fatalf("quota wait must be six hours, remaining=%v", remaining)
	}
}

// Control: a quota refusal to A's own request, answered after B linked, is
// the old link's: it is dropped, and B's next pass asks the site itself.
func TestRelinkOldLinkQuotaDropped(t *testing.T) {
	c, s := newRelinkSite(t)
	m, e := newManager(t.TempDir(), c, true)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.Enqueue(rawInput(t, []byte("scored"))); e != nil {
		t.Fatal(e)
	}
	s.raw.mu.Lock()
	s.raw.quota = true
	s.raw.mu.Unlock()
	s.mu.Lock()
	s.holdPath = "/api/raid-logs/upload/start"
	s.mu.Unlock()
	m.Start()
	relinkWaitEntered(t, s)
	relinkB(t, c, s, relinkOfficerOn)
	close(s.release)
	waitStatus(t, m, func(st Status) bool {
		return !st.Busy && st.Message == QuotaNotice && s.count(relinkTokenB, "/upload/start") != 0
	})
	if a, b := s.count(testToken, "/upload/start"), s.count(relinkTokenB, "/upload/start"); a != 1 || b != 1 {
		t.Fatalf("A starts=%d B starts=%d", a, b)
	}
}
