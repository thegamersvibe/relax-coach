package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidSiteFixture is a linked app (uploads off: the site path needs no
// upload switch) whose fixture site answers /me with the role set by
// setRole, fails /me while fail is set, and approves one relink.
type raidSiteFixture struct {
	mu     sync.Mutex
	role   string
	fail   bool
	f      *raidUploadServer
	m      *upload.Manager
	linker companionLinker
}

func (s *raidSiteFixture) setRole(role string) {
	s.mu.Lock()
	s.role, s.fail = role, false
	s.mu.Unlock()
}
func (s *raidSiteFixture) setFail() { s.mu.Lock(); s.fail = true; s.mu.Unlock() }

func raidSiteSetup(t *testing.T, b *nativeBridge, role string) *raidSiteFixture {
	t.Helper()
	s := &raidSiteFixture{role: role, f: newRaidUploadServer(t)}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "device-token"), []byte("synthetic-device"), 0600); err != nil {
		t.Fatal(err)
	}
	m, linker, err := newGuildUploads(s.f.server.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	s.m, s.linker = m, linker
	s.f.mu.Lock()
	s.f.extension = func(w http.ResponseWriter, r *http.Request, _ []byte) bool {
		reply := func(v any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(v)
		}
		switch r.URL.Path {
		case "/api/companion/me":
			s.mu.Lock()
			role, fail := s.role, s.fail
			s.mu.Unlock()
			if fail {
				w.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
			reply(map[string]any{"role": role, "isOfficer": role == "officer" || role == "admin"})
		case "/api/companion/link/start":
			reply(map[string]any{"code": "ABCD1234", "pollToken": "synthetic-poll-token", "expiresAt": time.Now().Add(time.Hour), "approveUrl": s.f.server.URL + "/link?code=ABCD1234"})
		case "/api/companion/link/poll":
			reply(map[string]any{"status": "approved", "deviceToken": "synthetic-device", "deviceId": "synthetic-device-id-2"})
		default:
			return false
		}
		return true
	}
	s.f.mu.Unlock()
	b.services.uploads = m
	t.Cleanup(m.Close)
	return s
}

// relink runs the device link flow again: a new link generation with the
// same fixture site.
func (s *raidSiteFixture) relink(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	link, err := s.linker.StartLink(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if done, err := s.linker.PollLink(ctx, link); err != nil || !done {
		t.Fatalf("relink: %v %v", done, err)
	}
}

func raidMemberSave() string {
	return `RelaxRaidDB={version=1,ranks={["Alia-Stone-PvP-EU"]={result="member",guild="Invented Guild",readAt=1800000000}}}`
}

// raidSiteOpen is the Raids admission as the UI sees it: the page action and
// then the tab flag of the next report.
func raidSiteOpen(t *testing.T, b *nativeBridge) (bool, bool) {
	t.Helper()
	_, err := b.raidPage()
	return err == nil, accountProjection(t, b)["HasRaids"] == true
}

func TestRaidSiteOfficerOpensForInGameMember(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	raidSiteSetup(t, b, "officer")
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("site officer, in-game member: page %v tab %v, want open", page, tab)
	}
}

func TestRaidSiteAdminOpens(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	raidSiteSetup(t, b, "admin")
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("site admin: page %v tab %v, want open", page, tab)
	}
}

func TestRaidSiteMemberStaysClosed(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	raidSiteSetup(t, b, "member")
	if page, tab := raidSiteOpen(t, b); page || tab {
		t.Fatalf("member in game and on site: page %v tab %v, want closed", page, tab)
	}
}

// A failed /me after an earlier officer answer closes the tab and the page;
// Status keeps the last good answer, the admission does not.
func TestRaidSiteFailedMeClosesAfterOfficer(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	s := raidSiteSetup(t, b, "officer")
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("site officer: page %v tab %v, want open", page, tab)
	}
	s.setFail()
	if _, err := s.m.Officer(context.Background()); err == nil {
		t.Fatal("fixture: /me did not fail")
	}
	if page, tab := raidSiteOpen(t, b); page || tab {
		t.Fatalf("failed /me: page %v tab %v, want closed", page, tab)
	}
}

// A relink drops the old link's officer answer: with the site now saying
// member, nothing opens, and nothing opens before the new /me either.
func TestRaidSiteRelinkDropsOldOfficer(t *testing.T) {
	game, a, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	s := raidSiteSetup(t, b, "officer")
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("site officer: page %v tab %v, want open", page, tab)
	}
	s.relink(t)
	a.mu.Lock()
	allowed := a.raidAllowedLocked()
	a.mu.Unlock()
	if allowed {
		t.Fatal("old link's officer answer opened Raids after a relink")
	}
	s.setRole("member")
	if page, tab := raidSiteOpen(t, b); page || tab {
		t.Fatalf("relinked as member: page %v tab %v, want closed", page, tab)
	}
}

// The in-game path is unchanged: an in-game officer opens with a site member
// link and with no link at all.
func TestRaidInGameOfficerOpensWithSiteMember(t *testing.T) {
	_, _, b := raidOpeningFixture(t)
	raidSiteSetup(t, b, "member")
	if page, tab := raidSiteOpen(t, b); !page || !tab {
		t.Fatalf("in-game officer, site member: page %v tab %v, want open", page, tab)
	}
	_, _, unlinked := raidOpeningFixture(t)
	if page, tab := raidSiteOpen(t, unlinked); !page || !tab {
		t.Fatalf("in-game officer, no link: page %v tab %v, want open", page, tab)
	}
}

// With no Raids action, the tab opens from the report alone once the
// background /me answers officer.
func TestRaidSiteOfficerTabOpensFromReport(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidMemberSave())
	raidSiteSetup(t, b, "officer")
	deadline := time.Now().Add(5 * time.Second)
	for accountProjection(t, b)["HasRaids"] != true {
		if time.Now().After(deadline) {
			t.Fatal("site officer tab never opened from the report")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
