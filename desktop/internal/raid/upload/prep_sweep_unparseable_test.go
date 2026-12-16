package upload

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A receipt that reads but does not parse (torn by a crash mid-write, or
// garbage bytes) is unreadable, as record and AbandonRaw already treat it
// (readReceipt, the rule all three share): the sweep keeps every copy, the
// one the receipt may name and unrelated ones alike, until it parses again.
func TestPrepSweepKeepsCopiesOnUnparseableReceipt(t *testing.T) {
	hash := strings.Repeat("b", 64)
	for _, tc := range []struct {
		name string
		torn func(valid []byte) []byte
		// sharedRule: record and AbandonRaw refuse the same file. A complete
		// receipt whose prep alone does not decode is still complete to them
		// (they never read prep); only the sweep needs prep, and keeps.
		sharedRule bool
	}{
		{"truncated", func(valid []byte) []byte { return valid[:len(valid)-12] }, true},
		{"cut-before-prep", func(valid []byte) []byte { return valid[:strings.Index(string(valid), `"prep"`)] }, true},
		{"garbage", func([]byte) []byte { return []byte("\x00\xff\xfe garbage \x1b[0m}") }, true},
		{"empty", func([]byte) []byte { return nil }, true},
		{"prep-not-a-descriptor", func([]byte) []byte {
			return []byte(`{"rawHash":"` + hash + `","status":"complete","prep":5}`)
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := newSweepManager(t)
			receipt, gz := writeReceiptWithPrep(t, dir)
			valid, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(receipt, tc.torn(valid), 0600); err != nil {
				t.Fatal(err)
			}
			orphan := filepath.Join(dir, prepDir, strings.Repeat("d", 64)+".gz")
			if err := os.WriteFile(orphan, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
			sweep(m)
			if _, err := os.Stat(gz); err != nil {
				t.Fatalf("frozen copy deleted while its receipt was unparseable: %v", err)
			}
			if _, err := os.Stat(orphan); err != nil {
				t.Fatalf("copy deleted while a receipt was unparseable: %v", err)
			}
			if tc.sharedRule {
				c, err := NewClient("http://127.0.0.1:1", dir)
				if err != nil {
					t.Fatal(err)
				}
				if err := c.record(rawSummary{RawHash: hash, Status: "started"}, nil); err == nil {
					t.Fatal("record accepted an unreadable receipt")
				}
				assertAbandonReadError(t, c, dir, hash, "an unreadable receipt")
			}
			// Once the receipt is whole again the sweep resumes as before.
			if err := os.WriteFile(receipt, valid, 0600); err != nil {
				t.Fatal(err)
			}
			sweep(m)
			if _, err := os.Stat(gz); err != nil {
				t.Fatalf("receipt-held copy deleted after the receipt was repaired: %v", err)
			}
			if _, err := os.Stat(orphan); !os.IsNotExist(err) {
				t.Fatalf("unreferenced copy kept once the receipt parsed: %v", err)
			}
		})
	}
}

// assertAbandonReadError: AbandonRaw refuses with the read error itself and
// writes no abandoned- marker (it never got past the receipt). A failure later
// on (the marker, or the request to the unreachable site) is not this refusal.
func assertAbandonReadError(t *testing.T, c *Client, dir, hash, what string) {
	t.Helper()
	err := c.AbandonRaw(context.Background(), hash)
	if err == nil || err.Error() != "Could not read upload state." {
		t.Fatalf("AbandonRaw on %s: %v, want the read error", what, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "abandoned-"+hash)); !os.IsNotExist(err) {
		t.Fatalf("AbandonRaw on %s left an abandoned- marker: %v", what, err)
	}
}

// Control for assertAbandonReadError: a readable pending receipt that
// records a prep (the same fixture, status started) gets past the receipt:
// AbandonRaw writes its marker and fails only at the unreachable site.
func TestAbandonRawPendingReceiptWithPrepGetsPastTheReceipt(t *testing.T) {
	dir := t.TempDir()
	receipt, _ := writeReceiptWithPrep(t, dir)
	hash := strings.Repeat("b", 64)
	var rec rawReceipt
	data, err := os.ReadFile(receipt)
	if err != nil || json.Unmarshal(data, &rec) != nil || rec.Prep == nil {
		t.Fatalf("fixture: %v %+v", err, rec)
	}
	rec.Status = "started"
	if data, err = json.Marshal(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(receipt, data, 0600); err != nil {
		t.Fatal(err)
	}
	if r, err := readReceipt(dir, hash); err != nil || r == nil || r.Status != "started" || len(r.Prep) == 0 {
		t.Fatalf("fixture: pending receipt with prep reads as %+v, %v", r, err)
	}
	c, err := NewClient("http://127.0.0.1:1", dir)
	if err != nil {
		t.Fatal(err)
	}
	err = c.AbandonRaw(context.Background(), hash)
	if err == nil || err.Error() == "Could not read upload state." {
		t.Fatalf("AbandonRaw on a pending receipt: %v, want the unreachable site's error", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "abandoned-"+hash)); err != nil {
		t.Fatalf("AbandonRaw on a pending receipt wrote no abandoned- marker: %v", err)
	}
}

// Controls: a valid complete receipt keeps only the copy it names, and with
// no receipt at all an unreferenced copy goes, as before.
func TestPrepSweepParseableAndMissingReceiptUnchanged(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		m, dir := newSweepManager(t)
		_, gz := writeReceiptWithPrep(t, dir)
		orphan := filepath.Join(dir, prepDir, strings.Repeat("d", 64)+".gz")
		if err := os.WriteFile(orphan, []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		sweep(m)
		if _, err := os.Stat(gz); err != nil {
			t.Fatalf("receipt-held copy deleted: %v", err)
		}
		if _, err := os.Stat(orphan); !os.IsNotExist(err) {
			t.Fatalf("unreferenced copy kept beside a valid receipt: %v", err)
		}
	})
	t.Run("missing", func(t *testing.T) {
		m, dir := newSweepManager(t)
		receipt, gz := writeReceiptWithPrep(t, dir)
		if err := os.Remove(receipt); err != nil {
			t.Fatal(err)
		}
		sweep(m)
		if _, err := os.Stat(gz); !os.IsNotExist(err) {
			t.Fatalf("copy with no receipt and no job kept: %v", err)
		}
	})
	// A file that parses but is not this raw's receipt stays "no receipt" to
	// the sweep (prep_replay_test.go pins the misfiled case), while record
	// and AbandonRaw still refuse it.
	for name, body := range map[string]func(valid []byte) []byte{
		"other-raw": func([]byte) []byte {
			return []byte(`{"rawHash":"` + strings.Repeat("e", 64) + `","status":"complete","prep":{"sha256":"` + strings.Repeat("c", 64) + `","bytes":1,"rawBytes":1}}`)
		},
		"oversize": func(valid []byte) []byte {
			return append(append([]byte{}, valid...), []byte(strings.Repeat(" ", limits.Response))...)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, dir := newSweepManager(t)
			receipt, gz := writeReceiptWithPrep(t, dir)
			valid, err := os.ReadFile(receipt)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(receipt, body(valid), 0600); err != nil {
				t.Fatal(err)
			}
			hash := strings.Repeat("b", 64)
			c, err := NewClient("http://127.0.0.1:1", dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.record(rawSummary{RawHash: hash, Status: "started"}, nil); err == nil {
				t.Fatal("record accepted a foreign receipt")
			}
			assertAbandonReadError(t, c, dir, hash, "a foreign receipt")
			sweep(m)
			if _, err := os.Stat(gz); !os.IsNotExist(err) {
				t.Fatalf("copy held by a foreign receipt: %v", err)
			}
		})
	}
	t.Run("incomplete", func(t *testing.T) {
		m, dir := newSweepManager(t)
		receipt, gz := writeReceiptWithPrep(t, dir)
		data, _ := json.Marshal(rawSummary{RawHash: strings.Repeat("b", 64), Status: "started"})
		if err := os.WriteFile(receipt, data, 0600); err != nil {
			t.Fatal(err)
		}
		sweep(m)
		if _, err := os.Stat(gz); !os.IsNotExist(err) {
			t.Fatalf("copy named by no complete receipt kept: %v", err)
		}
	})
}
