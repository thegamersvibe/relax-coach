package browse

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestAurasWriterFailureKeepsBaseAndOtherExtras(t *testing.T) {
	in := sample(t)
	base, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range []string{"writer", "descriptor", "bytes"} {
		t.Run(failure, func(t *testing.T) {
			good := ExtraObject{Value: object{"kind": "auras"}}
			bad := ExtraObject{Seq: 1, Value: object{"kind": "auras"}}
			writer := extraFunc{kind: "auras", write: func(Night, []model.Fight) ([]ExtraObject, error) {
				switch failure {
				case "writer":
					return []ExtraObject{good}, errors.New("synthetic private diagnostic")
				case "descriptor":
					bad.Seq = -1
				case "bytes":
					bad.Value["payload"] = strings.Repeat("x", limits.ExtraJSONBytes)
				}
				return []ExtraObject{good, bad}, nil
			}}
			var r Registry
			if err := r.Register(writer); err != nil {
				t.Fatal(err)
			}
			if err := r.Register(extension("events", ExtraObject{Value: object{"kind": "events"}})); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			old := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(old)
			out, err := r.Encode(in)
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Parts) != len(base.Parts)+1 || len(out.Manifest.Extras) != 1 || out.Manifest.Extras[0].Kind != "events" {
				t.Fatal("other extras or base lost", out.Manifest)
			}
			for i, p := range base.Parts {
				if !bytes.Equal(p.JSON, out.Parts[i].JSON) || !bytes.Equal(p.Gzip, out.Parts[i].Gzip) {
					t.Fatal("base bytes changed")
				}
			}
			if !strings.Contains(logs.String(), "auras") || strings.Contains(logs.String(), "synthetic private diagnostic") {
				t.Fatal("missing or unsafe omission log", logs.String())
			}
			validateSnapshotPack(t, out)
			checkSurvivingExtraUpload(t, out)
		})
	}
}

// This package has no production pack uploader. Exercise its numbered upload
// seam with a local HTTP receiver; do not claim authenticated Storage coverage.
func checkSurvivingExtraUpload(t *testing.T, p Pack) {
	t.Helper()
	var mu sync.Mutex
	received := map[string][]byte{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		received[r.URL.Path] = raw
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	want := map[string][]byte{"/manifest": p.ManifestJSON}
	for _, part := range p.Parts {
		want[fmt.Sprintf("/parts/%d", part.Number)] = part.Gzip
	}
	for path, raw := range want {
		req, err := http.NewRequest(http.MethodPut, server.URL+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/gzip")
		if path == "/manifest" {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusNoContent {
			t.Fatal("upload refused", path)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != len(want) {
		t.Fatal("upload lost objects")
	}
	for path, raw := range want {
		if !bytes.Equal(received[path], raw) {
			t.Fatal("upload bytes changed", path)
		}
	}
}
