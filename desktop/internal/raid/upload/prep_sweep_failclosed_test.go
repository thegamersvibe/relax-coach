package upload

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeReceiptWithPrep stores a complete receipt that records prep as sent,
// plus that prep's frozen copy, with no job in state referencing either.
func writeReceiptWithPrep(t *testing.T, dir string) (receipt, gz string) {
	t.Helper()
	raw := strings.Repeat("b", 64)
	prepHash := strings.Repeat("c", 64)
	p := filepath.Join(dir, prepDir)
	if err := os.MkdirAll(p, 0700); err != nil {
		t.Fatal(err)
	}
	gz = filepath.Join(p, prepHash+".gz")
	if err := os.WriteFile(gz, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := rawReceipt{rawSummary: rawSummary{RawHash: raw, Status: "complete"}, Prep: &PrepDescriptor{SHA256: prepHash, Bytes: 1, RawBytes: 1}}
	data, _ := json.Marshal(rec)
	receipt = filepath.Join(dir, "raw-"+raw+".json")
	if err := os.WriteFile(receipt, data, 0600); err != nil {
		t.Fatal(err)
	}
	if d, ok := readCompleteReceipt(dir, raw); !ok || d == nil || d.SHA256 != prepHash {
		t.Fatalf("fixture receipt does not record its prep: %v %v", d, ok)
	}
	return receipt, gz
}

func newSweepManager(t *testing.T) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	m, err := NewManager(dir, &testTransport{linked: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close() })
	return m, dir
}

func sweep(m *Manager) {
	m.mu.Lock()
	m.cleanPrepLocked(0)
	m.mu.Unlock()
}

// A readable receipt keeps its copy (control for the unreadable case).
func TestPrepSweepKeepsReceiptHeldCopy(t *testing.T) {
	m, dir := newSweepManager(t)
	_, gz := writeReceiptWithPrep(t, dir)
	sweep(m)
	if _, err := os.Stat(gz); err != nil {
		t.Fatalf("receipt-held frozen copy deleted: %v", err)
	}
}

// A receipt that exists but cannot be read must not count as "no receipt":
// the sweep keeps every copy and tries again at the next save. An unrelated
// orphan that was there before the locked sweep survives it too: the whole
// sweep stops, not only the copy the receipt may name.
func TestPrepSweepFailsClosedOnUnreadableReceipt(t *testing.T) {
	m, dir := newSweepManager(t)
	receipt, gz := writeReceiptWithPrep(t, dir)
	orphan := filepath.Join(dir, prepDir, strings.Repeat("d", 64)+".gz")
	if err := os.WriteFile(orphan, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	release := holdUnreadable(t, receipt)
	sweep(m)
	release()
	if _, err := os.Stat(gz); err != nil {
		t.Fatalf("frozen copy deleted while its complete receipt was unreadable: %v", err)
	}
	if _, err := os.Stat(orphan); err != nil {
		t.Fatalf("unrelated copy deleted while a receipt was unreadable: %v", err)
	}
	// Once readable again, the same orphan goes and the held copy stays.
	sweep(m)
	if _, err := os.Stat(gz); err != nil {
		t.Fatalf("receipt-held copy deleted after the lock cleared: %v", err)
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatalf("unreferenced copy kept once receipts were readable: %v", err)
	}
}
