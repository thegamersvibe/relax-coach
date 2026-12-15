package upload

import (
	"sync/atomic"
	"testing"
)

// r8FlipTransport answers Linked() alternately true/false on every call, so a
// Status() that reads it twice can disagree with itself.
type r8FlipTransport struct {
	*siteTransport
	calls atomic.Int32
}

func (x *r8FlipTransport) Linked() bool { return x.calls.Add(1)%2 == 1 }

// buiden's item 1: Message and Linked come from one read of Linked().
func TestStatusR8MessageAndLinkedAgree(t *testing.T) {
	x := &r8FlipTransport{siteTransport: newSiteTransport(true)}
	m, err := newManager(t.TempDir(), x, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	for i := 0; i < 8; i++ {
		s := m.Status()
		unlinked := s.Message == unlinkedLine
		if s.Linked == unlinked {
			t.Fatalf("call %d: Linked=%v but Message=%q", i, s.Linked, s.Message)
		}
	}
}
