package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRaidAutoUploadCopyMatchesBehavior(t *testing.T) {
	for _, screen := range []raidScreen{{}, {Page: &raidPageModel{}}} {
		html, err := renderRaidScreen(screen)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html, "saved locally · queued for guild upload when eligible") || strings.Contains(html, "local only") || strings.Contains(html, "nothing is uploaded") {
			t.Fatal("raid page must explain eligible guild upload, not local-only storage")
		}
	}
}

// Assert a quiet adapter skip, not just an empty queue: uploader filtering can
// otherwise conceal removal of the adapter's own admission checks.
func TestRaidAutoUploadAdmissionSkipsWithoutRefusal(t *testing.T) {
	for _, mode := range []string{"saved_marker", "kind", "empty_input"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, raw := raidAutoLog(t, game)
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != 1 {
				t.Fatal("fixture needs one publishable raid", err)
			}
			source, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			if err := saveRaidPages(pages, source); err != nil || pages[0].SavedNight == "" {
				t.Fatal("fixture must be successfully written", err)
			}
			input := append([]raidPageModel(nil), pages...)
			switch mode {
			case "saved_marker":
				// An old file and current encoded bytes are not this action's save.
				input[0].SavedNight = ""
			case "kind":
				// Keep a raid-looking basename so only JSON kind distinguishes it.
				input[0].NightFile.Bytes = bytes.Replace(input[0].NightFile.Bytes, []byte(`"kind":"raid"`), []byte(`"kind":"dungeon"`), 1)
				if bytes.Equal(input[0].NightFile.Bytes, pages[0].NightFile.Bytes) {
					t.Fatal("fixture kind was not changed")
				}
			case "empty_input":
				input = nil
			}
			m, f, _ := raidAutoUploads(t, b, true, true)
			notices, err := b.queueSavedRaidPages(input, source, nil)
			if err != nil || len(notices) != 0 || m.Status().Pending != 0 {
				t.Fatalf("ineligible input must skip without a queue refusal: notices=%v err=%v pending=%d", notices, err, m.Status().Pending)
			}
			// The same real manager must accept the unmodified written control.
			if notices, err = b.queueSavedRaidPages(pages, source, nil); err != nil || len(notices) != 0 || m.Status().Pending != 1 {
				t.Fatal("eligible control was not queued", notices, err)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.calls) != 0 {
				t.Fatal("queue admission performed HTTP work")
			}
		})
	}
}

func TestRaidAutoUploadQueueErrorPreservesOtherNightSaveError(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, first := raidAutoLog(t, game)
	second := bytes.ReplaceAll(first, []byte("12/9/2026"), []byte("12/10/2026"))
	raw := append(append([]byte{}, first...), second...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil || len(pages) != 2 {
		t.Fatal("fixture needs two publishable nights", err)
	}
	// Fail only the unselected night's save; the selected page has no SaveError,
	// so the aggregate save error must survive in the screen's notice.
	dir := filepath.Join(filepath.Dir(configPath()), "raids")
	if err := os.MkdirAll(filepath.Join(dir, pages[1].NightFile.Name), 0700); err != nil {
		t.Fatal(err)
	}
	m, f, stateDir := raidAutoUploads(t, b, true, true)
	if err := os.Mkdir(filepath.Join(stateDir, "upload-state.json"), 0700); err != nil {
		t.Fatal(err)
	}
	html := raidCallHTML(t, b, "raidOpen", path)
	saveAt := strings.Index(html, "could not save raid results:")
	queueAt := strings.Index(html, "Guild upload not queued:")
	if saveAt < 0 || queueAt <= saveAt {
		t.Fatal("queue error overwrote the unselected night's save error")
	}
	if m.Status().Pending != 0 || !strings.Contains(html, "Night file saved:") || !strings.Contains(html, `id="raid-ranked"`) {
		t.Fatal("queue refusal lost the successfully saved selected page")
	}
	if saved, err := os.ReadFile(filepath.Join(dir, pages[0].NightFile.Name)); err != nil || !bytes.Equal(saved, pages[0].NightFile.Bytes) {
		t.Fatal("selected night file lost", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
		t.Fatal("source changed", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 0 {
		t.Fatal("refused queue made site calls")
	}
}

func TestRaidAutoUploadOfficerFileEnqueues(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	// Establish selection without an uploader: only raidOfficerFile can enqueue.
	raidCallHTML(t, b, "raidOpen", path)
	m, f, stateDir := raidAutoUploads(t, b, true, true)
	prediction := filepath.Join(t.TempDir(), "officer.json")
	body := []byte(`{"version":1,"officer":"Practice Officer","top":["Alia-PvP-EU"],"bottom":["Bram-PvP-EU"]}`)
	if err := os.WriteFile(prediction, body, 0600); err != nil {
		t.Fatal(err)
	}
	b.raidRules.Scoring.Version += "-officer"
	html := raidCallHTML(t, b, "raidOfficerFile", prediction)
	if !strings.Contains(html, "Practice Officer") || strings.Contains(html, "Officer file:") || strings.Contains(html, "Guild upload not queued:") || m.Status().Pending != 1 {
		t.Fatalf("officer file action did not compare and enqueue: pending=%d html=%s", m.Status().Pending, html)
	}
	_, in := raidAutoQueued(t, stateDir)
	if in.Path != path || len(in.Nights) != 1 {
		t.Fatal("officer file action queued the wrong source")
	}
	var meta struct{ ConfigVersion string }
	if json.Unmarshal(in.Nights[0].Bytes, &meta) != nil || meta.ConfigVersion != b.raidRules.Scoring.Version {
		t.Fatal("officer action did not queue its new score")
	}
	saved, err := os.ReadFile(filepath.Join(filepath.Dir(configPath()), "raids", in.Nights[0].Name))
	if err != nil || !bytes.Equal(saved, in.Nights[0].Bytes) {
		t.Fatal("officer action did not queue its original saved bytes", err)
	}
	if after, err := os.ReadFile(prediction); err != nil || !bytes.Equal(after, body) {
		t.Fatal("officer file changed", err)
	}
	m.Start()
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.complete[raidUploadHash(raw)] || len(f.nights) != 1 || !bytes.Equal(f.nights[0], saved) || !bytes.Equal(f.raw[raidUploadHash(raw)], raw) {
		t.Fatal("officer action did not complete night/raw upload")
	}
}
