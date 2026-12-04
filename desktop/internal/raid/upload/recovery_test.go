package upload

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSameRawNightUpdateKeepsInflightUpload(t *testing.T) {
	for _, secondNight := range []bool{false, true} {
		t.Run(map[bool]string{false: "rescore-whitespace", true: "second-night"}[secondNight], func(t *testing.T) {
			m, c, f, in, release := heldRawUpload(t)
			next := RawInput{Path: in.Path, Nights: append([]NightFile(nil), in.Nights...)}
			if secondNight {
				next.Nights[0].Name = "raid-second.json"
				next.Nights[0].Bytes = []byte(strings.ReplaceAll(string(in.Nights[0].Bytes), strings.Repeat("a", 64), strings.Repeat("c", 64)))
			} else {
				next.Nights[0].Bytes = append(append([]byte(nil), in.Nights[0].Bytes...), '\n')
			}
			if err := m.Enqueue(next); err != nil {
				t.Fatal(err)
			}
			release()
			waitStatus(t, m, func(s Status) bool { return !s.Busy && (s.Pending == 0 || strings.Contains(s.Message, "stopped")) })
			f.mu.Lock()
			defer f.mu.Unlock()
			if !f.complete || f.abandons != 0 || f.starts != 1 || len(f.puts) != 1 {
				t.Fatalf("same raw was cancelled/restarted: complete=%v abandon=%d start=%d puts=%d", f.complete, f.abandons, f.starts, len(f.puts))
			}
			if m.Status().Pending != 0 {
				t.Fatal("updated night job lost or stuck")
			}
			_, source, _, _ := metadata(in.Nights)
			if _, err := os.Stat(filepath.Join(c.dir, "abandoned-"+source.SHA256)); !os.IsNotExist(err) {
				t.Fatal("same raw retired")
			}
			n := 0
			for _, call := range f.calls {
				if strings.Contains(call, "raid-nights/upload-url") {
					n++
				}
			}
			if n < 2 {
				t.Fatal("updated night never submitted")
			}
		})
	}
}
