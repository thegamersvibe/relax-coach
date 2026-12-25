package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/wclog"
)

func raidImportArg(report, id string) string {
	arg, _ := json.Marshal(map[string]string{"report": report, "clientId": id})
	return string(arg)
}

// A rebuilt log scores like any other but reaches no upload path, with uploads
// linked and on. The same bytes without the marker do queue (the control).
func TestRaidRebuiltLogIsNeverUploaded(t *testing.T) {
	for _, rebuilt := range []bool{false, true} {
		game, _, b := raidOpeningFixture(t)
		path, raw := raidAutoLog(t, game)
		if rebuilt {
			stamp, _, _ := bytes.Cut(raw, []byte("  "))
			raw = append([]byte(string(stamp)+"  "+wclog.Marker+",AbCdEfGh12345678\r\n"), raw...)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			raidAutoQuiet(t, path)
		}
		m, _, _ := raidAutoUploads(t, b, true, true)
		b.services.importReport = func(_ context.Context, report, id string) (string, error) {
			if report != "link" || id != "id" {
				t.Errorf("import got %q, %q", report, id)
			}
			return path, nil
		}
		html := raidCallHTML(t, b, "raidImportReport", raidImportArg("link", "id"))
		if !strings.Contains(html, `id="raid-ranked"`) || strings.Contains(html, `id="raid-rebuilt"`) != rebuilt {
			t.Fatalf("rebuilt %v: page or its note is wrong", rebuilt)
		}
		if strings.Contains(html, "saved locally · queued for guild upload when eligible") == rebuilt || strings.Contains(html, "not saved or uploaded") != rebuilt {
			t.Fatalf("rebuilt %v: the page header is wrong", rebuilt)
		}
		if queued := m.Status().Pending > 0; queued == rebuilt {
			t.Fatalf("rebuilt %v: queued %v", rebuilt, queued)
		}
		if saved := strings.Contains(html, "Night file saved:"); saved == rebuilt {
			t.Fatalf("rebuilt %v: night saved %v", rebuilt, saved)
		}
		if rebuilt {
			if strings.Contains(html, "Guild upload not queued") {
				t.Fatal("a rebuilt log was offered to the upload queue")
			}
			if err := b.queueRaidUpload(upload.RawInput{Path: path}); !errors.Is(err, errRaidRebuiltUpload) {
				t.Fatalf("the upload queue took a rebuilt log: %v", err)
			}
		}
	}
}

