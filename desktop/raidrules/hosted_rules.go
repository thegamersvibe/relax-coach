package raidrules

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The officers' raid rules, as last downloaded and accepted, live in the app's
// private data folder beside the hosted baseline cache. hostedRulesName is the
// file every release reads: the document without the officers' avoidable
// section (every other byte kept), so an older app (rollback, offline start)
// still loads the same revision instead of refusing $.avoidable. This app
// reads the document as downloaded from a file named by its sha256
// (hostedRulesDocPrefix + hex + ".json") and trusts the pair only as the
// commit manifest (hostedRulesCommitName) records it: the document's sha256
// and the legacy file's. The manifest is replaced last, so a store that fails
// at any step leaves the last committed rules scoring (see StoreHostedRules).
const (
	hostedRulesName       = "raid-prep-rules.json"
	hostedRulesCommitName = "raid-prep-rules-commit-1.json"
	hostedRulesDocPrefix  = "raid-prep-rules-sha256-"
)

// rulesCommit is the commit manifest. Document and Legacy are the sha256 (hex)
// of the committed document and of the legacy file (the document without the
// section); Document "" is no committed rules. Next is the legacy file a store
// in progress writes: until the store commits, the legacy file may already be
// Next while Document and Legacy still score.
type rulesCommit struct {
	Schema   int    `json:"schema"`
	Document string `json:"document"`
	Legacy   string `json:"legacy"`
	Next     string `json:"next,omitempty"`
}

const rulesCommitMaxBytes = 1024

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// validHex: a sha256 in lower-case hex ("" allowed when empty is).
func validHex(h string, empty bool) bool {
	if h == "" {
		return empty
	}
	if len(h) != 64 {
		return false
	}
	for _, r := range h {
		if !('0' <= r && r <= '9' || 'a' <= r && r <= 'f') {
			return false
		}
	}
	return true
}

func docPath(dir, h string) string { return filepath.Join(dir, hostedRulesDocPrefix+h+".json") }

// readCommit reads dir's commit manifest: exists is false when there is none;
// ok is false when it is there but not a valid manifest.
func readCommit(dir string) (m rulesCommit, exists, ok bool) {
	path := filepath.Join(dir, hostedRulesCommitName)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return m, false, false
	}
	b, read := readRegular(path, rulesCommitMaxBytes)
	if !read {
		return m, true, false
	}
	if !singleObject(b) {
		return rulesCommit{}, true, false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if dec.Decode(&m) != nil || m.Schema != 1 || !validHex(m.Document, true) || !validHex(m.Legacy, m.Document == "") || !validHex(m.Next, true) {
		return rulesCommit{}, true, false
	}
	return m, true, true
}

// singleObject reports whether b is one JSON object, each member name once
// (compared as encoding/json matches them, case-insensitively), and nothing
// but white space after it.
func singleObject(b []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(b))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		key, isKey := tok.(string)
		if err != nil || !isKey || seen[strings.ToLower(key)] {
			return false
		}
		seen[strings.ToLower(key)] = true
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			return false
		}
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

// stripAvoidable returns raw without its top-level "avoidable" member, every
// other byte kept, and whether it had one: for the site's fixtures exactly the
// copy the site serves a reader below the floor.
func stripAvoidable(raw []byte) ([]byte, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return raw, false
	}
	prev, first := dec.InputOffset(), true
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return raw, false
		}
		var v json.RawMessage
		if err = dec.Decode(&v); err != nil {
			return raw, false
		}
		end := dec.InputOffset()
		if key, _ := tok.(string); key == "avoidable" {
			if first { // drop the comma that follows it instead
				for end < int64(len(raw)) && strings.IndexByte(" \t\r\n", raw[end]) >= 0 {
					end++
				}
				if end < int64(len(raw)) && raw[end] == ',' {
					end++
				}
			}
			return append(append([]byte(nil), raw[:prev]...), raw[end:]...), true
		}
		prev, first = end, false
	}
	return raw, false
}

