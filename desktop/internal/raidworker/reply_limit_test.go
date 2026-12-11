package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type replyLimitTransport struct {
	body   io.Reader
	status int // 0: 200
}

func (t replyLimitTransport) RoundTrip(*http.Request) (*http.Response, error) {
	status := t.status
	if status == 0 {
		status = 200
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(t.body)}, nil
}

type spacesReader struct{ count int64 }

func (r *spacesReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	r.count += int64(len(p))
	return len(p), nil
}
func TestControlReplyLimitStopsAtOneOverflowByte(t *testing.T) {
	for _, extra := range []int64{0, 1, 4096} {
		spaces := &spacesReader{}
		body := io.LimitReader(spaces, maxControlReplyBytes+extra)
		cl := newClient(configFor(t, "http://127.0.0.1"), testToken)
		cl.http.Transport = replyLimitTransport{body: body}
		err := cl.call(context.Background(), "originals", nil, nil)
		if (extra == 0 && err != nil) || (extra > 0 && err != ErrProtocol) || spaces.count != maxControlReplyBytes+min(extra, 1) {
			t.Fatalf("extra=%d read=%d limit=%d err=%v", extra, spaces.count, maxControlReplyBytes, err)
		}
	}
	t.Logf("derived reply budget=%d bytes", maxControlReplyBytes)
}

// PR #144 round 3 (SF1): a 5xx or 429 is retry_required whatever its body,
// including a body over the control reply cap (a proxy's page); a 4xx over
// the cap stays site_protocol_invalid.
func TestOverCapErrorReplyKeepsStatusClass(t *testing.T) {
	for status, want := range map[int]error{503: ErrRetry, 502: ErrRetry, 429: ErrRetry, 404: ErrProtocol} {
		spaces := &spacesReader{}
		cl := newClient(configFor(t, "http://127.0.0.1"), testToken)
		cl.http.Transport = replyLimitTransport{io.LimitReader(spaces, maxControlReplyBytes+1), status}
		if err := cl.call(context.Background(), "upload", map[string]any{"action": "finish"}, nil); err != want {
			t.Fatalf("status %d over the cap = %v, want %v", status, err, want)
		}
	}
}

// All source/part/night/text counts are pinned independently to #7's schema.
// This tests metadata admission only; no invented object is downloaded.
func TestSourcesReplyAtContractMaximum(t *testing.T) {
	all := make([]Source, 201)
	for i := range all {
		raw := []byte(fmt.Sprintf("invented source %d part\n", i))
		m, _ := fixtureManifest(raw)
		part := m.Parts[0]
		m.Parts = make([]RawPart, 60)
		hashes := make([]string, 60)
		for j := range m.Parts {
			m.Parts[j], hashes[j] = part, part.RawSHA256
		}
		m.PartCount, m.RawBytes = 60, int64(len(raw)*60)
		m.RawHash, m.PartsDigest = digest(bytes.Repeat(raw, 60)), digest([]byte(strings.Join(hashes, "\n")))
		m.Logger, m.Header = strings.Repeat("\x00", 256), strings.Repeat("\x00", 4096)
		m.FirstLineTime, m.LastLineTime = strings.Repeat("\x00", 80), strings.Repeat("\x00", 80)
		m.NightIDs = make([]string, 100)
		for j := range m.NightIDs {
			m.NightIDs[j] = digest([]byte(fmt.Sprintf("night %d", j)))
		}
		m.Index = &Object{SHA256: digest([]byte("index")), Bytes: 1 << 20}
		if err := m.validate(); err != nil {
			t.Fatal(err)
		}
		s := Source{Role: "input", Coverage: []string{m.RawHash}, Manifest: m}
		objects := []Object{}
		for _, p := range m.Parts {
			objects = append(objects, p.Object)
		}
		objects = append(objects, *m.Index)
		for j, o := range objects {
			path := fmt.Sprintf("raw/%s/part-%03d-00000000-0000-4000-8000-000000000000.gz", m.RawHash, j)
			url := "https://storage.example/storage/v1/object/sign/raid-logs/" + path + "?token="
			url += strings.Repeat("x", 2048-len(url))
			s.Parts = append(s.Parts, Download{Object: o, Path: path, SignedURL: url})
		}
		all[i] = s
	}
	all[0].Role = "baseline"
	all[0].Coverage = nil
	for i := 0; i < 201; i++ {
		all[0].Coverage = append(all[0].Coverage, digest([]byte(fmt.Sprintf("old root %d", i))))
	}
	payload, err := json.Marshal(originals{Sources: all, Receipt: strings.Repeat("x", 22000)})
	if err != nil {
		t.Fatal(err)
	}
	if len(payload) <= 4<<20 {
		t.Fatal("fixture does not expose old cap")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(payload) }))
	defer srv.Close()
	got, err := newClient(configFor(t, srv.URL), testToken).sources(context.Background(), all[0].Manifest.NightIDs[0])
	if err != nil || len(got.Sources) != 201 || len(got.Sources[0].Parts) != 61 {
		t.Fatalf("maximum shape refused: bytes=%d sources=%d err=%v", len(payload), len(got.Sources), err)
	}
	t.Logf("maximum shape: sources=201 raw_parts=60 index_parts=1 reply_bytes=%d", len(payload))
}
