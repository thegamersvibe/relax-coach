package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// raidPrepSave is officerSave with an invented prep store: Alia (in the
// fixture log) reports inside the run's window, once more a day earlier
// (outside it), and a name absent from the log reports too.
func raidExcerptSave(store string) string {
	return strings.TrimSuffix(officerSave(), "}") + "," + store + "}"
}

func raidExcerptStore() string {
	at := time.Date(2026, 12, 9, 16, 30, 0, 0, time.UTC).Unix()
	early := at - 86400
	body := func(name string, clock int64, stock string) string {
		return strconv.Quote(strings.Join([]string{"1", "0.2.0", name, "MAGE", "60", "143", "ready", strconv.FormatInt(clock, 10), stock, "-", "-"}, "\t"))
	}
	ts := func(v int64) string { return strconv.FormatInt(v, 10) }
	night := func(day int64, s int64, reports string, bodies string) string {
		return "{day=" + ts(day) + ",windows={{openedAt=" + ts(s) + ",reports={" + reports + "}}},reports={" + bodies + "}}"
	}
	return "prep={version=2,nights={" +
		night((early+43200)/86400, early, `["alia-pvp-eu"]={receivedAt=`+ts(early)+`,report=1}`, `["alia-pvp-eu"]={`+body("Alia-PvP-EU", early, "flask,13512,9")+`}`) + "," +
		night((at+43200)/86400, at, `["alia-pvp-eu"]={receivedAt=`+ts(at)+`,report=1},["absent-pvp-eu"]={receivedAt=`+ts(at)+`,report=1}`,
			`["alia-pvp-eu"]={`+body("Alia-PvP-EU", at, "flask,13512,1;potion,13444,4")+`},["absent-pvp-eu"]={`+body("Absent-PvP-EU", at, "flask,13512,2")+`}`) +
		"}}"
}

func raidQueuedPrep(t *testing.T, dir string, in upload.RawInput) []byte {
	t.Helper()
	if in.Prep == nil {
		return nil
	}
	gz, err := os.ReadFile(filepath.Join(dir, "prep", in.Prep.SHA256+".gz"))
	if err != nil || raidUploadHash(gz) != in.Prep.SHA256 || int64(len(gz)) != in.Prep.Bytes {
		t.Fatalf("frozen prep %v", err)
	}
	z, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil || int64(len(raw)) != in.Prep.RawBytes {
		t.Fatalf("frozen prep raw %d %v", len(raw), err)
	}
	return raw
}

// Scoring queues the night with the excerpt of the save it scored with: only
// the in-window report of a logged player, none of the ranks.
func TestRaidOpenQueuesBoundedPrepExcerpt(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidExcerptSave(raidExcerptStore()))
	path, _ := raidAutoLog(t, game)
	_, _, dir := raidAutoUploads(t, b, true, true)
	raidCallHTML(t, b, "raidOpen", path)
	_, in := raidAutoQueued(t, dir)
	got := raidQueuedPrep(t, dir, in)
	if got == nil {
		t.Fatalf("no prep queued: %+v", in)
	}
	for _, leak := range []string{"Invented Guild", "officer", "ranks", "Absent", "13512,9", "Alia-Stone"} {
		if bytes.Contains(got, []byte(leak)) {
			t.Fatalf("excerpt carries %q:\n%s", leak, got)
		}
	}
	if !bytes.Contains(got, []byte("flask,13512,1;potion,13444,4")) || !bytes.HasPrefix(got, []byte("RelaxRaidDB")) {
		t.Fatalf("excerpt lacks the in-window report:\n%s", got)
	}
}

// No prep store, or an invalid one: the night is queued as before, without
// prep, and never with a partial excerpt.
func TestRaidOpenWithoutValidPrepQueuesNoPrep(t *testing.T) {
	for label, save := range map[string]string{
		"no store":      officerSave(),
		"wrong version": raidExcerptSave(strings.Replace(raidExcerptStore(), "prep={version=2", "prep={version=3", 1)),
		"bad body":      raidExcerptSave(strings.Replace(raidExcerptStore(), `\t0.2.0\t`, `\t0.2.0\x01\t`, 1)),
	} {
		t.Run(label, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			raidRankSave(t, game, "A#1", save)
			path, _ := raidAutoLog(t, game)
			_, _, dir := raidAutoUploads(t, b, true, true)
			raidCallHTML(t, b, "raidOpen", path)
			_, in := raidAutoQueued(t, dir)
			if in.Prep != nil || len(in.Nights) != 1 {
				t.Fatalf("queued %+v", in)
			}
			if entries, _ := os.ReadDir(filepath.Join(dir, "prep")); len(entries) != 0 {
				t.Fatal("an omitted excerpt left a frozen file")
			}
		})
	}
}