// committedRules reads the cache at legacyPath (with the manifest and the stored
// document beside it). doc is the document to score and tag, legacy the same
// revision without the section to fall back to when doc is refused (doc nil:
// the stored document is damaged, so only the legacy file scores, untagged).
// With no manifest the legacy file alone is the cache (an app before the
// manifest wrote it). With one, only what it commits is read: the legacy file
// must be the committed one or the one a store in progress writes (any other,
// e.g. a newer revision an older app stored after a rollback, or none, is no
// cache: broken), and the document must have the committed sha256 and, without
// its section, the committed legacy sha256; a damaged document falls back to
// the legacy file only when that is the committed one.
func committedRules(legacyPath string) (doc, legacy []byte, ok, broken bool) {
	dir := filepath.Dir(legacyPath)
	legacy, legacyOK := readRegular(legacyPath, cfg.HostedRulesMaxBytes())
	m, exists, valid := readCommit(dir)
	if !exists {
		return legacy, legacy, legacyOK, false
	}
	if !valid || m.Document == "" || !legacyOK {
		return nil, nil, false, true
	}
	lh := sha256Hex(legacy)
	if lh != m.Legacy && lh != m.Next {
		return nil, nil, false, true
	}
	if d, read := readRegular(docPath(dir, m.Document), cfg.HostedRulesMaxBytes()); read && sha256Hex(d) == m.Document {
		if stripped, _ := stripAvoidable(d); sha256Hex(stripped) == m.Legacy {
			return d, stripped, true, false
		}
	}
	if lh == m.Legacy {
		return nil, legacy, true, false
	}
	return nil, nil, false, true
}

// ErrHostedRulesRefused: a document this app's own loader does not accept
// with the built-in files. The cache is left exactly as it was.
var ErrHostedRulesRefused = cfg.ErrHostedRulesRefused

// HostedRulesDir is %AppData%\ForeverCoach\raid-rules (os.UserConfigDir elsewhere).
func HostedRulesDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "ForeverCoach", "raid-rules"), nil
}

// checkRules judges a document by the real loader: the embedded rules with
// the document laid over them (cfg.LoadHostedFS), not by a second reader.
func checkRules(raw []byte) (*cfg.Config, error) {
	root, err := fs.Sub(embedded, "raid_rules")
	if err != nil {
		return nil, err
	}
	return cfg.LoadHostedFS(root, raw)
}

// HostedRulesETag is the quoted sha256 of the cache, sent as If-None-Match.
// A cache this app no longer accepts, one the site withdrew, one whose
// withdrawal could not be recorded, or one whose stored document is damaged
// gets no tag, so the site sends the bytes.
func HostedRulesETag(dir string) string {
	if rulesWithdrawn(dir) || !canMarkWithdrawn(dir) {
		return ""
	}
	doc, _, ok, _ := committedRules(filepath.Join(dir, hostedRulesName))
	if !ok || doc == nil {
		return ""
	}
	if _, err := checkRules(doc); err != nil {
		return ""
	}
	return quotedHash(doc)
}

// HostedRulesInUse reports whether the cache in dir scores (as loadWithRules
// lays it over the built-in files): it is not withdrawn, a withdrawal could be
// recorded, and the committed copy is one the loader accepts.
func HostedRulesInUse(dir string) bool {
	if rulesWithdrawn(dir) || !canMarkWithdrawn(dir) {
		return false
	}
	doc, legacy, ok, _ := committedRules(filepath.Join(dir, hostedRulesName))
	if !ok {
		return false
	}
	if doc != nil {
		if _, err := checkRules(doc); err == nil {
			return true
		}
	}
	_, err := checkRules(legacy)
	return err == nil
}

