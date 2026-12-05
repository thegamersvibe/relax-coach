package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestLegacyPartsUseRemainingWholeFileBudget(t *testing.T) {
	m, blobs := fixtureManifest([]byte("one"), bytes.Repeat([]byte("x"), 100), []byte("never read"))
	m.RawBytes = 5
	m.PartsDigest = ""
	for i := range m.Parts {
		m.Parts[i].RawBytes = 0
		m.Parts[i].RawSHA256 = ""
	}
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets++
		for i, b := range blobs {
			if r.URL.Path == fmt.Sprintf("/%d", i) {
				_, _ = w.Write(b)
				return
			}
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	s := Source{Manifest: m}
	for i, p := range m.Parts {
		s.Parts = append(s.Parts, Download{Object: p.Object, Path: fmt.Sprintf("/%d", i), SignedURL: fmt.Sprintf("%s/%d", srv.URL, i)})
	}
	var raw bytes.Buffer
	_, err := newClient(configFor(t, srv.URL), testToken).observe(context.Background(), s, &raw)
	if err != ErrIntegrity || raw.Len() != int(m.RawBytes+1) || gets != 2 {
		t.Fatalf("unbounded legacy data: %v decoded=%d downloads=%d", err, raw.Len(), gets)
	}
	m.RawBytes = maxRawBytes
	if m.validateStored() != nil {
		t.Fatal("exact whole-file limit refused")
	}
	m.RawBytes++
	if m.validateStored() != ErrProtocol {
		t.Fatal("over 2 GiB admitted")
	}
	m.RawBytes = 5
	if m.validate() != ErrProtocol {
		t.Fatal("legacy omissions admitted as new output")
	}
}

func TestStoredManifestRejectsMalformedPresentIdentity(t *testing.T) {
	for _, field := range []string{"partsDigest", "rawSha256", "rawBytes"} {
		for _, value := range []any{nil, "", float64(0), float64(-1)} {
			t.Run(fmt.Sprintf("%s/%v", field, value), func(t *testing.T) {
				m, _ := fixtureManifest([]byte("synthetic\n"))
				b, _ := json.Marshal(m)
				var wire map[string]any
				_ = json.Unmarshal(b, &wire)
				target := wire
				if field != "partsDigest" {
					target = wire["parts"].([]any)[0].(map[string]any)
				}
				target[field] = value
				b, _ = json.Marshal(wire)
				var decoded Manifest
				if e := json.Unmarshal(b, &decoded); e == nil && decoded.validateStored() == nil {
					t.Fatal("malformed present field treated as missing legacy data")
				}
			})
		}
	}
}

// Stored manifests are read compatibility, not permission to weaken admission.
func TestStoredManifestVerification(t *testing.T) {
	for _, kind := range []string{"legacy", "missing_digest", "missing_part_hash", "missing_part_bytes", "legacy_hash_mismatch", "legacy_length_mismatch", "current_bad_digest"} {
		t.Run(kind, func(t *testing.T) {
			m, blobs := fixtureManifest([]byte("first\n"), []byte("second\n"))
			actualHash, actualBytes := m.RawHash, m.RawBytes
			wireBytes, _ := json.Marshal(m)
			var wire map[string]any
			_ = json.Unmarshal(wireBytes, &wire)
			parts := wire["parts"].([]any)
			if strings.HasPrefix(kind, "legacy") || kind == "missing_digest" {
				delete(wire, "partsDigest")
			}
			for _, p := range parts {
				part := p.(map[string]any)
				if strings.HasPrefix(kind, "legacy") || kind == "missing_part_hash" {
					delete(part, "rawSha256")
				}
				if strings.HasPrefix(kind, "legacy") || kind == "missing_part_bytes" {
					delete(part, "rawBytes")
				}
			}
			if kind == "legacy_hash_mismatch" {
				wire["rawHash"] = strings.Repeat("b", 64)
			}
			if kind == "legacy_length_mismatch" {
				wire["rawBytes"] = float64(actualBytes + 1)
			}
			if kind == "current_bad_digest" {
				wire["partsDigest"] = strings.Repeat("c", 64)
			}
			wireBytes, _ = json.Marshal(wire)
			reports, downloads := 0, 0
			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				for i, blob := range blobs {
					if r.URL.Path == fmt.Sprintf("/part/%d", i) {
						downloads++
						_, _ = w.Write(blob)
						return
					}
				}
				var body map[string]any
				_ = json.NewDecoder(r.Body).Decode(&body)
				switch body["action"] {
				case "verify_source":
					ds := []Download{}
					for i, p := range m.Parts {
						path := fmt.Sprintf("/part/%d", i)
						ds = append(ds, Download{Object: p.Object, Path: path, SignedURL: srv.URL + path})
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"manifest": json.RawMessage(wireBytes), "parts": ds, "receipt": "stored-attempt", "manifestKind": "LEGACY", "expiresIn": 60})
				case "verify_result":
					reports++
					if body["observedRawHash"] != actualHash || body["observedRawBytes"] != float64(actualBytes) || body["receipt"] != "stored-attempt" || len(body) != 4 {
						t.Errorf("not the actual public proof: %v", body)
					}
					if body["observedRawHash"] != wire["rawHash"] || body["observedRawBytes"] != wire["rawBytes"] {
						w.WriteHeader(409)
						_, _ = io.WriteString(w, `{"error":"raw_hash_mismatch"}`)
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"rawHash": m.RawHash, "status": "pending", "wholeFile": "verified"})
				default:
					t.Errorf("unexpected action: %v", body)
					w.WriteHeader(400)
				}
			}))
			defer srv.Close()
			bad, err := newClient(configFor(t, srv.URL), testToken).verify(context.Background(), Job{wire["rawHash"].(string), "single"})
			if kind == "current_bad_digest" {
				if err != ErrProtocol || reports != 0 || downloads != 0 {
					t.Fatalf("strict digest refusal: %v reports=%d downloads=%d", err, reports, downloads)
				}
				return
			}
			if err != nil || bad != strings.HasSuffix(kind, "mismatch") || reports != 1 || downloads != len(blobs) {
				t.Fatalf("stored proof: bad=%t err=%v reports=%d downloads=%d", bad, err, reports, downloads)
			}
			var decoded Manifest
			if err := json.Unmarshal(wireBytes, &decoded); err != nil {
				t.Fatal(err)
			}
			roundTrip, _ := json.Marshal(decoded)
			var retained map[string]any
			_ = json.Unmarshal(roundTrip, &retained)
			if !reflect.DeepEqual(wire, retained) {
				t.Fatal("stored manifest fields were invented or rewritten")
			}
		})
	}
}
