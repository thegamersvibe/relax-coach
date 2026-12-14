package upload

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// heldMe holds only the worker's /me until a later officer check (Settings,
// Upload log) has answered: the worker's answer is then the older one.
type heldMe struct {
	*siteTransport
	entered, release chan struct{}
	later, initial   Identity
	key              chan bool
}

func (f *heldMe) Me(ctx context.Context) (Identity, error) {
	select {
	case <-f.entered:
		return f.later, nil
	default:
		close(f.entered)
	}
	select {
	case <-f.release:
		return f.initial, nil
	case <-ctx.Done():
		return Identity{}, ctx.Err()
	}
}

func (f *heldMe) UploadRaw(ctx context.Context, in RawInput) error {
	v, _ := ctx.Value(uploadOnlyMemberKey{}).(bool)
	f.key <- v
	return f.siteTransport.UploadRaw(ctx, in)
}

// The newest /me governs the send: officer -> raider (newer, outside the member
// set) sends nothing and removes the job with the members-only refusal;
// raider -> officer (newer) sends the raw log.
func TestUploadOnlyNewestRoleAtSend(t *testing.T) {
	role := func(officer bool) Identity {
		if officer {
			return Identity{Role: "officer", IsOfficer: true, ServerScoring: true}
		}
		return Identity{Role: "raider", ServerScoring: true}
	}
	for _, oldOfficer := range []bool{true, false} {
		t.Run(role(oldOfficer).Role+"-to-"+role(!oldOfficer).Role, func(t *testing.T) {
			base := newSiteTransport(true)
			m, _ := queueOnSite(t, base)
			defer m.Close()
			f := &heldMe{base, make(chan struct{}), make(chan struct{}), role(!oldOfficer), role(oldOfficer), make(chan bool, 1)}
			m.transport = f
			m.Start()
			select {
			case <-f.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("missing worker /me")
			}
			ok, err := m.Officer(context.Background())
			if err != nil || ok == oldOfficer {
				t.Fatalf("new answer not applied: %t %v", ok, err)
			}
			close(f.release)
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
			sent := strings.Contains(base.seen(), "raw")
			if sent == oldOfficer {
				var key any = "none"
				select {
				case v := <-f.key:
					key = v
				default:
				}
				t.Fatalf("newer role=%s, raw sent=%t, officer key=%v, message=%s", s.Role, sent, key, s.Message)
			}
			if oldOfficer && s.Message != UploadOnlyMembersOnly {
				t.Fatalf("demotion message = %q", s.Message)
			}
		})
	}
}

// The switch turning unknown (serverScoring missing, or /me failing) while an
// upload-only transfer runs stops it and holds the job: kept, not removed.
func TestUploadOnlyUnknownDuringRawHolds(t *testing.T) {
	for _, kind := range []string{"missing", "failed"} {
		t.Run(kind, func(t *testing.T) {
			f := newSiteTransport(true)
			f.hold = make(chan struct{})
			f.entered = make(chan struct{})
			m, _ := queueOnSite(t, f)
			defer m.Close()
			m.Start()
			select {
			case <-f.entered:
			case <-time.After(3 * time.Second):
				t.Fatal("missing transfer")
			}
			if kind == "missing" {
				f.answer(Identity{Role: "officer", IsOfficer: true})
			} else {
				f.set(true, errors.New("offline"))
			}
			// Release the fake only at the end: the stop must come from the
			// cancelled transfer, never from the fake finishing first.
			defer close(f.hold)
			m.Officer(context.Background())
			s := waitStatus(t, m, func(s Status) bool { return !s.Busy })
			if s.Pending != 1 || s.ServerScoring || s.Message != UploadOnlySiteHeld {
				t.Fatalf("switch offered=%t, pending=%d, message=%s", s.ServerScoring, s.Pending, s.Message)
			}
		})
	}
}

// Only the exact key serverScoring is the switch: encoding/json would match a
// struct tag case-insensitively.
func TestIdentityServerScoringExactKey(t *testing.T) {
	for _, key := range []string{"ServerScoring", "SERVERSCORING", "serverscoring"} {
		for _, v := range []string{"true", "false"} {
			id := meAnswer(t, `{"role":"officer","isOfficer":true,"`+key+`":`+v+`}`)
			if id.ServerScoring || id.ServerScoringOff || id.Role != "officer" || !id.IsOfficer {
				t.Errorf("%s:%s -> %+v, want unknown", key, v, id)
			}
		}
	}
	if id := meAnswer(t, `{"role":"officer","isOfficer":true,"serverScoring":true}`); !id.ServerScoring {
		t.Fatalf("exact key not read: %+v", id)
	}
}

// Ordinary Wake calls during a held job's backoff do not ask /me again.
func TestUploadOnlyHeldWakeBackoff(t *testing.T) {
	f := newSiteTransport(true)
	m, _ := queueOnSite(t, f)
	defer m.Close()
	f.answer(Identity{Role: "officer", IsOfficer: true})
	f.reset()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && strings.Contains(f.seen(), "me") })
	n := strings.Count(f.seen(), "me")
	for i := 0; i < 5; i++ {
		m.Wake()
		time.Sleep(25 * time.Millisecond)
	}
	if after := strings.Count(f.seen(), "me"); after > n {
		t.Fatalf("ordinary wakes in first second of 1-minute hold: /me %d -> %d", n, after)
	}
}