// A report with several runs (raids or dungeons) opens on one of them, so the
// note says how many there are, on every one. One run needs no choice, and a
// game log no note.
func TestRaidRebuiltNoteCountsTheRaids(t *testing.T) {
	for _, tc := range []struct {
		rebuilt   bool
		instances []int64
		want      string
	}{
		{true, []int64{99, 88}, "This report has 2 runs. Choose one under Night."},
		{true, []int64{99, 88, 77}, "This report has 3 runs. Choose one under Night."},
		{true, []int64{99}, ""},
		{false, []int64{99, 88}, ""},
	} {
		game, _, b := raidOpeningFixture(t)
		path := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
		raidOpeningLog(t, path, tc.instances...)
		if tc.rebuilt {
			raw, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			stamp, _, _ := bytes.Cut(raw, []byte("  "))
			raw = append([]byte(string(stamp)+"  "+wclog.Marker+",AbCdEfGh12345678\r\n"), raw...)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
		for _, html := range []string{raidCallHTML(t, b, "raidOpen", path), raidCallHTML(t, b, "raidNight", "0")} {
			_, picker, _ := strings.Cut(html, `id="raid-night-select"`)
			picker, _, _ = strings.Cut(picker, "</select>")
			if n := strings.Count(picker, "<option"); n != len(tc.instances) {
				t.Fatalf("%+v: %d raids under Night", tc, n)
			}
			if strings.Contains(html, `id="raid-rebuilt"`) != tc.rebuilt {
				t.Fatalf("%+v: the note is wrong", tc)
			}
			if tc.want == "" && strings.Contains(html, "This report has") || !strings.Contains(html, tc.want) {
				t.Errorf("%+v: the number of raids is wrong", tc)
			}
		}
	}
}

// An import that finishes just as a newer one replaces it opens nothing, and
// the newer one is not refused as stale.
func TestRaidImportReplacedAsItFinishes(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	started := make(chan struct{})
	b.services.importReport = func(ctx context.Context, report, _ string) (string, error) {
		if report == "first" {
			close(started)
			<-ctx.Done()
		}
		return path, nil
	}
	first := make(chan any, 1)
	go func() {
		result, err := b.Call("raidImportReport", nativeArgs(raidImportArg("first", "")))
		if err != nil {
			result = err
		}
		first <- result
	}()
	<-started
	if html := raidCallHTML(t, b, "raidImportReport", raidImportArg("second", "")); !strings.Contains(html, `id="raid-ranked"`) {
		t.Fatal("the newer import did not open")
	}
	if result := <-first; result != nil {
		t.Fatalf("the replaced import returned %v", result)
	}
}

// The rebuilt log on screen outlives an import that is refused because another
// night was picked meanwhile; the refused one goes. An import that opens
// replaces it.
func TestRaidImportKeepsTheOpenRebuiltLog(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	_, raw := raidAutoLog(t, game)
	dir := raidReports(nil).Dir
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	during := func() {}
	b.services.importReport = func(_ context.Context, report, _ string) (string, error) {
		path := filepath.Join(dir, "WarcraftLogs-"+report+".txt")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		during()
		return path, nil
	}
	left := func(want string) {
		t.Helper()
		files, _ := filepath.Glob(filepath.Join(dir, "WarcraftLogs-*.txt"))
		if len(files) != 1 || filepath.Base(files[0]) != "WarcraftLogs-"+want+".txt" {
			t.Fatalf("rebuilt logs %v, want only %s", files, want)
		}
	}
	raidCallHTML(t, b, "raidImportReport", raidImportArg("open", ""))
	left("open")
	during = func() { raidCallHTML(t, b, "raidNight", "0") }
	if _, err := b.Call("raidImportReport", nativeArgs(raidImportArg("late", ""))); !errors.Is(err, errRaidPickerStale) {
		t.Fatalf("import after another night was picked: %v", err)
	}
	left("open")
	if html := raidCallHTML(t, b, "raidNight", "0"); !strings.Contains(html, `id="raid-ranked"`) {
		t.Fatal("the open rebuilt log no longer switches nights")
	}
	during = func() {}
	raidCallHTML(t, b, "raidImportReport", raidImportArg("next", ""))
	left("next")
}

// A crash skips the clean-up at close, so the next start does it.
func TestRaidRebuiltLogsGoAtTheNextStart(t *testing.T) {
	_, a, _ := raidOpeningFixture(t)
	dir := raidReports(nil).Dir
	path := filepath.Join(dir, "WarcraftLogs-AbCdEfGh12345678.txt")
	if err := errors.Join(os.MkdirAll(dir, 0700), os.WriteFile(path, nil, 0600)); err != nil {
		t.Fatal(err)
	}
	newNativeBridge(a, false, nativeServices{})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a rebuilt log outlived the crash: %v", err)
	}
}

func TestRaidRebuiltLogsGoWithTheApp(t *testing.T) {
	_, _, b := raidOpeningFixture(t)
	dir := raidReports(nil).Dir
	path := filepath.Join(dir, "WarcraftLogs-AbCdEfGh12345678.txt")
	if err := errors.Join(os.MkdirAll(dir, 0700), os.WriteFile(path, nil, 0600)); err != nil {
		t.Fatal(err)
	}
	b.Close()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the rebuilt log outlived the app: %v", err)
	}
}

