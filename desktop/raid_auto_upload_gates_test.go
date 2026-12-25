package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

func TestRaidAutoUploadAdmission(t *testing.T) {
	for _, mode := range []string{"unlinked", "disabled", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, _ := raidAutoLog(t, game)
			m, f, _ := raidAutoUploads(t, b, mode != "unlinked", mode != "disabled")
			if mode == "unavailable" {
				b.services.uploads = nil
			} else {
				m.Start()
			}
			html := raidCallHTML(t, b, "raidOpen", path)
			m.Close()
			if !strings.Contains(html, "Night file saved:") || !strings.Contains(html, `id="raid-ranked"`) || strings.Contains(html, "Guild upload not queued:") {
				t.Fatal("upload admission changed local score/page")
			}
			if m.Status().Pending != 0 {
				t.Fatal("ineligible score entered upload queue")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.calls) != 0 {
				t.Fatal("ineligible score made site calls", f.calls)
			}
			if files, err := filepath.Glob(filepath.Join(filepath.Dir(configPath()), "raids", "raid-*.json")); err != nil || len(files) != 0 {
				t.Fatal("ineligible score created duplicate raid files", files, err)
			}
		})
	}
}

func TestRaidAutoUploadSkipsUnpublishedAndDungeon(t *testing.T) {
	for _, mode := range []string{"no_boss", "partial_boss", "dungeon", "encounter", "duration", "outcome", "save_refusal"} {
		t.Run(mode, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path, raw := raidAutoLog(t, game)
			b.raidRules.Instances.Instances = []cfg.Instance{{ID: 99, Name: "Training Instance", Kind: "raid"}}
			wantNotice := "no completed boss fight: not uploaded"
			switch mode {
			case "no_boss":
				raw = raidListedTrashLog(t, 6) // a listed raid's notice needs a raid-size group
			case "partial_boss":
				raw = raidBossBoundaryLog(t, true, true, true, 0)
			case "dungeon":
				b.raidRules.Instances.Instances[0].Kind = "dungeon"
				wantNotice = "Dungeon run"
			case "encounter", "duration", "outcome":
				raw = raidPublicationRefusalLog(mode)
				wantNotice = "Night file not saved:"
			case "save_refusal":
				dir := filepath.Join(filepath.Dir(configPath()), "raids")
				if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dir, []byte("blocked"), 0600); err != nil {
					t.Fatal(err)
				}
				wantNotice = "could not save raid results:"
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			raidAutoQuiet(t, path)
			m, f, _ := raidAutoUploads(t, b, true, true)
			// Do not start an idle linked manager: its independent startup /me
			// is expected. Scoring itself must perform no network work at all.
			for _, action := range []string{"raidOpen", "raidPage", "raidNight"} {
				html := raidAutoAction(t, b, action, path)
				if !strings.Contains(html, wantNotice) || !strings.Contains(html, `id="raid-ranked"`) {
					t.Fatalf("%s lost page or refusal notice: %s", action, html)
				}
				if m.Status().Pending != 0 {
					t.Fatal("unpublished/dungeon score queued", mode, action)
				}
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.calls) != 0 {
				t.Fatal("unpublished/dungeon score called site", f.calls)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, raw) {
				t.Fatal("source changed", err)
			}
		})
	}
}

func raidAutoAction(t *testing.T, b *nativeBridge, action, path string) string {
	t.Helper()
	switch action {
	case "raidOpen":
		return raidCallHTML(t, b, action, path)
	case "raidNight":
		return raidCallHTML(t, b, action, "0")
	default:
		return raidCallHTML(t, b, action)
	}
}

func raidAutoQueued(t *testing.T, dir string) (string, upload.RawInput) {
	t.Helper()
	var state struct {
		Jobs []struct {
			ID    string
			Input upload.RawInput
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "upload-state.json"))
	if err != nil || json.Unmarshal(data, &state) != nil || len(state.Jobs) != 1 {
		t.Fatalf("expected one persisted snapshot: %s, %v", data, err)
	}
	return state.Jobs[0].ID, state.Jobs[0].Input
}