// Upload-only (server scoring live) carries the same excerpt, scoped by the
// find pass's night ids for this raw.
func TestUploadOnlyQueuesBoundedPrepExcerpt(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	raidRankSave(t, game, "A#1", raidExcerptSave(raidExcerptStore()))
	path, _ := raidAutoLog(t, game)
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	if _, err := raidUploadOnlyCall(b, path); err != nil {
		t.Fatal(err)
	}
	_, in := raidAutoQueued(t, dir)
	got := raidQueuedPrep(t, dir, in)
	if in.Found == nil || got == nil || !bytes.Contains(got, []byte("flask,13512,1;potion,13444,4")) || bytes.Contains(got, []byte("Absent")) || bytes.Contains(got, []byte("Invented Guild")) {
		t.Fatalf("upload-only prep %+v\n%s", in, got)
	}
}

// The excerpt's scope is bound to the queued upload's own raw: a reader whose
// bytes differ from the digest the night ids came from yields no excerpt.
func TestRaidPrepExcerptBindsTheQueuedRawDigest(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	save := []byte(raidExcerptSave(raidExcerptStore()))
	raidRankSave(t, game, "A#1", string(save))
	path, raw := raidAutoLog(t, game)
	_, _, dir := raidAutoUploads(t, b, true, true)
	raidCallHTML(t, b, "raidOpen", path)
	_, in := raidAutoQueued(t, dir)
	if b.raidPrepExcerpt(in, bytes.NewReader(raw), save) == nil {
		t.Fatal("the same raw yields no excerpt")
	}
	grown := append(append([]byte(nil), raw...), raw[len(raw)-80:]...)
	if got := b.raidPrepExcerpt(in, bytes.NewReader(grown), save); got != nil {
		t.Fatalf("excerpt for other raw bytes:\n%s", got)
	}
}

// The only real RelaxRaid.lua available (pulled 2026-12-14, sanitized: every
// string replaced with invented text, structure and numbers kept) holds a
// valid prep store with 0 nights. Upload-only with it queues exactly what it
// queues with no save at all: no prep field, no frozen file, the same status,
// and no error or warning. Real-data parity is not exercisable from it.
func TestRaidUploadOnlyRealEmptyStoreFixture(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("testdata", "raidsave", "real-empty-prep-store.lua"))
	if err != nil || !bytes.Contains(fixture, []byte(`["nights"] = {`)) {
		t.Fatalf("fixture %v", err)
	}
	run := func(save []byte) (nativeUploadStatus, upload.RawInput, string, []byte) {
		game, _, b := raidOpeningFixture(t)
		if save != nil {
			raidRankSave(t, game, "A#1", string(save))
		}
		path, raw := raidAutoLog(t, game)
		m, f, dir := raidAutoUploads(t, b, true, true)
		m.SetServerScoring(true)
		raidUploadOnlyRole(f, "officer")
		s, err := raidUploadOnlyCall(b, path)
		if err != nil {
			t.Fatal(err)
		}
		_, in := raidAutoQueued(t, dir)
		if b.raidPrepExcerpt(in, bytes.NewReader(raw), save) != nil {
			t.Fatal("excerpt from a store with no nights")
		}
		return s, in, dir, raw
	}
	s, in, dir, _ := run(fixture)
	base, baseIn, _, _ := run(nil)
	if in.Prep != nil || in.PrepExcerpt != nil || in.Found == nil {
		t.Fatalf("queued %+v", in)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, "prep")); len(entries) != 0 {
		t.Fatal("frozen prep file for an empty store")
	}
	if !reflect.DeepEqual(s, base) || !reflect.DeepEqual(in.Nights, baseIn.Nights) || !reflect.DeepEqual(in.Found, baseIn.Found) {
		t.Fatalf("empty store changes the upload:\n%+v\n%+v", s, base)
	}
	if text := strings.ToLower(fmt.Sprintf("%+v", s)); strings.Contains(text, "prep") || strings.Contains(text, "warn") {
		t.Fatalf("status surfaces prep: %+v", s)
	}
}
