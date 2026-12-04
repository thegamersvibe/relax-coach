package upload

import (
	"context"
	"strings"
	"testing"
)

func TestOrderedPartsDigestExact(t *testing.T) {
	_, p := twoParts(t)
	const want = "4db1d5f9cad45bd6ebb4d3211dbb2329bbe856890e3adef5b200cdb9b39adb6b"
	if p.Manifest.PartsDigest != want {
		t.Fatalf("ordered ASCII hex/LF digest: %s", p.Manifest.PartsDigest)
	}
	reversed := []PartDigest{p.Manifest.Parts[1], p.Manifest.Parts[0]}
	if orderedPartsDigest(reversed) == want {
		t.Fatal("part order discarded")
	}
}

func TestManifestRawIdentityAdmission(t *testing.T) {
	_, p := twoParts(t)
	cases := []struct {
		name   string
		change func(*Manifest)
	}{
		{"missing digest", func(m *Manifest) { m.PartsDigest = "" }},
		{"trailing LF", func(m *Manifest) {
			m.PartsDigest = sum([]byte(m.Parts[0].RawSHA256 + "\n" + m.Parts[1].RawSHA256 + "\n"))
		}},
		{"reordered digest", func(m *Manifest) { m.PartsDigest = orderedPartsDigest([]PartDigest{m.Parts[1], m.Parts[0]}) }},
		{"missing part hash", func(m *Manifest) { m.Parts[0].RawSHA256 = ""; m.PartsDigest = orderedPartsDigest(m.Parts) }},
		{"uppercase part hash", func(m *Manifest) {
			m.Parts[0].RawSHA256 = strings.ToUpper(m.Parts[0].RawSHA256)
			m.PartsDigest = orderedPartsDigest(m.Parts)
		}},
		{"zero raw part", func(m *Manifest) { m.Parts[0].RawBytes = 0 }},
		{"negative raw part", func(m *Manifest) { m.Parts[0].RawBytes = -1 }},
		{"oversize raw part", func(m *Manifest) { m.Parts[0].RawBytes = RawMaxBytes + 1 }},
		{"sum differs", func(m *Manifest) { m.Parts[0].RawBytes++ }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := p.Manifest
			m.Parts = append([]PartDigest(nil), m.Parts...)
			tc.change(&m)
			if validManifest(m) {
				t.Error("client admitted invalid raw part claims")
			}
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			_, err := (rawWire{c}).start(context.Background(), m)
			var refusal *Refusal
			if !AsRefusal(err, &refusal) || refusal.Status != 400 || refusal.Code != "invalid_manifest" {
				t.Errorf("start accepted invalid raw part claims: %v", err)
			}
			if f.starts != 0 || len(f.objects) != 0 {
				t.Error("invalid manifest allocated upload state")
			}
		})
	}
}

func TestFinishRejectsPartRawIdentity(t *testing.T) {
	for _, mode := range []string{"hash", "length"} {
		t.Run(mode, func(t *testing.T) {
			_, p := twoParts(t)
			if mode == "hash" {
				p.Manifest.Parts[0].RawSHA256 = sum([]byte("different raw bytes\n"))
			} else {
				// Keep the total length correct: whole-file checks cannot catch this.
				p.Manifest.Parts[0].RawBytes++
				p.Manifest.Parts[1].RawBytes--
			}
			p.Manifest.PartsDigest = orderedPartsDigest(p.Manifest.Parts)
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			f.finishPartBudget = 1
			err := c.transfer(context.Background(), p, rawWire{c})
			var refusal *Refusal
			want := "raw_part_hash_mismatch"
			if mode == "length" {
				want = "raw_part_size_mismatch"
			}
			if !AsRefusal(err, &refusal) || refusal.Code != want || f.complete {
				t.Fatalf("false raw identity finished: %v complete=%v", err, f.complete)
			}
			if f.finishes != 1 || f.finishVerified != 0 {
				t.Fatal("invalid raw part advanced checkpoint")
			}
			if f.generation[0] != 1 || f.generation[1] != 0 || contains(f.confirmed, 0) || !contains(f.confirmed, 1) || len(f.objects) != 2 {
				t.Fatal("finish rejection did not retire only the invalid attempt without deleting objects")
			}
		})
	}
}

func TestFinishDefersWholeFileHashToWorker(t *testing.T) {
	_, p := twoParts(t)
	// Deliberately wrong row identity, but exact compressed and raw part claims.
	// The real builder never does this; finish no longer owns whole-file hashing.
	p.Manifest.RawHash = sum([]byte("worker must detect this wrong identity\n"))
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	if err := c.transfer(context.Background(), p, rawWire{c}); err != nil || !f.complete {
		t.Fatalf("part verification still tried to verify whole-file identity: %v", err)
	}
}
