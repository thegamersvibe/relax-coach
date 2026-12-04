package upload

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"os"
	"testing"
	"time"
)

// Tune deterministic incompressible input using the actual gzip implementation;
// never lower the production 40 MiB cap to manufacture a boundary fixture.
func memberAtCompressedSize(t *testing.T, seed []byte, want int) []byte {
	t.Helper()
	n := want - 64
	for tries := 0; tries < 12; tries++ {
		if n < 1 || n > len(seed) {
			t.Fatal("compressed boundary fixture out of range")
		}
		raw := append([]byte(nil), seed[:n]...)
		raw[n-1] = '\n'
		got := len(gzipBytes(t, raw))
		if got == want {
			return raw
		}
		n += want - got
	}
	t.Fatal("could not construct exact compressed boundary")
	return nil
}

func TestPrepareRawIdentityAtCompressedCut(t *testing.T) {
	block := make([]byte, MemberRawBytes)
	_, _ = rand.New(rand.NewSource(41)).Read(block)
	block[len(block)-1] = '\n'
	packedBytes := len(gzipBytes(t, block))
	members := int(PartMaxBytes) / packedBytes
	if members < 2 {
		t.Fatal("fixture needs multiple members before the cut")
	}
	prefix := bytes.Repeat(block, members)
	seed := make([]byte, MemberRawBytes)
	_, _ = rand.New(rand.NewSource(73)).Read(seed)
	for _, delta := range []int{-1, 0, 1} {
		t.Run(fmt.Sprintf("cap%+d", delta), func(t *testing.T) {
			tailSize := int(PartMaxBytes) - members*packedBytes + delta
			tail := memberAtCompressedSize(t, seed, tailSize)
			raw := append(append([]byte(nil), prefix...), tail...)
			in := rawInput(t, raw)
			for i := 1; i <= members; i++ {
				in.Boundaries = append(in.Boundaries, int64(i*MemberRawBytes))
			}
			p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			wantParts := 1
			if delta > 0 {
				wantParts = 2
			}
			if len(p.parts) != wantParts {
				t.Fatalf("compressed cap %+d: %d parts, want %d", delta, len(p.parts), wantParts)
			}
			if delta <= 0 && p.Manifest.Parts[0].Bytes != PartMaxBytes+int64(delta) {
				t.Fatal("fixture did not land on exact compressed boundary")
			}
			if delta > 0 && (p.Manifest.Parts[0].RawBytes != int64(len(prefix)) || p.Manifest.Parts[1].RawBytes != int64(len(tail))) {
				t.Fatal("raw bytes assigned to wrong side of compressed cut")
			}
			for _, part := range p.Manifest.Parts {
				if part.Bytes > PartMaxBytes {
					t.Fatal("compressed part over cap")
				}
			}
			assertRawPartIdentity(t, p)
			after, err := os.ReadFile(in.Path)
			if err != nil || !bytes.Equal(after, raw) || p.Manifest.RawHash != sum(raw) {
				t.Fatal("source or whole-file identity changed")
			}
		})
	}
}
