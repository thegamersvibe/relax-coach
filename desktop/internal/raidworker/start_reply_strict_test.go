package raidworker

import (
	"bytes"
	"context"
	"io"
	"testing"
)

// PR #151 review r1. A 2xx start reply is read as strictly as finish's
// complete: unique keys, no reply key in another case and no error key beside
// the status. Otherwise encoding/json drops the error and takes "Status" (or a
// later duplicate) for status, and a contradictory reply is counted as merged
// with nothing uploaded.

// withRaw appends raw members to the fake site's real start reply.
func withRaw(extra string) func(string, []byte) []byte {
	return func(_ string, site []byte) []byte {
		site = bytes.TrimSpace(site)
		return append(append([]byte{}, site[:len(site)-1]...), ","+extra+"}"...)
	}
}

func fixedReply(body func(hash string) string) func(string, []byte) []byte {
	return func(hash string, _ []byte) []byte { return []byte(body(hash)) }
}

func TestStartReplyContradictionKeepsStartUnacked(t *testing.T) {
	cases := map[string]func(string, []byte) []byte{
		// The reviewer's two replies.
		"complete with an error": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"complete","error":"upload_conflict"}`
		}),
		"pending with a Status complete twin": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"pending","Status":"complete"}`
		}),
		// The same contradictions beside the site's real pending reply.
		"real pending with an error":      withRaw(`"error":"upload_conflict"`),
		"real pending with a Status twin": withRaw(`"Status":"complete"`),
	}
	for name, reply := range cases {
		t.Run(name, func(t *testing.T) {
			x, c := newBadStartSite(t, reply)
			hash, night := x.f.expected, x.f.night
			s, err := Run(context.Background(), c, io.Discard)
			if starts, finishes, puts := x.counts(); err != ErrProtocol || s.Merged != 0 || starts != 1 || finishes != 0 || puts != 0 {
				t.Fatalf("run 1: a contradictory start reply is site_protocol_invalid, nothing uploaded: %+v err=%v starts=%d finish=%d puts=%d", s, err, starts, finishes, puts)
			}
			requireUnacked(t, "run 1", c, hash)

			expireBackoff(t, c, night)
			s, err = Run(context.Background(), c, io.Discard)
			starts, finishes, puts := x.counts()
			if s.Merged != 0 {
				t.Fatalf("run 2: the old row's finish complete was counted as this publication: %+v err=%v", s, err)
			}
			if err != ErrProtocol || finishes != 1 || starts != 2 || puts != 0 {
				t.Fatalf("run 2: reconciliation must rebuild the night and re-start it: %+v err=%v starts=%d finish=%d puts=%d", s, err, starts, finishes, puts)
			}
			requireUnacked(t, "run 2", c, hash)
		})
	}
}

// TestStartReplyStrictDecode reads each start reply through a real run (the
// real publication builder, the fake site's real descriptors) and checks the
// outcome on disk.
func TestStartReplyStrictDecode(t *testing.T) {
	refused := map[string]func(string, []byte) []byte{
		"error beside complete": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"complete","error":"upload_conflict"}`
		}),
		"null error beside complete": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"complete","error":null}`
		}),
		"Error twin beside complete": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"complete","Error":"upload_conflict"}`
		}),
		"error beside real pending": withRaw(`"error":"upload_conflict"`),
		"Status twin beside pending": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"pending","Status":"complete"}`
		}),
		"duplicate status": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"pending","status":"complete"}`
		}),
		"duplicate rawHash": fixedReply(func(h string) string {
			return `{"rawHash":"` + digest([]byte("other")) + `","rawHash":"` + h + `","status":"complete"}`
		}),
		"RawHash twin beside complete": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"complete","RawHash":"` + h + `"}`
		}),
		"only a folded RAWHASH": fixedReply(func(h string) string {
			return `{"RAWHASH":"` + h + `","status":"complete"}`
		}),
		"NightUpload twin beside real pending": withRaw(`"NightUpload":null`),
		"Uploads twin beside real pending":     withRaw(`"Uploads":[]`),
		"trailing data after real pending": func(_ string, site []byte) []byte {
			return append(bytes.TrimSpace(site), " {}"...)
		},
	}
	for name, reply := range refused {
		t.Run("refused/"+name, func(t *testing.T) {
			x, c := newBadStartSite(t, reply)
			s, err := Run(context.Background(), c, io.Discard)
			if starts, finishes, puts := x.counts(); err != ErrProtocol || s.Merged != 0 || starts != 1 || finishes != 0 || puts != 0 {
				t.Fatalf("start reply must be site_protocol_invalid before any upload: %+v err=%v starts=%d finish=%d puts=%d", s, err, starts, finishes, puts)
			}
			requireUnacked(t, "run 1", c, x.f.expected)
		})
	}
	accepted := map[string]func(string, []byte) []byte{
		"real pending": func(_ string, site []byte) []byte { return site },
		"complete": fixedReply(func(h string) string {
			return `{"rawHash":"` + h + `","status":"complete"}`
		}),
		"real pending with an unknown key": withRaw(`"expiresIn":600`),
	}
	for name, reply := range accepted {
		t.Run("accepted/"+name, func(t *testing.T) {
			x, c := newBadStartSite(t, reply)
			s, err := Run(context.Background(), c, io.Discard)
			if err != nil || s.Merged != 1 {
				t.Fatalf("a contract start reply is accepted: %+v err=%v", s, err)
			}
			if starts, _, _ := x.counts(); starts != 1 {
				t.Fatalf("starts=%d", starts)
			}
			if entry := journalEntry(t, c, x.f.expected); entry != nil {
				t.Fatalf("a merged entry leaves the journal: %s", pendingOnDisk(t, c))
			}
		})
	}
}