// StoreHostedRules keeps raw as the cache only if the loader accepts it. It
// returns the document's revision. The manifest commits the cache: the
// document is first kept under its sha256 name (nothing reads it yet); the
// manifest then records the legacy file this store writes as Next, beside the
// copy that scores now (an older cache with no manifest is first kept as such
// a document); the legacy file is replaced; and the manifest naming the new
// document and legacy file is renamed into place last. Each rename is tried 5
// times about 100 ms apart. A store that fails at any step leaves the last
// committed rules scoring, with their revision and tag; the next download
// stores again. After the commit, other stored documents are removed.
func StoreHostedRules(dir string, raw []byte) (int64, error) {
	c, err := checkRules(raw)
	legacy, has := stripAvoidable(raw)
	if err == nil && has {
		_, err = checkRules(legacy)
	}
	if err != nil {
		if errors.Is(err, ErrHostedRulesRefused) {
			return 0, err
		}
		return 0, fmt.Errorf("%w: %w", ErrHostedRulesRefused, err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return 0, err
	}
	if err = plainFolder(dir); err != nil {
		return 0, err
	}
	for _, name := range []string{hostedRulesName, hostedRulesCommitName} {
		if st, err := os.Lstat(filepath.Join(dir, name)); err == nil && !st.Mode().IsRegular() {
			return 0, errors.New("hosted cache " + name + " is not a regular file")
		}
	}
	now, committedLegacy, err := currentCommit(dir)
	if err != nil {
		return 0, err
	}
	// A store that failed after replacing the legacy file left it as that
	// store's Next. Put the committed legacy file back before this store
	// records its own Next, so the files on disk always match the commit
	// record and the committed rules keep scoring whatever this store does.
	if now.Document != "" {
		if err = restoreLegacy(dir, committedLegacy); err != nil {
			return 0, err // the last committed rules keep scoring
		}
	}
	// Documents of earlier failed saves are not committed: only the
	// manifest's document is ever read.
	removeOtherDocuments(dir, now.Document)
	if err = keepDocument(dir, raw); err != nil {
		return 0, err
	}
	now.Next = sha256Hex(legacy)
	if err = writeCommit(dir, now); err != nil {
		return 0, err
	}
	legacyTemp, err := stageCache(dir, legacy)
	if err != nil {
		return 0, err
	}
	defer os.Remove(legacyTemp)
	if err = renameRetried(legacyTemp, filepath.Join(dir, hostedRulesName)); err != nil {
		return 0, err // the last committed rules keep scoring
	}
	if err = writeCommit(dir, rulesCommit{Schema: 1, Document: sha256Hex(raw), Legacy: sha256Hex(legacy)}); err != nil {
		return 0, err // the last committed rules keep scoring
	}
	removeOtherDocuments(dir, sha256Hex(raw))
	if err = clearWithdrawn(dir); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrWithdrawalNotLifted, err)
	}
	return c.RulesSource().Revision, nil
}

// currentCommit is the manifest of the copy that scores now (Document ""
// when none does), its document kept under its sha256 name: the committed
// document, or (an older cache with no manifest) the legacy file itself; with
// a damaged document the manifest as it is, so the fallback stays untagged.
// It also returns the committed legacy bytes.
func currentCommit(dir string) (rulesCommit, []byte, error) {
	doc, legacy, ok, _ := committedRules(filepath.Join(dir, hostedRulesName))
	if !ok {
		return rulesCommit{Schema: 1}, nil, nil
	}
	if m, exists, _ := readCommit(dir); doc == nil && exists {
		// a damaged document: the legacy fallback stays untagged (the
		// manifest keeps naming the damaged one) until a save succeeds
		return rulesCommit{Schema: 1, Document: m.Document, Legacy: m.Legacy}, legacy, nil
	}
	if doc == nil {
		doc = legacy
	}
	if err := keepDocument(dir, doc); err != nil {
		return rulesCommit{}, nil, err
	}
	return rulesCommit{Schema: 1, Document: sha256Hex(doc), Legacy: sha256Hex(legacy)}, legacy, nil
}

// restoreLegacy makes the legacy file hold legacy (the committed copy),
// unless it already does.
func restoreLegacy(dir string, legacy []byte) error {
	path := filepath.Join(dir, hostedRulesName)
	if b, ok := readRegular(path, cfg.HostedRulesMaxBytes()); ok && bytes.Equal(b, legacy) {
		return nil
	}
	restored, err := stageCache(dir, legacy)
	if err != nil {
		return err
	}
	defer os.Remove(restored)
	return renameRetried(restored, path)
}

// keepDocument stores b under its sha256 name, unless that file already holds it.
func keepDocument(dir string, b []byte) error {
	path := docPath(dir, sha256Hex(b))
	if st, err := os.Lstat(path); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("hosted cache " + filepath.Base(path) + " is not a regular file")
		}
		if got, ok := readRegular(path, cfg.HostedRulesMaxBytes()); ok && bytes.Equal(got, b) {
			return nil
		}
	}
	temp, err := stageCache(dir, b)
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	return renameRetried(temp, path)
}

// writeCommit replaces the manifest with m (a synced temp file renamed into place).
func writeCommit(dir string, m rulesCommit) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	temp, err := stageCache(dir, append(b, '\n'))
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	return renameRetried(temp, filepath.Join(dir, hostedRulesCommitName))
}

// removeOtherDocuments removes the stored documents other than keep's (best
// effort: one left behind is never read).
func removeOtherDocuments(dir, keep string) {
	es, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range es {
		n := e.Name()
		h, isDoc := strings.CutPrefix(n, hostedRulesDocPrefix)
		h, isJSON := strings.CutSuffix(h, ".json")
		if isDoc && isJSON && validHex(h, false) && h != keep { // only the names this cache writes
			_ = removeRegular(dir, n)
		}
	}
}

