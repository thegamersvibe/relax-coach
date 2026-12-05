package upload

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackUnknownRoleDefersBuildUntilNightAccepted(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, nightFails: 1}
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := queuedPackInput(t)
	builds := 0
	m.SetPackBuilder(func(_ context.Context, raw RawInput, night NightFile) ([]PackInput, error) {
		builds++
		if got := f.seen(); got != "night,raw,night" {
			t.Errorf("build before accepted night: %s", got)
		}
		return in.Nights[0].Packs, nil
	})
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "pack-*.json"))
	if err != nil || len(files) != 0 || builds != 0 {
		t.Fatal("unknown role staged or built packs")
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && f.seen() == "night,raw" })
	if builds != 0 {
		t.Fatal("refused night built a pack")
	}
	m.Wake()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	if builds != 1 || f.seen() != "night,raw,night,pack" {
		t.Fatal("accepted night did not build exactly once", builds, f.seen())
	}
}

func TestPackOfficerOwnershipRefusalIsNotPermissionOrSuccess(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true, packErr: &Refusal{Status: 403, Code: "forbidden"}}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Enqueue(queuedPackInput(t)); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Pending == 0 })
	notice := m.Status().PackMessage
	if strings.Contains(notice, "officer permission") || strings.Contains(notice, "uploaded and confirmed") || !strings.Contains(notice, "another uploader") {
		t.Fatal("ambiguous ownership refusal misreported", notice)
	}
}

func TestPackMemberDoesNotStageOrNotify(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}}
	dir := t.TempDir()
	m, err := NewManager(dir, f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
	in := queuedPackInput(t)
	now := time.Now()
	if err = os.Chtimes(in.Path, now, now); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Close()
	files, err := filepath.Glob(filepath.Join(dir, "pack-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatal("non-officer pack bytes were staged")
	}
	if len(m.state.Jobs) != 1 || len(m.state.Jobs[0].Input.Nights[0].PackRefs) != 0 || m.Status().PackMessage != "" {
		t.Fatal("member pack was queued or notified")
	}
}

func TestPackQuietWaitHasNoNotice(t *testing.T) {
	f := &packTransport{testTransport: testTransport{linked: true}, officer: true}
	m, err := NewManager(t.TempDir(), f)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	in := queuedPackInput(t)
	now := time.Now()
	if err = os.Chtimes(in.Path, now, now); err != nil {
		t.Fatal(err)
	}
	if err = m.Enqueue(in); err != nil {
		t.Fatal(err)
	}
	m.Start()
	waitStatus(t, m, func(s Status) bool { return !s.Busy && s.Role != "" })
	if got := m.Status().PackMessage; got != "" {
		t.Fatal("ordinary quiet wait has pack notice", got)
	}
	if got := f.seen(); got != "" {
		t.Fatal("quiet source uploaded", got)
	}
}

func TestPackRefusalNoticesNameThePackProblem(t *testing.T) {
	for _, tc := range []struct {
		code, notice string
		status       int
	}{
		{"invalid_pack", "pack manifest", 400},
		{"pack_format_unavailable", "pack format", 503},
		{"not_found", "pack is no longer available", 404},
		{"forbidden", "another uploader", 403},
		{"revision_mismatch", "revision mismatch", 409},
		{"upload_conflict", "different pack", 409},
	} {
		t.Run(tc.code, func(t *testing.T) {
			c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) { reply(w, tc.status, map[string]string{"error": tc.code}) })
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			err := c.UploadPack(context.Background(), syntheticPack(t, 1))
			if err == nil || !strings.Contains(packFailureText(err), tc.notice) {
				t.Fatal("pack refusal is not specific", err)
			}
		})
	}
}
