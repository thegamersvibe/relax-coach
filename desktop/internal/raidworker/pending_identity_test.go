package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// builtInConfig is configIdentity on a site without score_config.
const builtInConfig = "rules=built_in;baseline=rules_dir"

// rulesAt is the frozen fixture rules document saved again at revision n.
func rulesAt(t *testing.T, n int64) *siteDoc {
	t.Helper()
	body := bytes.Replace(fixtureBytes(t, "rules-body.json"), []byte(`"revision": 7,`), []byte(`"revision": `+itoa(n)+`,`), 1)
	if n != 7 && bytes.Equal(body, fixtureBytes(t, "rules-body.json")) {
		t.Fatal("fixture revision not found")
	}
	return &siteDoc{n, body}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// A publication journaled under one score config and resumed under another
// (officers saved rules N+1, withdrew them, or the entry predates the field)
// is not rebuilt against the old reservation: its pending merged row keeps
// the old config's pack, so the new start would answer upload_conflict on
// every run (the D1 class, مانع's A2 review). The same build resumes it.
func TestResumeUnderNewScoreConfigIsNotStuck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		next    func(t *testing.T, sc *fakeScoreConfig)
		strip   bool // the entry was journaled before the config field existed
		restart bool
		bytes   bool // the new config changes this night's pack
	}{
		{"rules_revision_n_plus_1", func(t *testing.T, sc *fakeScoreConfig) { sc.rules = rulesAt(t, 8) }, false, true, true},
		{"rules_withdrawn", func(t *testing.T, sc *fakeScoreConfig) { sc.rules = nil }, false, true, true},
		// The synthetic night has no baseline-scored role: same bytes, but a
		// different identity is still restarted (the worker cannot know).
		{"baseline_withdrawn", func(t *testing.T, sc *fakeScoreConfig) { sc.baseline = nil }, false, true, false},
		{"entry_without_config", func(*testing.T, *fakeScoreConfig) {}, true, true, false},
		{"site_without_restart", func(t *testing.T, sc *fakeScoreConfig) { sc.rules = rulesAt(t, 8) }, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := fixtureConfig(t)
			f, c := identitySite(t, sc)
			f.score = &fakeScore{calls: map[string]int{}, restartSupported: tc.restart}
			// Run 1 (rules revision 7): the start reaches the site, its reply
			// is lost. The site keeps a pending merged row with this pack.
			f.failAt = "start"
			if _, e := Run(context.Background(), c, io.Discard); e == nil {
				t.Fatal("run 1 did not stop at start")
			}
			entries := readJournal(t, c)
			if len(entries) != 1 || f.packJSON == nil {
				t.Fatalf("run 1 journal %v pack=%d", entries, len(f.packJSON))
			}
			for h, p := range entries {
				if p.Engine != Version {
					t.Fatalf("entry engine %+v", p)
				}
				if p.Config == "" {
					t.Errorf("entry has no config identity: %+v", p)
				}
				if tc.strip {
					p.Config = ""
					entries[h] = p
					b, _ := json.Marshal(entries)
					if e := os.WriteFile(filepath.Join(c.StateDir, "pending.json"), b, 0600); e != nil {
						t.Fatal(e)
					}
				}
			}
			old := append([]byte{}, f.packJSON...)
			f.reservedPack = old
			tc.next(t, sc)
			if !tc.restart {
				f.ready = false // the night's next merge is waiting's, not resume's
			}
			s, e := Run(context.Background(), c, io.Discard)
			left := readJournal(t, c)
			if tc.restart {
				if e != nil || f.restarts != 1 || s.Restarted != 1 || s.Merged != 1 || f.finishes != 1 || len(left) != 0 {
					t.Fatalf("stuck: %v restarts=%d merged=%d finishes=%d pending=%v", e, f.restarts, s.Merged, f.finishes, left)
				}
				// The new config really changed the publication's pack: the
				// old reservation would have refused it.
				if tc.bytes && bytes.Equal(old, f.packJSON) {
					t.Fatal("the new config did not change the pack; the case proves nothing")
				}
				return
			}
			if len(left) != 0 || len(s.Retired) != 1 || s.Retired[0].Reason != "publication_stale" || f.restarts != 0 {
				t.Fatalf("stale entry kept: %v pending=%v %+v", e, left, s.Retired)
			}
		})
	}
	// Same build, same config: resumed in place, no restart.
	f, c := identitySite(t, fixtureConfig(t))
	f.score = &fakeScore{calls: map[string]int{}, restartSupported: true}
	f.failAt = "start"
	_, _ = Run(context.Background(), c, io.Discard)
	f.reservedPack = append([]byte{}, f.packJSON...)
	if s, e := Run(context.Background(), c, io.Discard); e != nil || f.restarts != 0 || s.Merged != 1 {
		t.Fatalf("same config: %v restarts=%d %+v", e, f.restarts, s)
	}
}