func TestRaidImportReplacesTheRunningOne(t *testing.T) {
	_, _, b := raidOpeningFixture(t)
	started := make(chan struct{})
	b.services.importReport = func(ctx context.Context, report, _ string) (string, error) {
		if report == "second" {
			return "", errors.New("second ran")
		}
		close(started)
		<-ctx.Done()
		return "", ctx.Err()
	}
	first := make(chan error, 1)
	go func() {
		result, err := b.Call("raidImportReport", nativeArgs(raidImportArg("first", "")))
		if result != nil {
			err = errors.New("a replaced import returned a page")
		}
		first <- err
	}()
	<-started
	if _, err := b.Call("raidImportReport", nativeArgs(raidImportArg("second", ""))); err == nil || err.Error() != "second ran" {
		t.Fatalf("second import: %v", err)
	}
	if err := <-first; err != nil {
		t.Fatalf("replaced import: %v", err)
	}
}

// With a client ID built in, the page asks only for the link and the import
// uses that ID, even over one the page sends. Without one, or with a malformed
// one, the page asks for the user's own and the import uses that.
func TestRaidImportSharedClientID(t *testing.T) {
	const shared, own = "01234567-89ab-cdef-0123-456789abcdef", "fedcba98-7654-3210-fedc-ba9876543210"
	if warcraftLogsClientID != "" {
		t.Fatal("the source has a client ID; only a release build may set one")
	}
	t.Cleanup(func() { warcraftLogsClientID = "" })
	for _, tc := range []struct {
		built, want string
		asks        bool
	}{{"", own, true}, {"not-an-id", own, true}, {shared, shared, false}, {" " + shared + "\n", shared, false}} {
		warcraftLogsClientID = tc.built
		_, _, b := raidOpeningFixture(t)
		html := raidCallHTML(t, b, "raidPage")
		shell, err := renderRaidShell() // the page before its first reply
		if err != nil {
			t.Fatal(err)
		}
		for _, field := range []string{`id="raid-report-client"`, "create a client", "http://localhost:31337/callback"} {
			if strings.Contains(html, field) != tc.asks || strings.Contains(shell, field) != tc.asks {
				t.Errorf("built with %q: page or shell has %s: %v", tc.built, field, !tc.asks)
			}
		}
		for _, always := range []string{`id="raid-report-link"`, `id="raid-import"`} {
			if !strings.Contains(html, always) {
				t.Errorf("built with %q: page lacks %s", tc.built, always)
			}
		}
		if strings.Contains(html, shared) || strings.Contains(html, "owner agrees") {
			t.Errorf("built with %q: page shows the shared ID or the owner line", tc.built)
		}
		got := ""
		b.services.importReport = func(_ context.Context, _, id string) (string, error) {
			got = id
			return "", errors.New("stop")
		}
		sent := own
		if !tc.asks {
			sent = "" // the page has no field to read
		}
		for _, id := range []string{sent, own} {
			got = ""
			if _, err := b.Call("raidImportReport", nativeArgs(raidImportArg("link", id))); err == nil || got != tc.want {
				t.Errorf("built with %q, page sent %q: import used %q, want %q (%v)", tc.built, id, got, tc.want, err)
			}
		}
		if raidReports(nil).Shared == tc.asks {
			t.Errorf("built with %q: the login is not kept apart from the user's own", tc.built)
		}
		if out := os.Getenv("NATIVE_HTML_OUT"); out != "" && tc.built == shared {
			if err := os.WriteFile(out+".raid-shared-client", []byte(html), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestRaidImportRefusesBadInput(t *testing.T) {
	_, _, b := raidOpeningFixture(t)
	b.services.open = func(string) error { t.Error("opened a browser"); return nil }
	for _, arg := range []string{"", "{}", `{"report":"x","extra":1}`, raidImportArg("https://evil.example/reports/AbCdEfGh12345678", "")} {
		if _, err := b.Call("raidImportReport", nativeArgs(arg)); err == nil {
			t.Errorf("accepted %s", arg)
		}
	}
	for url, want := range map[string]bool{wclog.ClientsPage: true, "https://www.warcraftlogs.com/": false, wclog.ClientsPage + "?x": false, "https://www.warcraftlogs.com/oauth/authorize?redirect_uri=x": false} {
		if got := validateExternalURL(url) == nil; got != want {
			t.Errorf("%s allowed %v", url, got)
		}
	}
}
