package upload

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func syntheticPack(t *testing.T, version int) PackInput {
	t.Helper()
	night, revision := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var parts []PackPart
	var digests []map[string]any
	for i := 0; i < 2; i++ {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write([]byte(fmt.Sprintf(`{"formatVersion":%d,"value":%d}`, version, i)))
		_ = z.Close()
		path := "browse.json.gz"
		if i == 1 {
			path = "fight-" + strings.Repeat("c", 64) + ".json.gz"
		}
		parts = append(parts, PackPart{Path: "nights/" + night + "/" + revision + "/" + path, Gzip: b.Bytes()})
		digests = append(digests, map[string]any{"sha256": fmt.Sprintf("%x", sha256.Sum256(b.Bytes())), "bytes": b.Len()})
	}
	digests[1]["id"] = strings.Repeat("c", 64)
	manifest := map[string]any{"formatVersion": version, "revision": revision, "browse": digests[0], "fights": []any{digests[1]}, "totalBytes": len(parts[0].Gzip) + len(parts[1].Gzip)}
	if version == 2 {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write([]byte(`{"kind":"gear","players":[]}`))
		_ = z.Close()
		parts = append(parts, PackPart{Path: "nights/" + night + "/" + revision + "/x/gear/night/000.json.gz", Gzip: b.Bytes()})
		manifest["extras"] = []any{map[string]any{"kind": "gear", "fightId": nil, "seq": 0, "sha256": fmt.Sprintf("%x", sha256.Sum256(b.Bytes())), "bytes": b.Len()}}
		manifest["totalBytes"] = manifest["totalBytes"].(int) + b.Len()
	}
	data, _ := json.Marshal(manifest)
	return PackInput{NightID: night, Manifest: data, Parts: parts}
}

func TestPackDeviceProtocolResumesLostReply(t *testing.T) {
	for _, version := range []int{1, 2} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			p := syntheticPack(t, version)
			confirmed := []int{}
			stored := map[int][]byte{}
			puts := 0
			lose := true
			var base string
			c, s := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/storage/") {
					if r.Method != "PUT" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("x-upsert") != "false" || r.Header.Get("Content-Type") != "application/gzip" {
						t.Error("pack Storage credential boundary")
					}
					var i int
					_, _ = fmt.Sscanf(r.URL.Path, "/storage/%d", &i)
					stored[i], _ = io.ReadAll(r.Body)
					puts++
					if lose {
						lose = false
						h := w.(http.Hijacker)
						conn, _, _ := h.Hijack()
						_ = conn.Close()
						return
					}
					reply(w, 200, map[string]any{})
					return
				}
				if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+testToken {
					t.Error("pack device admission")
				}
				status := "pending"
				if len(confirmed) == len(p.Parts) {
					status = "complete"
				}
				switch r.URL.Path {
				case "/api/raid-nights/" + p.NightID + "/pack/start":
					decodeBody(t, r, json.RawMessage(p.Manifest))
					uploads := []any{}
					for i, part := range p.Parts {
						state := "missing"
						if stored[i] != nil {
							state = "uploaded"
						}
						if contains(confirmed, i) {
							state = "confirmed"
						}
						u := map[string]any{"part": i, "path": strings.TrimSuffix(part.Path, ".gz") + "-00000000-0000-4000-8000-000000000001.gz", "sha256": fmt.Sprintf("%x", sha256.Sum256(part.Gzip)), "bytes": len(part.Gzip), "state": state}
						if state == "missing" {
							u["signedUrl"] = fmt.Sprintf("%s/storage/%d", base, i)
						}
						uploads = append(uploads, u)
					}
					reply(w, 200, map[string]any{"revision": strings.Repeat("b", 64), "status": status, "confirmed": confirmed, "uploads": uploads})
				case "/api/raid-nights/" + p.NightID + "/pack/finish":
					var v struct {
						Revision string `json:"revision"`
						Part     int    `json:"part"`
					}
					d := json.NewDecoder(r.Body)
					d.DisallowUnknownFields()
					if d.Decode(&v) != nil || v.Revision != strings.Repeat("b", 64) || stored[v.Part] == nil {
						t.Error("wrong finish binding/order")
					}
					if !contains(confirmed, v.Part) {
						confirmed = append(confirmed, v.Part)
					}
					if len(confirmed) == len(p.Parts) {
						status = "complete"
					}
					reply(w, 200, map[string]any{"revision": v.Revision, "status": status, "confirmed": confirmed})
				default:
					t.Error("unexpected pack route", r.URL.Path)
					reply(w, 404, map[string]string{"error": "not_found"})
				}
			})
			base = s.URL
			if err := c.saveToken(testToken); err != nil {
				t.Fatal(err)
			}
			if err := c.UploadPack(context.Background(), p); err == nil {
				t.Fatal("lost PUT reply accepted")
			}
			next, err := NewClient(s.URL, c.dir)
			if err != nil {
				t.Fatal(err)
			}
			if err = next.UploadPack(context.Background(), p); err != nil {
				t.Fatal(err)
			}
			if err = next.UploadPack(context.Background(), p); err != nil {
				t.Fatal(err)
			}
			if puts != len(p.Parts) || len(confirmed) != len(p.Parts) {
				t.Fatalf("resume overwrote parts: puts=%d confirmed=%v", puts, confirmed)
			}
			for i, part := range p.Parts {
				if !bytes.Equal(stored[i], part.Gzip) {
					t.Fatal("pack bytes changed")
				}
			}
		})
	}
}