// identitySite is a two-source night whose composition is a new raw (not
// one of its sources), served with the site's score_config documents.
func identitySite(t *testing.T, sc *fakeScoreConfig) (*fakeSite, Config) {
	t.Helper()
	// Both sources run past the night (withNextSession), so the composed,
	// trimmed night is a new raw: a start allocates a new pending merged row.
	f := newFakeSite(t, withNextSession(t, syntheticLog(t, true, false)), withNextSession(t, syntheticLog(t, false, false)))
	f.scoreConfig = sc
	return f, pipelineMergeConfig(t, f)
}

func readJournal(t *testing.T, c Config) map[string]publication {
	t.Helper()
	b, e := os.ReadFile(filepath.Join(c.StateDir, "pending.json"))
	out := map[string]publication{}
	if e != nil || json.Unmarshal(b, &out) != nil {
		t.Fatalf("journal: %s %v", b, e)
	}
	return out
}

// A score_config cache that cannot be written still scores the run (A2) and
// still journals the identity of the documents applied: revision/version and
// the sha256 of the fetched bytes, never whatever the cache file holds.
func TestConfigIdentityFromAppliedDocumentsNotCache(t *testing.T) {
	for name, block := range map[string]func(t *testing.T, dir string){
		"rules_file_blocked": func(t *testing.T, dir string) {
			if err := os.MkdirAll(filepath.Join(dir, rulesCacheName, "x"), 0700); err != nil {
				t.Fatal(err)
			}
		},
		"cache_dir_blocked": func(t *testing.T, dir string) {
			if err := os.WriteFile(dir, []byte("x"), 0600); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			sc := fixtureConfig(t)
			f, c := identitySite(t, sc)
			if err := os.MkdirAll(c.StateDir, 0700); err != nil {
				t.Fatal(err)
			}
			block(t, filepath.Join(c.StateDir, scoreConfigDir))
			want := "rules=hosted:7@" + sum(sc.rules.body) + ";baseline=hosted:2026-01-02.1@" + sum(sc.baseline.body)
			// The start reaches the site and its reply is lost: the entry stays.
			f.failAt = "start"
			if _, e := Run(context.Background(), c, io.Discard); e == ErrLocal {
				t.Fatal("a cache write failure stopped the run")
			}
			entries := readJournal(t, c)
			if len(entries) != 1 || f.packJSON == nil {
				t.Fatalf("not scored: journal=%v pack=%d", entries, len(f.packJSON))
			}
			for _, p := range entries {
				if p.Config != want {
					t.Fatalf("identity %q, want %q", p.Config, want)
				}
			}
			// The next run resumes it in place (same identity): no restart.
			f.score = &fakeScore{calls: map[string]int{}, restartSupported: true}
			f.reservedPack = append([]byte{}, f.packJSON...)
			if s, e := Run(context.Background(), c, io.Discard); e != nil || f.restarts != 0 || s.Merged != 1 {
				t.Fatalf("resume: %v restarts=%d %+v", e, f.restarts, s)
			}
		})
	}
}
