package raidworker

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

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
		raw := bytes.ReplaceAll(syntheticLog(t, v.complete, false), []byte("FA001ABC"), []byte(hex.EncodeToString(nonce[:])))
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
	metadata := map[string]string{"nightId": selected.NightID, "revision": selected.Revision, "rawHash": selected.RawHash}
	b, e = json.Marshal(metadata)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "fixture.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
}