func TestRaidAutoUploadRescoreReplacesSnapshot(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, _, dir := raidAutoUploads(t, b, true, true)
	previous := ""
	for _, action := range []string{"raidOpen", "raidPage", "raidNight", "raidOpen"} {
		b.raidRules.Scoring.Version += "-rescore"
		raidAutoAction(t, b, action, path)
		id, in := raidAutoQueued(t, dir)
		if m.Status().Pending != 1 || (previous != "" && id != previous) || in.Path != path || len(in.Nights) != 1 {
			t.Fatal("same-raw re-score did not update its existing queued job", action)
		}
		var header struct{ ConfigVersion string }
		if json.Unmarshal(in.Nights[0].Bytes, &header) != nil || header.ConfigVersion != b.raidRules.Scoring.Version {
			t.Fatal("queue retained old canonical result", action)
		}
		data, err := os.ReadFile(filepath.Join(filepath.Dir(configPath()), "raids", in.Nights[0].Name))
		if err != nil || !bytes.Equal(data, in.Nights[0].Bytes) {
			t.Fatal("queue bytes are not the current written file", err)
		}
		previous = id
	}
	m.Close()
	reopened, err := upload.NewManager(dir, nativeUploadFake{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if id, _ := raidAutoQueued(t, dir); reopened.Status().Pending != 1 || id != previous {
		t.Fatal("replacement did not survive reopening")
	}
}

func TestRaidAutoUploadRescoreAbandonsStartedRaw(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, old := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	f.holdPath = "/storage/raw/"
	raidCallHTML(t, b, "raidOpen", path)
	m.Start()
	raidAutoWait(t, func() bool {
		select {
		case <-f.entered:
			return true
		default:
			return false
		}
	})
	fresh := bytes.ReplaceAll(old, []byte("Training Guard"), []byte("Practice Guard"))
	if bytes.Equal(old, fresh) {
		t.Fatal("fixture did not change")
	}
	if err := os.WriteFile(path, fresh, 0600); err != nil {
		t.Fatal(err)
	}
	raidAutoQuiet(t, path)
	raidCallHTML(t, b, "raidPage")
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.abandoned[raidUploadHash(old)] || f.complete[raidUploadHash(old)] || !f.complete[raidUploadHash(fresh)] || !bytes.Equal(f.raw[raidUploadHash(fresh)], fresh) {
		t.Fatalf("superseded raw not abandoned/replaced: calls=%v", f.calls)
	}
}

func TestRaidAutoUploadPageDoesNotWaitForServer(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	f.holdPath = "/api/companion/me"
	m.Start()
	raidAutoWait(t, func() bool {
		select {
		case <-f.entered:
			return true
		default:
			return false
		}
	})
	// The server remains blocked until AFTER scoring and rendering return. This
	// is an ordering assertion, not a comparison against a latency threshold.
	type reply struct {
		value any
		err   error
	}
	returned := make(chan reply, 1)
	go func() {
		value, err := b.Call("raidOpen", nativeArgs(path))
		returned <- reply{value, err}
	}()
	var got reply
	select {
	case got = <-returned:
	case <-time.After(5 * time.Second): // deadlock watchdog, not a latency budget
		close(f.release)
		<-returned
		t.Fatal("page waited for the held server")
	}
	html, ok := got.value.(string)
	if got.err != nil || !ok || !strings.Contains(html, `id="raid-ranked"`) || m.Status().Pending != 1 {
		t.Fatal("page or asynchronous enqueue missing while the server is blocked", got.err)
	}
	select {
	case <-f.release:
		t.Fatal("fixture released server before the page returned")
	default:
	}
	close(f.release)
	raidAutoWait(t, func() bool { return m.Status().Pending == 0 && !m.Status().Busy })
}

func TestRaidAutoUploadQuietLogAndSavedFileAction(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, raw := raidAutoLog(t, game)
	// A fresh write must remain queued even though scoring succeeds.
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	m, f, dir := raidAutoUploads(t, b, true, true)
	raidCallHTML(t, b, "raidOpen", path)
	id, in := raidAutoQueued(t, dir)
	request, _ := json.Marshal(map[string]string{"nightPath": filepath.Join(filepath.Dir(configPath()), "raids", in.Nights[0].Name), "logPath": path})
	if _, err := b.Call("queueRaidUpload", nativeArgs(string(request))); err != nil {
		t.Fatal("saved-file Settings action failed", err)
	}
	if after, _ := raidAutoQueued(t, dir); after != id || m.Status().Pending != 1 {
		t.Fatal("saved-file action duplicated the automatic snapshot")
	}
	m.Start()
	raidAutoWait(t, func() bool { return !m.Status().Busy && strings.Contains(m.Status().Message, "still being written") })
	f.mu.Lock()
	for _, call := range f.calls {
		if call != "GET /api/companion/me" {
			t.Error("upload before five-minute quiet boundary", call)
		}
	}
	f.mu.Unlock()
	if m.Status().Pending != 1 {
		t.Fatal("active log lost queued work")
	}
	// The busy log yields with a persisted RetryAfter (no hot loop). Simulate that
	// minute passing: restart the queue with the deadline moved into the past.
	statePath := filepath.Join(dir, "upload-state.json")
	var state map[string]any
	data, err := os.ReadFile(statePath)
	if err != nil || json.Unmarshal(data, &state) != nil {
		t.Fatal("read queue state", err)
	}
	jobs, _ := state["jobs"].([]any)
	job, _ := jobs[0].(map[string]any)
	retry, err := time.Parse(time.RFC3339Nano, fmt.Sprint(job["retryAfter"]))
	if err != nil || !retry.After(time.Now()) || retry.After(time.Now().Add(2*time.Minute)) {
		t.Fatal("busy log must yield with a near-future RetryAfter", job["retryAfter"], err)
	}
	m.Close()
	job["retryAfter"] = time.Now().Add(-time.Second).Format(time.RFC3339Nano)
	if data, err = json.Marshal(state); err != nil || os.WriteFile(statePath, data, 0600) != nil {
		t.Fatal("rewrite queue state", err)
	}
	raidAutoQuiet(t, path)
	m2, _, err := newGuildUploads(f.server.URL, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m2.Close)
	b.services.uploads = m2
	m2.Start()
	raidAutoWait(t, func() bool { return m2.Status().Pending == 0 && !m2.Status().Busy })
}