// renameRetryDelay is the wait between tries of a cache rename.
var renameRetryDelay = 100 * time.Millisecond

// ErrWithdrawalNotLifted: a new document was stored, but the site's earlier
// withdrawal could not be lifted, so the cache stays withdrawn.
var ErrWithdrawalNotLifted = errors.New("hosted raid rules: the withdrawal could not be lifted")

// withdrawnDirs holds, for this process, the cache folders whose rules the
// site withdrew while the cache could not be removed (filepath.Clean(dir)).
var withdrawnDirs sync.Map

// withdrawnMark is the on-disk form of that mark: "<folder>.withdrawn" in the
// app data folder beside the cache folder, so it survives a later start in
// which the site cannot be reached.
func withdrawnMark(dir string) string {
	return filepath.Join(filepath.Dir(dir), filepath.Base(dir)+".withdrawn")
}

// rulesWithdrawn: the site said it has no saved rules and the cache in dir
// could not be removed. Such a cache never scores and gets no tag.
func rulesWithdrawn(dir string) bool {
	if _, ok := withdrawnDirs.Load(filepath.Clean(dir)); ok {
		return true
	}
	_, err := os.Lstat(withdrawnMark(dir))
	return err == nil
}

// canMarkWithdrawn: the app data folder beside dir is a plain folder and takes
// a new file now, so a withdrawal could be recorded there. When it cannot, an
// earlier run may
// have been told "no rules" and left no trace, so the cache is not trusted:
// it never scores and gets no tag.
func canMarkWithdrawn(dir string) bool {
	if plainFolder(filepath.Dir(dir)) != nil {
		return false
	}
	f, err := os.CreateTemp(filepath.Dir(dir), ".withdrawn-*")
	if err != nil {
		return false
	}
	name := f.Name()
	if err = f.Close(); err != nil {
		_ = os.Remove(name)
		return false
	}
	return os.Remove(name) == nil
}

