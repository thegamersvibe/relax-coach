package upload

import (
	"context"
	"sync"
	"testing"
)

// keyTransport records the send-time officer answer the manager hands the
// client with each raw upload.
type keyTransport struct {
	*roleTransport
	keyMu   sync.Mutex
	officer []bool
}

func (f *keyTransport) UploadRaw(ctx context.Context, in RawInput) error {
	v, ok := ctx.Value(uploadOnlyMemberKey{}).(bool)
	f.keyMu.Lock()
	f.officer = append(f.officer, ok && v)
	f.keyMu.Unlock()
	return f.roleTransport.UploadRaw(ctx, in)
}

// The client's own upload-only guard gets the role /me answered at send time,
// not a constant: a guild member's (member, officer, admin) raw upload carries
// true, a role outside that set carries false (the client refuses a found log
// without it).
func TestManagerPassesSendTimeOfficerToClient(t *testing.T) {
	for _, role := range []string{"member", "officer", "raider"} {
		f := &keyTransport{roleTransport: &roleTransport{testTransport: &testTransport{linked: true}}}
		f.setRole(role)
		m, err := newManager(t.TempDir(), f, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Enqueue(rawInput(t, []byte("synthetic\n"))); err != nil {
			t.Fatal(err)
		}
		m.Start()
		waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy })
		m.Close()
		f.keyMu.Lock()
		got := f.officer
		f.keyMu.Unlock()
		if len(got) != 1 || got[0] != (role != "raider") {
			t.Fatalf("%s: officer passed to the client %v", role, got)
		}
	}
}
