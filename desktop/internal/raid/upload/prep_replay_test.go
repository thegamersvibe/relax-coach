package upload

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// dropRow models the site losing a complete row (retention, roll-back):
// the next start is a fresh admission with no stored manifest.
func dropRow(f *rawContractFake) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts, f.complete, f.verifying, f.confirmed, f.finishVerified = 0, false, false, nil, 0
	f.manifest, f.keys, f.generation, f.objects = Manifest{}, nil, nil, map[string][]byte{}
}

// r2 (a): a complete receipt with prep whose frozen copy is gone, against a
// site that no longer holds a complete row. The replay must not declare prep
// it cannot send: the upload goes prep-less from its start and completes,
// and a second send does not fail again.
func TestReplayWithoutFrozenBytesGoesPrepLess(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	first, err := FreezePrep(c.dir, []byte(prepFixture))
	if err != nil {
		t.Fatal(err)
	}
	in.Prep = first
	if err = c.UploadRaw(context.Background(), in); err != nil || !f.complete || f.manifest.Prep == nil {
		t.Fatalf("first upload %v %+v", err, f.manifest)
	}
	hash := f.manifest.RawHash
	if d, ok := c.completeReceipt(hash); !ok || d == nil || *d != *first {
		t.Fatalf("receipt prep %v %v", d, ok)
	}
	if err = os.Remove(filepath.Join(c.dir, prepDir, first.SHA256+".gz")); err != nil { // user or disk
		t.Fatal(err)
	}
	dropRow(f)
	var sent []Manifest
	f.onStart = func(m Manifest) { sent = append(sent, m) }
	for attempt := 1; attempt <= 2; attempt++ {
		if err = c.UploadRaw(context.Background(), in); err != nil {
			t.Fatalf("attempt %d: %v (sent preps %v)", attempt, err, sentPreps(sent))
		}
	}
	if len(sent) != 2 || sent[0].Prep != nil || sent[1].Prep != nil || !f.complete || f.manifest.Prep != nil {
		t.Fatalf("want two prep-less starts against the dropped row: preps %v complete %v", sentPreps(sent), f.complete)
	}
	if d, ok := c.completeReceipt(hash); !ok || d != nil {
		t.Fatalf("the new complete receipt must record no prep: %v %v", d, ok)
	}
}

// r2 (b): a frozen copy referenced by a complete receipt survives the save
// sweep and the 7-day start sweep, and is collectable once the receipt is
// gone. A receipt filed under another hash does not hold it.
func TestCompleteReceiptKeepsItsFrozenPrep(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir, &testTransport{linked: true, hold: make(chan struct{})})
	if err != nil {
		t.Fatal(err)
	}
	d, err := FreezePrep(dir, []byte(prepFixture))
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("d", 64)
	receipt, _ := json.Marshal(rawReceipt{rawSummary: rawSummary{RawHash: hash, Status: "complete", Confirmed: []int{0}}, Prep: d})
	if err = os.WriteFile(filepath.Join(dir, "raw-"+hash+".json"), receipt, 0600); err != nil {
		t.Fatal(err)
	}
	name := d.SHA256 + ".gz"
	old := time.Now().Add(-8 * 24 * time.Hour)
	_ = os.Chtimes(filepath.Join(dir, prepDir, name), old, old)
	m.mu.Lock()
	m.cleanPrepLocked(0)
	m.cleanPrepLocked(prepStaleAge)
	m.mu.Unlock()
	if got := prepFiles(t, dir); len(got) != 1 || got[0] != name {
		t.Fatalf("receipt-held copy after the sweeps: %v", got)
	}
	m.Close()
	m, err = NewManager(dir, &testTransport{linked: true, hold: make(chan struct{})})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if got := prepFiles(t, dir); len(got) != 1 || got[0] != name {
		t.Fatalf("receipt-held copy after a restart: %v", got)
	}
	// Misfiled: the receipt names another raw than its file name.
	other := strings.Repeat("e", 64)
	_ = os.Rename(filepath.Join(dir, "raw-"+hash+".json"), filepath.Join(dir, "raw-"+other+".json"))
	m.mu.Lock()
	m.cleanPrepLocked(0)
	m.mu.Unlock()
	if got := prepFiles(t, dir); len(got) != 0 {
		t.Fatalf("a misfiled receipt held the copy: %v", got)
	}
	// Removed receipt: collectable as before.
	d, _ = FreezePrep(dir, []byte(prepFixture))
	_ = os.WriteFile(filepath.Join(dir, "raw-"+hash+".json"), receipt, 0600)
	m.mu.Lock()
	m.cleanPrepLocked(0)
	m.mu.Unlock()
	if len(prepFiles(t, dir)) != 1 {
		t.Fatal("re-held copy lost")
	}
	_ = os.Remove(filepath.Join(dir, "raw-"+hash+".json"))
	m.mu.Lock()
	m.cleanPrepLocked(0)
	m.mu.Unlock()
	if got := prepFiles(t, dir); len(got) != 0 {
		t.Fatalf("copy kept after its receipt went: %v", got)
	}
}

// r2 (c): the start declared prep, then its bytes vanish before the prep
// object is sent. The upload ends with the named terminal refusal after one
// start, never os.Open("") or a prep-less retry against the pending row.
func TestPrepBytesVanishAfterStartIsTerminal(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("synthetic whole log\r\n"))
	d, err := FreezePrep(c.dir, []byte(prepFixture))
	if err != nil {
		t.Fatal(err)
	}
	in.Prep = d
	var sent []Manifest
	f.onStart = func(m Manifest) {
		sent = append(sent, m)
		staged, _ := filepath.Glob(filepath.Join(c.dir, "staging", "*", "prep.json.gz"))
		for _, s := range staged {
			_ = os.Remove(s)
		}
		_ = os.Remove(filepath.Join(c.dir, prepDir, d.SHA256+".gz"))
	}
	err = c.UploadRaw(context.Background(), in)
	if !errors.Is(err, ErrPrepVanished) || !terminalRawFailure(err) {
		t.Fatalf("want the terminal ErrPrepVanished, got %v (terminal %v)", err, terminalRawFailure(err))
	}
	if len(sent) != 1 || sent[0].Prep == nil {
		t.Fatalf("want exactly one prep-declaring start: %v", sentPreps(sent))
	}
}
