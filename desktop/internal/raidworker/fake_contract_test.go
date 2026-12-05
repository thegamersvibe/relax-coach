package raidworker

import (
	"bytes"
	"context"
	"io"
	"testing"
)

func TestFakeSiteRejectsIncorrectWholeProof(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.manifest = f.sources[0].Manifest
	f.verifying = true
	err := newClient(configFor(t, f.server.URL), testToken).call(context.Background(), "upload", map[string]any{
		"action": "verify_result", "receipt": "verify-receipt", "observedRawHash": sum([]byte("other bytes")), "observedRawBytes": f.manifest.RawBytes,
	}, nil)
	if err != ErrMismatch || f.whole || f.verifying || f.terminalStatus[f.manifest.RawHash] != "raw_hash_mismatch" || f.terminalAt[f.manifest.RawHash].IsZero() {
		t.Fatalf("incorrect proof accepted: %v whole=%t verifying=%t", err, f.whole, f.verifying)
	}
}

func TestFakeSitePersistsProofAndOnlyFullyEvaluatedDrops(t *testing.T) {
	for _, anotherNight := range []bool{false, true} {
		t.Run(map[bool]string{false: "all_nights_dropped", true: "unevaluated_night"}[anotherNight], func(t *testing.T) {
			wrong := syntheticLog(t, true, true)
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false), wrong)
			if anotherNight {
				f.sources[2].Manifest.NightIDs = append(f.sources[2].Manifest.NightIDs, sum([]byte("another declared night")))
			}
			c := mergeConfig(t, f)
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 1 || !f.whole || f.verifiedRawHash != f.manifest.RawHash {
				t.Fatalf("missing persisted finish proof: %+v %v whole=%t", s, err, f.whole)
			}
			terminal := f.terminalAt[sum(wrong)]
			if anotherNight {
				if !terminal.IsZero() || f.terminalStatus[sum(wrong)] != "" {
					t.Fatal("dropped a usable other-night input")
				}
			} else if terminal.IsZero() || f.terminalStatus[sum(wrong)] != "dropped" {
				t.Fatal("membership drop missing terminal status/age")
			}
			if _, err = Run(context.Background(), c, io.Discard); err != nil || !terminal.Equal(f.terminalAt[sum(wrong)]) {
				t.Fatal("poll changed terminal age", err)
			}
			// The HTTP finish schema rejects client attempts to supply the internal
			// verifiedRawHash proof that only the site may pass to its database.
			err = newClient(c, testToken).call(context.Background(), "upload", map[string]any{"action": "finish", "rawHash": f.manifest.RawHash, "verifiedRawHash": f.manifest.RawHash}, nil)
			if err != ErrProtocol {
				t.Fatal("accepted internal field from caller", err)
			}
		})
	}
}

func TestOverCapWaitingOmitsNightAndSourcesRefuse(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	for len(f.sources) < 202 {
		f.sources = append(f.sources, f.sources[1])
	}
	var out bytes.Buffer
	s, err := Run(context.Background(), mergeConfig(t, f), &out)
	if err != nil || s.Merged != 0 || f.starts != 0 || f.limitReplies != 0 {
		t.Fatalf("over-cap discovery: %+v %v", s, err)
	}
	_, err = newClient(configFor(t, f.server.URL), testToken).sources(context.Background(), f.night)
	if err != ErrSourceLimit || f.limitReplies != 1 {
		t.Fatalf("over-cap sources: %v", err)
	}
}
