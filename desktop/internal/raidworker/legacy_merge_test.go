package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"testing"
)

func TestMergeSourcesAcceptStoredLegacyProof(t *testing.T) {
	for _, field := range []string{"partsDigest", "rawSha256", "rawBytes", "all"} {
		t.Run(field, func(t *testing.T) {
			f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
			// The site offers legacy manifests only after its persisted whole proof.
			m := &f.sources[1].Manifest
			if field == "partsDigest" || field == "all" {
				m.PartsDigest = ""
			}
			if field == "rawSha256" || field == "all" {
				m.Parts[0].RawSHA256 = ""
			}
			if field == "rawBytes" || field == "all" {
				m.Parts[0].RawBytes = 0
			}
			before, _ := json.Marshal(f.sources)
			c := mergeConfig(t, f)
			cl := newClient(c, testToken)
			issued, err := cl.sources(context.Background(), f.night)
			if err != nil {
				t.Fatalf("whole-verified legacy source refused: %v", err)
			}
			for _, source := range issued.Sources {
				var sink bytes.Buffer
				observed, err := cl.observe(context.Background(), source, &sink)
				if err != nil || observed.Hash != source.Manifest.RawHash || observed.Bytes != source.Manifest.RawBytes {
					t.Fatalf("legacy bytes not verified: %+v %v", observed, err)
				}
			}
			// A legacy donor participates without weakening strict output admission.
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 1 || f.manifest.validate() != nil || len(f.reports) != 2 {
				t.Fatalf("legacy donor excluded: %+v %v", s, err)
			}
			after, _ := json.Marshal(f.sources)
			if !bytes.Equal(before, after) {
				t.Fatal("stored proof invented or source changed")
			}
		})
	}
}

func TestMergeSourcesKeepCurrentDigestStrict(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.sources[1].Manifest.PartsDigest = sum([]byte("wrong ordered digest"))
	_, err := newClient(mergeConfig(t, f), testToken).sources(context.Background(), f.night)
	if err != ErrProtocol {
		t.Fatalf("corrupt current source admitted: %v", err)
	}
}
