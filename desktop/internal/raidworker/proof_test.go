package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type proofPadding struct{}

func (proofPadding) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = '~'
	}
	return len(p), nil
}
func writeLargeProof(t *testing.T, dir, nonce, nightID string) {
	t.Helper()
	whole := sha256.New()
	var hashes []string
	m := Manifest{FormatVersion: 1, Logger: "Synthetic verification", NightIDs: []string{nightID}}
	for i, n := range []int64{1 << 29, 1 << 28, (1 << 28) + 1} {
		path := filepath.Join(dir, fmt.Sprintf("large-%d.gz", i))
		f, e := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		compressed := sha256.New()
		z := gzip.NewWriter(io.MultiWriter(f, compressed))
		part := sha256.New()
		w := io.MultiWriter(z, part, whole)
		remain := n
		if i == 0 {
			b := []byte("synthetic verify-only " + nonce + "\n")
			if _, e = w.Write(b); e != nil {
				t.Fatal(e)
			}
			remain -= int64(len(b))
		}
		if _, e = io.CopyN(w, proofPadding{}, remain); e != nil {
			t.Fatal(e)
		}
		if e = z.Close(); e != nil {
			t.Fatal(e)
		}
		if e = f.Close(); e != nil {
			t.Fatal(e)
		}
		st, e := os.Stat(path)
		if e != nil {
			t.Fatal(e)
		}
		rawHash := hex.EncodeToString(part.Sum(nil))
		hashes = append(hashes, rawHash)
		m.Parts = append(m.Parts, RawPart{Object: Object{SHA256: hex.EncodeToString(compressed.Sum(nil)), Bytes: st.Size()}, RawSHA256: rawHash, RawBytes: n})
		m.RawBytes += n
	}
	m.RawHash = hex.EncodeToString(whole.Sum(nil))
	m.PartCount = len(m.Parts)
	var joined []byte
	for i, h := range hashes {
		if i > 0 {
			joined = append(joined, '\n')
		}
		joined = append(joined, h...)
	}
	m.PartsDigest = digest(joined)
	if e := m.validate(); e != nil {
		t.Fatal(e)
	}
	b, e := json.Marshal(m)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "large-manifest.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
}

// Explicitly opt-in exporter for isolated, synthetic real-handler proofs.
// It never reads a captured log and does not pretend to implement the browse writer.
func TestExportSyntheticProof(t *testing.T) {
	dir := os.Getenv("RAID_WORKER_SYNTHETIC_FIXTURE_DIR")
	if dir == "" {
		t.Skip("opt-in synthetic fixture export")
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	var nonce [4]byte
	if _, e := rand.Read(nonce[:]); e != nil {
		t.Fatal(e)
	}
	var selected Analysis
	for _, v := range []struct {
		name     string
		complete bool
	}{{"complete", true}, {"thin", false}} {
		raw := bytes.ReplaceAll(syntheticLog(t, v.complete, true, false), []byte("FA001ABC"), []byte(hex.EncodeToString(nonce[:])))
		if e := os.WriteFile(filepath.Join(dir, v.name+".log"), raw, 0600); e != nil {
			t.Fatal(e)
		}
		a, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
		if e != nil || len(a) != 1 {
			t.Fatalf("analyze %v", e)
		}
		if v.complete {
			selected = a[0]
		}
	}
	b := selected.Night.Bytes
	var e error
	if e = os.WriteFile(filepath.Join(dir, "night.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	late := bytes.ReplaceAll(shiftedLog(t, syntheticLog(t, false, true, true), 2e9), []byte("FA001ABC"), []byte(hex.EncodeToString(nonce[:])))
	latePath, incoming := analysisFile(t, dir, "late.log", late)
	x, e := newFightAssembler(dir, filepath.Join(dir, "complete.log"), selected)
	if e != nil {
		t.Fatal(e)
	}
	if e = x.consider(context.Background(), latePath, incoming); e != nil {
		t.Fatal(e)
	}
	composed, changed, e := x.compose(context.Background())
	if e != nil || !changed {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(composed)
	if e != nil {
		t.Fatal(e)
	}
	_, growth := analysisFile(t, dir, "growth.log", raw)
	if !x.accepts(growth) {
		t.Fatal("growth guard")
	}
	if e = os.WriteFile(filepath.Join(dir, "growth-night.json"), growth.Night.Bytes, 0600); e != nil {
		t.Fatal(e)
	}
	metadata := map[string]string{"nightId": selected.NightID, "revision": selected.Revision, "rawHash": selected.RawHash, "growthRevision": growth.Revision, "growthRawHash": growth.RawHash}
	writeLargeProof(t, dir, hex.EncodeToString(nonce[:]), selected.NightID)
	b, e = json.Marshal(metadata)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "fixture.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
}
