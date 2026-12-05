package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVerifyMembersCapsCorruptionAndTransport(t *testing.T) {
	for _, kind := range []string{"members", "compressed_hash", "raw_hash", "crc", "truncated", "cap", "network"} {
		t.Run(kind, func(t *testing.T) {
			m, z := fixtureManifest([]byte("one\ntwo\n"))
			data := z[0]
			if kind == "members" {
				data = append(zip([]byte("one\n")), zip([]byte("two\n"))...)
				m.Parts[0].Bytes = int64(len(data))
				m.Parts[0].SHA256 = sum(data)
			}
			switch kind {
			case "compressed_hash":
				m.Parts[0].SHA256 = strings.Repeat("e", 64)
			case "raw_hash":
				m.Parts[0].RawSHA256 = strings.Repeat("d", 64)
				m.PartsDigest = sum([]byte(m.Parts[0].RawSHA256))
			case "crc":
				data[len(data)-5] ^= 1
			case "truncated":
				data = data[:len(data)-2]
			case "cap":
				m.RawBytes = 1
				m.Parts[0].RawBytes = 1
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if kind == "network" {
					w.WriteHeader(503)
					io.WriteString(w, testToken)
					return
				}
				w.Write(data)
			}))
			defer srv.Close()
			c := newClient(configFor(t, srv.URL), testToken)
			s := Source{Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "immutable", SignedURL: srv.URL}}}
			o, e := c.observe(context.Background(), s, nil)
			if kind == "members" {
				if e != nil || o.Hash != m.RawHash || o.Bytes != m.RawBytes {
					t.Fatalf("members: %+v %v", o, e)
				}
			} else if e == nil {
				t.Fatal("bad stream accepted")
			}
			if e != nil && strings.Contains(e.Error(), testToken) {
				t.Fatal("token in error")
			}
		})
	}
}
func TestTokenPermissionsAndProviderErrorRedaction(t *testing.T) {
	c := configFor(t, "http://127.0.0.1:1")
	if e := os.Chmod(c.TokenFile, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := readToken(c.TokenFile); e != ErrConfig {
		t.Fatal(e)
	}
	os.Chmod(c.TokenFile, 0600)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		io.WriteString(w, `{"error":"`+testToken+`"}`)
	}))
	defer s.Close()
	c.SiteURL = s.URL
	var out bytes.Buffer
	_, e := Run(context.Background(), c, &out)
	if e == nil || strings.Contains(e.Error()+out.String(), testToken) {
		t.Fatal("provider secret escaped")
	}
}
func TestAuthStopsWithoutRetryOrStorage(t *testing.T) {
	for _, status := range []int{401, 403} {
		calls := 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++; w.WriteHeader(status) }))
		_, e := Run(context.Background(), configFor(t, s.URL), io.Discard)
		s.Close()
		if e != ErrAuth || calls != 1 {
			t.Fatalf("%v calls=%d", e, calls)
		}
	}
}
func TestLocalLockSurvivesProcessRetries(t *testing.T) {
	c := configFor(t, "http://127.0.0.1:1")
	_, e := openState(c.StateDir)
	if e != nil {
		t.Fatal(e)
	}
	unlock, e := lockState(c.StateDir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = lockState(c.StateDir); e != ErrRetry {
		t.Fatal("concurrent lock admitted")
	}
	unlock()
	unlock, e = lockState(c.StateDir)
	if e != nil {
		t.Fatal(e)
	}
	unlock()
}
func TestVerifyLargeStreamBoundedHeap(t *testing.T) {
	if testing.Short() {
		t.Skip("stream memory probe")
	}
	const size int64 = 512 << 20
	block := bytes.Repeat([]byte("synthetic-stream-row\n"), 16384)
	h := sha256.New()
	remaining := size
	for remaining > 0 {
		n := min(remaining, int64(len(block)))
		h.Write(block[:n])
		remaining -= n
	}
	rawHash := hex.EncodeToString(h.Sum(nil))
	// Generate gzip to disk, not a 512-MiB test allocation, then serve its stream.
	f, e := os.CreateTemp(t.TempDir(), "large-*.gz")
	if e != nil {
		t.Fatal(e)
	}
	gz := gzip.NewWriter(f)
	remaining = size
	for remaining > 0 {
		n := min(remaining, int64(len(block)))
		if _, e = gz.Write(block[:n]); e != nil {
			t.Fatal(e)
		}
		remaining -= n
	}
	if e = gz.Close(); e != nil {
		t.Fatal(e)
	}
	f.Seek(0, 0)
	ch := sha256.New()
	compressed, e := io.Copy(ch, f)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		src, e := os.Open(f.Name())
		if e != nil {
			t.Error(e)
			return
		}
		defer src.Close()
		io.Copy(w, src)
	}))
	defer srv.Close()
	m := Manifest{FormatVersion: 1, RawHash: rawHash, RawBytes: size, PartCount: 1, PartsDigest: sum([]byte(rawHash)), Parts: []RawPart{{Object: Object{SHA256: hex.EncodeToString(ch.Sum(nil)), Bytes: compressed}, RawSHA256: rawHash, RawBytes: size}}, NightIDs: []string{strings.Repeat("a", 64)}, Logger: "Synthetic"}
	s := Source{Manifest: m, Parts: []Download{{Object: m.Parts[0].Object, Path: "immutable", SignedURL: srv.URL}}}
	runtime.GC()
	var start runtime.MemStats
	runtime.ReadMemStats(&start)
	var peak atomic.Uint64
	peak.Store(start.HeapAlloc)
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				var mem runtime.MemStats
				runtime.ReadMemStats(&mem)
				for {
					old := peak.Load()
					if mem.HeapAlloc <= old || peak.CompareAndSwap(old, mem.HeapAlloc) {
						break
					}
				}
			}
		}
	}()
	c := configFor(t, srv.URL)
	c.RequestTimeout = time.Minute
	observed, e := newClient(c, testToken).observe(context.Background(), s, nil)
	close(done)
	<-stopped
	if e != nil || observed.Hash != rawHash || observed.Bytes != size {
		t.Fatalf("large verify: %v bytes=%d", e, observed.Bytes)
	}
	const capBytes = 64 << 20
	if peak.Load() > capBytes {
		t.Fatalf("heap peak=%d cap=%d", peak.Load(), capBytes)
	}
	t.Logf("raw_bytes=%d gzip_bytes=%d baseline_heap=%d peak_heap=%d cap=%d", size, compressed, start.HeapAlloc, peak.Load(), capBytes)
}
