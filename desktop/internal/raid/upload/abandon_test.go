package upload

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

type rawAbandoner interface {
	AbandonRaw(context.Context, string) error
}

func TestAbandonNeverStartedOrCompletedRawMakesNoRequest(t *testing.T) {
	c, f := newRawContract(t)
	_ = c.saveToken(testToken)
	in := rawInput(t, []byte("completed synthetic\n"))
	_, source, _, err := metadata(in.Nights)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.AbandonRaw(context.Background(), source.SHA256); err != nil || len(f.calls) != 0 {
		t.Fatal("abandoned an unstarted raw")
	}
	if err = c.UploadRaw(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	count := len(f.calls)
	if err = c.AbandonRaw(context.Background(), source.SHA256); err != nil || len(f.calls) != count {
		t.Fatal("abandoned a completed raw")
	}
}

func TestAbandonHTTPIdempotentAndFailureDoesNotRetry(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			c, f := newRawContract(t)
			_ = c.saveToken(testToken)
			in, p := twoParts(t)
			f.interrupt = 0
			if err := c.transfer(context.Background(), p, rawWire{c}); err == nil {
				t.Fatal("expected interrupted upload")
			}
			a, ok := any(c).(rawAbandoner)
			if !ok {
				t.Fatal("client has no abandon operation")
			}
			f.abandonFailure = fail
			var logs bytes.Buffer
			oldLog := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(oldLog)
			err := a.AbandonRaw(context.Background(), p.Manifest.RawHash)
			if (err != nil) != fail {
				t.Fatalf("abandon error: %v", err)
			}
			if err := a.AbandonRaw(context.Background(), p.Manifest.RawHash); err != nil {
				t.Fatal(err)
			}
			if f.abandons != 1 {
				t.Fatalf("abandon attempts = %d", f.abandons)
			}
			if fail && !strings.Contains(logs.String(), "abandon") {
				t.Fatal("failure not logged")
			}
			if strings.Contains(logs.String(), testToken) || strings.Contains(logs.String(), c.base) {
				t.Fatal("private log output")
			}
			fresh, err := NewClient(c.base, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			if err := any(fresh).(rawAbandoner).AbandonRaw(context.Background(), p.Manifest.RawHash); err != nil {
				t.Fatal(err)
			}
			before := len(f.calls)
			if err := fresh.UploadRaw(context.Background(), in); err == nil {
				t.Fatal("abandoned hash revived")
			}
			if len(f.calls) != before {
				t.Fatal("abandoned upload made a request after restart")
			}
			if !fail {
				// The site's idempotence is distinct from local duplicate suppression.
				var out struct {
					RawHash string `json:"rawHash"`
					Status  string `json:"status"`
				}
				for i := 0; i < 2; i++ {
					if err := c.request(context.Background(), "POST", "/api/raid-logs/upload/abandon", map[string]string{"rawHash": p.Manifest.RawHash}, &out, true, false); err != nil {
						t.Fatal(err)
					}
					if out.RawHash != p.Manifest.RawHash || out.Status != "abandoned" {
						t.Fatal(out)
					}
				}
			}
		})
	}
}
