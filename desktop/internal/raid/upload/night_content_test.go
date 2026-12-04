package upload

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestR2OpinionContentRefusalMemo(t *testing.T) {
	var issued, confirmed atomic.Int32
	var accept atomic.Bool
	var origin string
	c, server := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/raid-nights/upload-url":
			n := issued.Add(1)
			reply(w, 200, map[string]any{"path": fmt.Sprintf("night-files/invented-%d.json.gz", n), "ticket": "invented-ticket", "signedUrl": origin + "/storage/night", "maxBytes": NightMaxBytes, "maxDecompressedBytes": NightMaxRawBytes})
		case "/storage/night":
			_, _ = io.Copy(io.Discard, r.Body)
			reply(w, 200, map[string]any{})
		case "/api/raid-nights/confirm":
			confirmed.Add(1)
			if accept.Load() {
				reply(w, 200, map[string]any{"ok": true, "id": "invented-night", "action": "insert"})
				return
			}
			reply(w, 400, map[string]any{"error": "invalid_schema", "refusals": []string{"invalid_schema"}})
		default:
			t.Errorf("unexpected route %s", r.URL.Path)
			reply(w, 404, map[string]string{"error": "not_found"})
		}
	})
	origin = server.URL
	if err := c.saveToken(testToken); err != nil {
		t.Fatal(err)
	}
	file := rawInput(t, []byte("Invented content memo log\n")).Nights[0]
	for i := 0; i < 3; i++ {
		if i == 1 {
			var err error
			c, err = NewClient(origin, c.dir)
			if err != nil {
				t.Fatal(err)
			}
		}
		if i == 2 {
			file.Name = "raid-renamed.json"
		}
		_, err := c.UploadNight(context.Background(), file)
		var refusal *Refusal
		if !AsRefusal(err, &refusal) || refusal.Code != "invalid_schema" {
			t.Fatalf("unexpected refusal: %v", err)
		}
	}
	refusedIssues, refusedConfirms := issued.Load(), confirmed.Load()
	accept.Store(true)
	file.Bytes = append(append([]byte(nil), file.Bytes...), '\n')
	result, err := c.UploadNight(context.Background(), file)
	t.Logf("same content: issues=%d confirms=%d (includes reopen and rename); different bytes: ok=%t error=%v", refusedIssues, refusedConfirms, result.OK, err)
	if !result.OK || err != nil {
		t.Fatal("changed content must not be suppressed")
	}
	if refusedIssues != 1 {
		t.Errorf("content-fixed refusal is not memoized by bytes")
	}
}
