package upload

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Ported from mani's probe (zz_probe_prep_reupload_test.go): a raw already
// uploaded and complete WITHOUT prep (a 1.9.9 upload) is re-sent by this
// build with a frozen prep. The site (0042_score_publish_preswitch.sql:655)
// refuses any start whose manifest differs from the stored row, so the
// re-upload must build the prep-less manifest fresh and carry no excerpt.
func TestReuploadOfCompleteRawAddsNoPrep(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	if err := c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if !f.complete || f.manifest.Prep != nil {
		t.Fatalf("first upload %+v", f.manifest)
	}
	d, err := FreezePrep(c.dir, []byte(prepFixture))
	if err != nil {
		t.Fatal(err)
	}
	in.Prep = d
	err = c.UploadRaw(context.Background(), in)
	var r *Refusal
	if errors.As(err, &r) && r.Code == "upload_conflict" {
		t.Fatalf("REPRO: the same raw re-sent with prep is refused upload_conflict")
	}
	if err != nil || f.manifest.Prep != nil || len(f.puts) != 1 {
		t.Fatalf("re-upload err=%v prep=%v puts=%v", err, f.manifest.Prep, f.puts)
	}
}

// A night re-split since its first upload re-uploads with its NEW night ids
// (computed fresh, never replayed) and no excerpt, so the site can see the
// re-declare (migration 0048). The fake site stands in for that admission.
func TestReuploadOfResplitNightSendsNewIDsAndNoPrep(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	if err := c.UploadRaw(context.Background(), in); err != nil || !f.complete {
		t.Fatal(err)
	}
	var night map[string]any
	_ = json.Unmarshal(in.Nights[0].Bytes, &night)
	newID := strings.Repeat("c", 64)
	night["nightId"] = newID
	in.Nights[0].Bytes, _ = json.Marshal(night)
	in.Nights[0].Name = "raid-20260101-cccccccc.json"
	d, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = d
	f.starts, f.complete, f.confirmed, f.puts = 0, false, nil, nil // site 0048 admits the re-declare
	if err := c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if f.manifest.Prep != nil || len(f.manifest.NightIDs) != 1 || f.manifest.NightIDs[0] != newID {
		t.Fatalf("re-split re-upload manifest %+v", f.manifest)
	}
}

// A 1.9.10 raw uploaded with one excerpt and re-captured with different
// excerpt bytes re-uploads without any excerpt: the second capture is never
// sent and no prep object is uploaded.
func TestReuploadAfterRecaptureSendsNoExcerpt(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	first, _ := FreezePrep(c.dir, []byte(prepFixture))
	in.Prep = first
	if err := c.UploadRaw(context.Background(), in); err != nil || !f.complete || f.manifest.Prep == nil {
		t.Fatalf("first upload %v %+v", err, f.manifest)
	}
	second, _ := FreezePrep(c.dir, []byte(strings.Replace(prepFixture, "nights={}", "nights={} ", 1)))
	in.Prep = second
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	f.quietConflict = true // the site compares manifests exactly (0042:655)
	_ = c.UploadRaw(context.Background(), in)
	if len(sent) != 1 || sent[0].Prep != nil || len(f.puts) != 2 {
		t.Fatalf("re-capture re-upload sent %+v puts %v", sent, f.puts)
	}
}

func captureLog(t *testing.T) *bytes.Buffer {
	var buf bytes.Buffer
	prev, flags := log.Writer(), log.Flags()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev); log.SetFlags(flags) })
	return &buf
}

