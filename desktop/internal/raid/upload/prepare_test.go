package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func rawInput(t *testing.T, b []byte) RawInput {
	t.Helper()
	p := filepath.Join(t.TempDir(), "WoWCombatLog.txt")
	if err := os.WriteFile(p, b, 0600); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(p, past, past); err != nil {
		t.Fatal(err)
	}
	n, _ := json.Marshal(map[string]any{"formatVersion": 1, "kind": "raid", "nightId": strings.Repeat("a", 64), "loggers": []string{"Example-Logger-Realm"}, "sourceLog": map[string]any{"sha256": sum(b), "bytes": len(b)}, "fights": []any{map[string]any{"type": "boss", "partial": false, "id": strings.Repeat("b", 64)}}})
	return RawInput{Path: p, Nights: []NightFile{{Name: "raid-20260101-aaaaaaaa.json", Bytes: n}}}
}
func TestPrepareManifestAndIndependentMembers(t *testing.T) {
	raw := bytes.Repeat([]byte("synthetic combat line\r\n"), 220000)
	in := rawInput(t, raw)
	in.Boundaries = []int64{int64(len("synthetic combat line\r\n")) * 3}
	prepared, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	m := prepared.Manifest
	if m.FormatVersion != 1 || m.RawHash != sum(raw) || m.RawBytes != int64(len(raw)) || m.PartCount != len(m.Parts) || m.Logger != "Example-Logger-Realm" || len(m.NightIDs) != 1 || m.NightIDs[0] != strings.Repeat("a", 64) {
		t.Fatalf("manifest %+v", m)
	}
	var joined bytes.Buffer
	for i, p := range prepared.parts {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if m.Parts[i].Bytes != int64(len(b)) || m.Parts[i].SHA256 != sum(b) || int64(len(b)) > PartMaxBytes {
			t.Fatal("part descriptor")
		}
		r := bytes.NewReader(b)
		for r.Len() > 0 {
			z, err := gzip.NewReader(r)
			if err != nil {
				t.Fatal(err)
			}
			z.Multistream(false)
			member, err := io.ReadAll(z)
			if err != nil {
				t.Fatal(err)
			}
			_ = z.Close()
			if len(member) > MemberRawBytes {
				t.Fatal("unbounded member")
			}
			joined.Write(member)
			if joined.Len() != len(raw) && member[len(member)-1] != '\n' {
				t.Fatal("member split a line")
			}
			if joined.Len() < len(raw) && joined.Len() > 0 && joined.Len() < int(in.Boundaries[0]) {
				t.Fatal("missing boundary")
			}
		}
	}
	if !bytes.Equal(joined.Bytes(), raw) {
		t.Fatal("not byte exact")
	}
	b, _ := os.ReadFile(in.Path)
	if sum(b) != sum(raw) {
		t.Fatal("changed user's source")
	}
	wire, _ := json.Marshal(m)
	var keys map[string]any
	_ = json.Unmarshal(wire, &keys)
	if len(keys) != 8 {
		t.Fatalf("unexpected manifest fields %s", wire)
	}
}
func TestPrepareFortyMiBPartLimit(t *testing.T) {
	// Incompressible data with bounded lines; no small test-only part limit.
	raw := make([]byte, 44<<20)
	_, _ = rand.New(rand.NewSource(23)).Read(raw)
	for i := 4095; i < len(raw); i += 4096 {
		raw[i] = '\n'
	}
	in := rawInput(t, raw)
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if len(p.parts) < 2 {
		t.Fatal("did not exercise the real 40 MiB split")
	}
	for _, d := range p.Manifest.Parts {
		if d.Bytes > 40*1024*1024 {
			t.Fatalf("oversize part %d", d.Bytes)
		}
	}
	if p.Manifest.RawHash != sum(raw) {
		t.Fatal("raw hash")
	}
}
func TestPrepareRefusesMissingNightEmptyHashActiveAndOversize(t *testing.T) {
	in := rawInput(t, []byte("synthetic\n"))
	no := in
	no.Nights = nil
	if _, err := Prepare(context.Background(), t.TempDir(), no, time.Now()); err == nil {
		t.Fatal("uploaded without written night")
	}
	bad := in
	bad.Nights = append([]NightFile(nil), in.Nights...)
	bad.Nights[0].Bytes = bytes.ReplaceAll(bad.Nights[0].Bytes, []byte(strings.Repeat("a", 64)), []byte(EmptyHash))
	if _, err := Prepare(context.Background(), t.TempDir(), bad, time.Now()); err == nil {
		t.Fatal("empty-hash identity admitted")
	}
	if _, err := Prepare(context.Background(), t.TempDir(), in, time.Now().Add(-9*time.Minute)); err == nil {
		t.Fatal("growing/recent log admitted")
	}
	f, err := os.OpenFile(in.Path, os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Truncate(RawMaxBytes + 1)
	_ = f.Close()
	if _, err := Prepare(context.Background(), t.TempDir(), in, time.Now()); err == nil {
		t.Fatal("over 2 GiB admitted")
	}
}