// clearWithdrawn lifts the mark once a new document is stored in dir.
func clearWithdrawn(dir string) error {
	withdrawnDirs.Delete(filepath.Clean(dir))
	if _, err := os.Lstat(withdrawnMark(dir)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := plainFolder(filepath.Dir(dir)); err != nil {
		return err
	}
	if err := os.Remove(withdrawnMark(dir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// markWithdrawn saves the withdrawal: the mark is created at its final name
// first, so from that moment any file there (even an empty or partly written
// one) means withdrawn; its text is written afterwards. An existing entry at
// that name is already a mark.
func markWithdrawn(dir string) error {
	if err := plainFolder(filepath.Dir(dir)); err != nil {
		return err
	}
	f, err := os.OpenFile(withdrawnMark(dir), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	err = writeSnapshot(f, []byte("no_rules\n"))
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// ClearHostedRules withdraws the cache: the site has no saved rules. A
// missing cache is not an error. When the cache cannot be removed (a locked
// file, a read-only folder, anything there that is not a regular file) it is
// marked withdrawn, for this process and on disk, so it never scores again
// until a new document is stored; the removal error is still returned. When
// the mark cannot be saved either, a later start refuses the cache for as
// long as the app data folder takes no file (canMarkWithdrawn).
func ClearHostedRules(dir string) error {
	err := removeHostedRules(dir)
	if err == nil {
		return nil
	}
	withdrawnDirs.Store(filepath.Clean(dir), true)
	if markErr := markWithdrawn(dir); markErr != nil {
		return errors.Join(err, markErr)
	}
	return err
}

// stageCache writes raw to a complete, synced 0600 temp file in dir and
// returns its name; the caller renames it into place or removes it.
func stageCache(dir string, raw []byte) (string, error) {
	f, err := os.CreateTemp(dir, ".rules-*")
	if err != nil {
		return "", err
	}
	if err = f.Chmod(0600); err == nil {
		err = writeSnapshot(f, raw)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// renameRetried renames from onto to, trying 5 times about 100 ms apart: on
// Windows a reader (an antivirus scan, the indexer) holding the target open
// makes a replace fail for a moment.
func renameRetried(from, to string) error {
	var err error
	for i := range 5 {
		if i > 0 {
			time.Sleep(renameRetryDelay)
		}
		if err = renameFile(from, to); err == nil {
			return nil
		}
	}
	return err
}

// removeHostedRules removes the cache: the legacy file first (then the
// manifest trusts nothing), the manifest, and the stored documents; anything
// there that is not a regular file is left.
func removeHostedRules(dir string) error {
	if err := removeRegular(dir, hostedRulesName); err != nil {
		return err
	}
	if err := removeRegular(dir, hostedRulesCommitName); err != nil {
		return err
	}
	removeOtherDocuments(dir, "")
	return nil
}

// removeRegular removes dir/name; a missing file is not an error, and
// anything there that is not a regular file is left.
func removeRegular(dir, name string) error {
	path := filepath.Join(dir, name)
	st, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("hosted raid rules cache is not a regular file")
	}
	if err := plainFolder(dir); err != nil {
		return err
	}
	return removeFile(path)
}

// hostedRulesPath is the cache file the config load lays over the built-in files.
func hostedRulesPath() (string, error) {
	dir, err := HostedRulesDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, hostedRulesName), nil
}

// loadWithRules loads root with the cached officers' rules laid over it when
// the cache is a regular file the loader accepts, the site has not withdrawn
// it and a withdrawal could be recorded; otherwise (no cache, a path error,
// a refusal, a withdrawn cache, an app data folder that takes no file) it
// loads root alone. It never fails because of the cache.
func loadWithRules(root fs.FS, path func() (string, error)) (*cfg.Config, error) {
	if path != nil {
		if name, err := path(); err == nil {
			doc, legacy, ok, broken := committedRules(name)
			if rulesWithdrawn(filepath.Dir(name)) {
				log.Print("hosted raid rules: the site has no saved rules; scoring with the built-in rules")
			} else if broken {
				log.Print("hosted raid rules: the cached files are not the committed revision, so the cached copy is not used until the next download; scoring with the built-in rules")
			} else if ok {
				if !canMarkWithdrawn(filepath.Dir(name)) {
					log.Print("hosted raid rules: the app data folder cannot be written, so the cached copy is not trusted; scoring with the built-in rules")
				} else {
					var c *cfg.Config
					var err error = errors.New("the stored document is damaged")
					if doc != nil {
						c, err = cfg.LoadHostedFS(root, doc)
					}
					if err != nil && !bytes.Equal(doc, legacy) {
						log.Print("hosted raid rules: the cached officer avoidable copy is not used; scoring with the same revision without it")
						c, err = cfg.LoadHostedFS(root, legacy)
					}
					if err == nil {
						logAvoidableDropped(c)
						return c, nil
					}
					log.Print("hosted raid rules: the cached copy is not used; scoring with the built-in rules")
				}
			}
		}
	}
	return cfg.LoadFS(root)
}

// logText is s for a log line: control characters, quotes, backslashes and
// invalid UTF-8 escaped (strconv.Quote without its quotes), so a key from the
// document can never start a second line; paths are already clipped by the
// loader (cfg clipHostedPath).
func logText(s string) string {
	q := strconv.Quote(s)
	return q[1 : len(q)-1]
}

// logAvoidableDropped says how many officer avoidable entries of the cached
// document are not applied, and why (the rest of the rules score). The count
// is of entries (cfg.Config.HostedAvoidableDroppedEntries: one entry with two
// problems counts 1, a section dropped whole counts each entry); the reasons
// are the first refusals of the record.
func logAvoidableDropped(c *cfg.Config) {
	if h := c.HostedHealerDropped(); len(h) > 0 {
		log.Printf("hosted raid rules revision %d: %d officer healer setting(s) not applied (first: %s at %s)", c.RulesSource().Revision, len(h), h[0].Reason, logText(h[0].Path))
	}
	if h := c.HostedNightDropped(); len(h) > 0 {
		log.Printf("hosted raid rules revision %d: %d officer night setting(s) not applied (first: %s at %s)", c.RulesSource().Revision, len(h), h[0].Reason, logText(h[0].Path))
	}
	dropped, entries := c.HostedAvoidableDropped(), c.HostedAvoidableDroppedEntries()
	if len(dropped) == 0 {
		return
	}
	noun := "entries"
	if entries == 1 {
		noun = "entry"
	}
	parts := make([]string, 0, 4)
	for i, r := range dropped {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(dropped)-i))
			break
		}
		parts = append(parts, r.Reason+" at "+logText(r.Path))
	}
	log.Printf("hosted raid rules revision %d: %d officer avoidable %s not applied (%s)", c.RulesSource().Revision, entries, noun, strings.Join(parts, "; "))
}
