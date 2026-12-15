package upload

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// mani probe (Astra lead 2): failed /me, unlink, relink, /me succeeds. The
// unlinked prompt must not survive once the PC is linked again.
func TestReviewR5RelinkDropsLinkPrompt(t *testing.T) {
	m, s, _ := refreshOnlyFailure(t, errors.New("synthetic network failure"))
	if s.Message == r5LinkLine {
		t.Fatalf("setup: failure line is the link line")
	}
	f := m.transport.(*siteTransport)
	m.mu.Lock()
	f.testTransport.linked = false
	m.mu.Unlock()
	m.Wake()
	r5Wakes(t, m)
	if got := m.Status().Message; got != r5LinkLine {
		t.Fatalf("unlinked: %q", got)
	}
	m.mu.Lock()
	f.testTransport.linked = true
	later := time.Now().Add(3*MeRefreshInterval + time.Minute)
	m.now = func() time.Time { return later }
	m.mu.Unlock()
	f.set(true, nil)
	calls := strings.Count(f.seen(), "me")
	if err := m.Retry(); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, func(Status) bool { return strings.Count(f.seen(), "me") > calls })
	waitStatus(t, m, func(s Status) bool { return !s.Busy })
	r5Wakes(t, m)
	st := m.Status()
	t.Logf("after relink: linked=%v pending=%d message=%q calls=%s", st.Linked, st.Pending, st.Message, f.seen())
	if st.Linked && st.Message == r5LinkLine {
		t.Fatalf("linked PC still shows the unlinked prompt after a successful /me: %q", st.Message)
	}
	m.Wake()
	r5Wakes(t, m)
	if st := m.Status(); st.Linked && st.Message == r5LinkLine {
		t.Fatalf("idle wake after relink keeps the unlinked prompt: %q", st.Message)
	}
}
