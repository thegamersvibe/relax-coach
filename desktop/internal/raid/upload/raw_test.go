package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"
	"time"
)

func gzipBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if _, err := z.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// This fake exercises the attempt state machine separately from the evolving
// PR #4 JSON codec. The final route fixture belongs in raw_contract_test.go.
type attemptFake struct {
	t                       *testing.T
	url                     string
	manifest                Manifest
	confirmed               []int
	generation              []int
	objects                 map[string][]byte
	puts                    []int
	confirms                []int
	interrupt               int
	mismatch                int
	interrupted, mismatched bool
}

func newAttemptFake(t *testing.T, m Manifest) *attemptFake {
	f := &attemptFake{t: t, manifest: m, generation: make([]int, m.PartCount), objects: map[string][]byte{}, interrupt: -1, mismatch: -1}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var part, attempt int
		if _, err := fmt.Sscanf(r.URL.Path, "/part-%d/attempt-%d.gz", &part, &attempt); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if r.Method != "PUT" || r.Header.Get("Content-Type") != "application/gzip" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("Storage request boundary")
		}
		if _, exists := f.objects[r.URL.Path]; exists {
			t.Error("overwrote an existing attempt")
			w.WriteHeader(409)
			return
		}
		b, _ := io.ReadAll(r.Body)
		f.objects[r.URL.Path] = b
		f.puts = append(f.puts, part)
		if part == f.mismatch && !f.mismatched {
			f.mismatched = true
			f.objects[r.URL.Path] = []byte("corrupt")
		}
		if part == f.interrupt && !f.interrupted {
			f.interrupted = true
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	f.url = server.URL
	t.Cleanup(server.Close)
	return f
}
func (f *attemptFake) start(ctx context.Context, m Manifest) (rawStart, error) {
	if !reflect.DeepEqual(m, f.manifest) {
		f.t.Fatal("manifest changed on resume")
	}
	v := rawStart{rawSummary: rawSummary{RawHash: m.RawHash, Status: "pending", Confirmed: append([]int(nil), f.confirmed...)}}
	for part := range m.Parts {
		if contains(f.confirmed, part) {
			continue
		}
		path := fmt.Sprintf("/part-%d/attempt-%d.gz", part, f.generation[part])
		state, url := "missing", f.url+path
		if _, ok := f.objects[path]; ok {
			state = "uploaded"
			url = ""
		}
		v.Parts = append(v.Parts, rawPart{Part: part, Attempt: fmt.Sprint(f.generation[part]), State: state, URL: url, Path: path})
	}
	return v, nil
}
func (f *attemptFake) confirm(ctx context.Context, raw string, part int, attempt string) (rawSummary, error) {
	if part < 0 || part >= len(f.manifest.Parts) {
		return rawSummary{}, &Refusal{Status: 400, Code: "invalid_part"}
	}
	f.confirms = append(f.confirms, part)
	p := fmt.Sprintf("/part-%d/attempt-%s.gz", part, attempt)
	b, ok := f.objects[p]
	if !ok {
		return rawSummary{}, &Refusal{Status: 409, Code: "object_missing"}
	}
	if sum(b) != f.manifest.Parts[part].SHA256 {
		f.generation[part]++
		return rawSummary{}, &Refusal{Status: 400, Code: "part_hash_mismatch"}
	}
	if !contains(f.confirmed, part) {
		f.confirmed = append(f.confirmed, part)
	}
	return rawSummary{raw, "pending", append([]int(nil), f.confirmed...)}, nil
}
func (f *attemptFake) finish(ctx context.Context, raw string) (rawSummary, error) {
	if len(f.confirmed) != len(f.manifest.Parts) {
		return rawSummary{}, errors.New("finish before per-part confirm")
	}
	return rawSummary{raw, "complete", append([]int(nil), f.confirmed...)}, nil
}
func TestRawResumeAndFreshAttemptOnMismatch(t *testing.T) {
	// Real 40 MiB boundary is covered by Prepare; these two independent members
	// exercise two-part transfer without repeating the large compression fixture.
	in := rawInput(t, []byte("one\ntwo\n"))
	p, err := Prepare(context.Background(), t.TempDir(), in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// Split the prepared member into two valid staged gzip objects for this seam.
	p.parts, p.Manifest.Parts = nil, nil
	for i, b := range [][]byte{[]byte("one\n"), []byte("two\n")} {
		compressed := gzipBytes(t, b)
		path := fmt.Sprintf("%s/transfer-%d.gz", p.dir, i)
		if err := os.WriteFile(path, compressed, 0600); err != nil {
			t.Fatal(err)
		}
		p.parts = append(p.parts, path)
		p.Manifest.Parts = append(p.Manifest.Parts, fixturePartDigest(b, compressed))
	}
	p.Manifest.PartCount = 2
	p.Manifest.PartsDigest = orderedPartsDigest(p.Manifest.Parts)
	c, _ := testClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected site route") })
	_ = c.saveToken(testToken)
	fake := newAttemptFake(t, p.Manifest)
	fake.interrupt = 1
	if err = c.transfer(context.Background(), p, fake); err == nil {
		t.Fatal("interruption not returned")
	}
	if !reflect.DeepEqual(fake.confirmed, []int{0}) {
		t.Fatal("first part not confirmed", fake.confirmed)
	}
	if err = c.transfer(context.Background(), p, fake); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fake.puts, []int{0, 1}) {
		t.Fatal("resume resent confirmed or uploaded part", fake.puts)
	}
	fake = newAttemptFake(t, p.Manifest)
	fake.mismatch = 1
	if err = c.transfer(context.Background(), p, fake); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fake.puts, []int{0, 1, 1}) {
		t.Fatal("mismatch resent wrong parts", fake.puts)
	}
	if _, exists := fake.objects["/part-1/attempt-0.gz"]; !exists {
		t.Fatal("confirm deleted rejected attempt")
	}
	if _, exists := fake.objects["/part-1/attempt-1.gz"]; !exists {
		t.Fatal("resend reused old attempt")
	}
	after, _ := os.ReadFile(in.Path)
	if sum(after) != p.Manifest.RawHash {
		t.Fatal("local file changed")
	}
	_, err = fake.confirm(context.Background(), p.Manifest.RawHash, 99, "0")
	var refusal *Refusal
	if !AsRefusal(err, &refusal) || refusal.Status != 400 {
		t.Fatal("invalid part status", err)
	}
}