// A missing or damaged frozen prep never fails the job: the raw goes without
// the excerpt and one line is logged.
func TestUploadRawMissingOrDamagedPrepGoesWithoutIt(t *testing.T) {
	for _, damage := range []func(string) error{
		os.Remove,
		func(p string) error { return os.WriteFile(p, []byte("not a gzip"), 0600) },
	} {
		c, f := newRawContract(t)
		_ = c.saveToken(testToken)
		in := rawInput(t, []byte("synthetic whole log\r\n"))
		d, _ := FreezePrep(c.dir, []byte(prepFixture))
		in.Prep = d
		if err := damage(filepath.Join(c.dir, prepDir, d.SHA256+".gz")); err != nil {
			t.Fatal(err)
		}
		buf := captureLog(t)
		if err := c.UploadRaw(context.Background(), in); err != nil {
			t.Fatalf("job failed on a bad prep copy: %v", err)
		}
		if !f.complete || f.manifest.Prep != nil || len(f.puts) != 1 {
			t.Fatalf("site manifest %+v puts %v", f.manifest, f.puts)
		}
		if n := strings.Count(buf.String(), "\n"); n != 1 {
			t.Fatalf("want one log line, got %q", buf.String())
		}
	}
}

func prepFiles(t *testing.T, dir string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, prepDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A frozen prep copy is deleted when its job ends (success, refusal or
// give-up all leave the queue or stop the job); one still referenced by a
// live job survives.
func TestFrozenPrepDeletedWhenJobEnds(t *testing.T) {
	for _, end := range []string{"success", "refusal", "give-up"} {
		t.Run(end, func(t *testing.T) {
			dir := t.TempDir()
			m, err := NewManager(dir, &testTransport{linked: true})
			if err != nil {
				t.Fatal(err)
			}
			a := rawInput(t, []byte("synthetic a\n"))
			a.PrepExcerpt = []byte(prepFixture)
			b := rawInput(t, []byte("synthetic b\n"))
			b.PrepExcerpt = []byte(strings.Replace(prepFixture, "nights={}", "nights={} ", 1))
			if err = m.Enqueue(a); err != nil {
				t.Fatal(err)
			}
			if err = m.Enqueue(b); err != nil {
				t.Fatal(err)
			}
			if got := prepFiles(t, dir); len(got) != 2 {
				t.Fatalf("frozen %v", got)
			}
			live := m.state.Jobs[1].Input.Prep.SHA256 + ".gz"
			m.mu.Lock()
			s := m.state
			switch end {
			case "success", "refusal":
				s.Jobs = append([]queued(nil), s.Jobs[1:]...)
			case "give-up":
				retireJob(&s, s.Jobs[0])
			}
			err = m.saveLocked(s)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if got := prepFiles(t, dir); len(got) != 1 || got[0] != live {
				t.Fatalf("after %s: %v, want only %s", end, got, live)
			}
		})
	}
}

// At start, prep copies older than 7 days that no live job references are
// swept; a referenced one survives whatever its age.
func TestFrozenPrepStartupSweep(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, &testTransport{linked: true})
	if err != nil {
		t.Fatal(err)
	}
	a := rawInput(t, []byte("synthetic a\n"))
	a.PrepExcerpt = []byte(prepFixture)
	if err = m.Enqueue(a); err != nil {
		t.Fatal(err)
	}
	m.Close()
	live := m.state.Jobs[0].Input.Prep.SHA256 + ".gz"
	old := time.Now().Add(-8 * 24 * time.Hour)
	stale := filepath.Join(dir, prepDir, strings.Repeat("d", 64)+".gz")
	fresh := filepath.Join(dir, prepDir, strings.Repeat("e", 64)+".gz")
	for _, p := range []string{stale, fresh} {
		if err := os.WriteFile(p, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Chtimes(stale, old, old)
	_ = os.Chtimes(filepath.Join(dir, prepDir, live), old, old)
	m2, err := NewManager(dir, &testTransport{linked: true})
	if err != nil {
		t.Fatal(err)
	}
	defer m2.Close()
	got := strings.Join(prepFiles(t, dir), ",")
	if strings.Contains(got, filepath.Base(stale)) || !strings.Contains(got, live) || !strings.Contains(got, filepath.Base(fresh)) {
		t.Fatalf("after start: %s", got)
	}
}
