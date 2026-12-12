package upload

import (
	"os"
	"strings"
	"testing"
)

// The flag-on build (-tags serverscoringlive) is the binary 1.9.8 ships.
// These tests run the #163 gates through the real constructor, NewManager,
// with no test override: a new manager offers upload-only once the site's /me
// says server scoring is on, an officer's job sends the raw log alone, and
// the send-time officer check and the scored-work guard hold.
func TestServerScoringLiveBuildGates(t *testing.T) {
	if !ServerScoringLive {
		t.Skip("default build: server scoring is off; CI runs this with -tags serverscoringlive")
	}
	f := &roleTransport{testTransport: &testTransport{linked: true}}
	f.setRole("officer")
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if m.Status().ServerScoring {
		t.Fatal("the flag-on build offers upload-only before the site answered")
	}
	siteAnswered(t, m)
	if !m.Status().ServerScoring {
		t.Fatal("the flag-on build does not offer upload-only with the site on")
	}
	scored, found := foundInput(t, []byte("synthetic\n"))
	if err = m.Enqueue(scored); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(found); err == nil || err.Error() != UploadOnlyScoredQueued {
		t.Fatalf("(b) upload-only over a queued scored job: %v", err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && strings.Contains(s.Message, "uploaded") })

	f.reset()
	_, other := foundInput(t, []byte("other synthetic\n"))
	if err = m.Enqueue(other); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	s := waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Message == UploadOnlyDone })
	if calls := f.seen(); !strings.Contains(calls, "raw") || strings.Contains(calls, "night") {
		t.Fatalf("an officer's upload-only job did not send the raw log alone: %s (%+v)", calls, s)
	}

	// Demote before queueing: the running loop may take a queued job at once.
	f.setRole("member")
	f.reset()
	_, third := foundInput(t, []byte("third synthetic\n"))
	if err = m.Enqueue(third); err != nil {
		t.Fatal(err)
	}
	m.Wake()
	s = waitStatus(t, m, func(s Status) bool { return s.Pending == 0 && !s.Busy && s.Role == "member" })
	if calls := f.seen(); strings.Contains(calls, "raw") || s.Message != UploadOnlyOfficersOnly {
		t.Fatalf("(a) a demoted device's upload-only job: calls %s, message %q", calls, s.Message)
	}
}

// The app's flag is a build tag, never a local setting: the default build is
// off and the tagged build is on (and then also follows the site's /me
// serverScoring). CI vets and tests both builds.
func TestServerScoringFlagIsABuildTag(t *testing.T) {
	off, err := os.ReadFile("server_scoring_off.go")
	if err != nil || buildLine(off) != "//go:build !serverscoringlive" || !strings.Contains(string(off), "const ServerScoringLive = false") {
		t.Fatalf("default flag file: %v first line %q", err, buildLine(off))
	}
	on, err := os.ReadFile("server_scoring_live.go")
	if err != nil || buildLine(on) != "//go:build serverscoringlive" || !strings.Contains(string(on), "const ServerScoringLive = true") {
		t.Fatalf("flag-on file: %v first line %q", err, buildLine(on))
	}
}

// buildLine is a Go file's first line, the build constraint of the flag pair,
// without its line ending (LF or CRLF: a Windows checkout).
func buildLine(src []byte) string {
	line, _, _ := strings.Cut(string(src), "\n")
	return strings.TrimSuffix(line, "\r")
}

// buiden (#170, 2): a Windows checkout with CRLF line endings has the same
// build constraints, so the flag test must not depend on the line ending.
func TestServerScoringBuildLineIgnoresLineEndings(t *testing.T) {
	for _, src := range []string{
		"//go:build !serverscoringlive\n\npackage upload\n",
		"//go:build !serverscoringlive\r\n\r\npackage upload\r\n",
	} {
		if got := buildLine([]byte(src)); got != "//go:build !serverscoringlive" {
			t.Errorf("build line of %q is %q", src, got)
		}
	}
}
