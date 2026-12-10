package raidworker

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// PR #144 review, point 2: a document whose "body" is JSON null is not a
// document. encoding/json leaves a string untouched on null, so the body read
// as "" and the empty string's sha256 matched; the loader then refused the
// empty rules and the night published with the built-in rules. null is valid
// only for a whole document (nothing saved); a body must be a JSON string, so
// the reply is malformed and the night is deferred: no upload starts.
func TestScoreConfigNullBodyDefersNight(t *testing.T) {
	empty := sum(nil)
	for name, reply := range map[string]string{
		"rules":    `{"rules":{"revision":7,"sha256":"` + empty + `","body":null},"baseline":null}`,
		"baseline": `{"rules":null,"baseline":{"version":"2026-01-02.1","sha256":"` + empty + `","body":null}}`,
	} {
		t.Run(name, func(t *testing.T) {
			if r, b, err := decodeScoreConfig([]byte(reply), nil, nil); err != ErrProtocol {
				t.Errorf("decoded a null body as a document: rules=%+v baseline=%+v err=%v", r, b, err)
			}
			f, c := scoreConfigSite(t, &fakeScoreConfig{status: 200, reply: []byte(reply)})
			s, err := Run(context.Background(), c, io.Discard)
			if err == nil || s.Merged != 0 || f.starts != 0 || f.finishes != 0 || f.configCalls != 1 {
				t.Fatalf("published despite a null body: %+v err=%v starts=%d finishes=%d calls=%d", s, err, f.starts, f.finishes, f.configCalls)
			}
			if len(s.Failures) != 1 || s.Failures[0].Reason != ErrProtocol.Error() {
				t.Fatalf("failures=%+v, want one %v", s.Failures, ErrProtocol)
			}
		})
	}
	// Any other non-string body is refused as well, and a cache file holding
	// a null body is not a cached document (the site sends the body again).
	for _, body := range []string{`null`, `0`, `true`, `{}`, `[]`} {
		raw := `{"revision":7,"sha256":"` + empty + `","body":` + body + `}`
		if d, err := decodeConfigDoc([]byte(raw), true, nil); err != ErrProtocol {
			t.Errorf("body %s: %+v %v", body, d, err)
		}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, rulesCacheName), []byte(`{"revision":7,"sha256":"`+empty+`","body":null}`), 0600); err != nil {
		t.Fatal(err)
	}
	if d := readConfigCache(dir, rulesCacheName, true); d != nil {
		t.Fatalf("a null-body cache file was read as a document: %+v", d)
	}
}
