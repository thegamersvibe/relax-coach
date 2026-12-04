package upload

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

type checkpointRemote struct {
	rawRemote
	p       *Prepared
	calls   int
	invalid string
}

func (r *checkpointRemote) finish(context.Context, string) (rawSummary, error) {
	r.calls++
	n := r.calls
	if n > r.p.Manifest.PartCount {
		n = r.p.Manifest.PartCount
	}
	var bytes int64
	for _, part := range r.p.Manifest.Parts[:n] {
		bytes += part.RawBytes
	}
	if r.invalid == "zero" {
		bytes = 0
	}
	if r.invalid == "wrong-prefix" {
		bytes--
	}
	return rawSummary{}, &Refusal{Status: 503, Code: "try_again", Retry: true, Progress: &FinishProgress{VerifiedParts: n, TotalParts: r.p.Manifest.PartCount, VerifiedRawBytes: bytes}}
}
func TestFinishProgressRequiresExactRawPrefix(t *testing.T) {
	for _, invalid := range []string{"zero", "wrong-prefix", ""} {
		t.Run(invalid, func(t *testing.T) {
			_, p := manyPreparedParts(t, 60)
			c, _ := newRawContract(t)
			c.backoff = 0
			remote := &checkpointRemote{p: p, invalid: invalid}
			shown := 0
			ctx := context.WithValue(context.Background(), finishProgressKey{}, func(FinishProgress) { shown++ })
			_, err := c.finishRaw(ctx, p, remote, false)
			expected := 8
			if invalid == "" {
				expected = 63
			}
			if !errors.Is(err, errFinishExhausted) || remote.calls != expected {
				t.Fatalf("calls=%d want=%d error=%v", remote.calls, expected, err)
			}
			if invalid != "" && shown != 0 {
				t.Fatalf("displayed impossible checkpoints: %d", shown)
			}
		})
	}
}
func TestWholeFilePendingProgressIsTolerant(t *testing.T) {
	p := decodeFinishProgress([]byte(`{"verifiedParts":1,"totalParts":1,"verifiedRawBytes":5,"wholeFile":"pending","futureField":"ignored"}`))
	if p == nil || !strings.Contains(p.text(), "whole-file") {
		t.Fatalf("whole-file phase not shown: %+v", p)
	}
}

func TestPersistedHashMismatchIsRecoverableRefusal(t *testing.T) {
	hash := strings.Repeat("b", 64)
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		decodeBody(t, r, map[string]string{"rawHash": hash})
		reply(w, 400, map[string]any{"error": "raw_hash_mismatch"})
	})
	_ = c.saveToken(testToken)
	_, err := (rawWire{c}).finish(context.Background(), hash)
	var refusal *Refusal
	if !AsRefusal(err, &refusal) || refusal.Status != 400 || refusal.Code != "raw_hash_mismatch" || retryable(err) || !strings.Contains(err.Error(), "re-upload") {
		t.Fatalf("mismatch not mapped: %v", err)
	}
}
