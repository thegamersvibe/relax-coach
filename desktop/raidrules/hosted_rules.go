package raidrules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
// file every release reads; a document with the officers' avoidable section
// is kept whole in hostedRulesExtendedName and, without the section, under
// hostedRulesName, so an older app (rollback, offline start) still loads the
// same revision instead of refusing $.avoidable.
const (
	hostedRulesName         = "raid-prep-rules.json"
	hostedRulesExtendedName = "raid-prep-rules-avoidable-1.json"
)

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

// cachedPair reads the cache at legacyPath (with the extended file beside it)
// as one revision. With no extended file
// it is the legacy file alone (ext nil). With one, the two files must be the
// pair one store wrote: the legacy file is exactly the extended copy without
// the section, so both carry the same revision. Anything else (a store that
// failed between its renames, an older app that stored a newer revision under
// the legacy name only, an extended entry that is not a readable regular
// file) is no cache at all: broken is true and neither file is read, so a
// revision label never scores without its officers' choices.
func cachedPair(legacyPath string) (ext, legacy []byte, ok, broken bool) {
	extPath := filepath.Join(filepath.Dir(legacyPath), hostedRulesExtendedName)
	legacy, ok = readRegular(legacyPath, cfg.HostedRulesMaxBytes())
	if _, err := os.Lstat(extPath); errors.Is(err, fs.ErrNotExist) {
		return nil, legacy, ok, false
	}
	ext, extOK := readRegular(extPath, cfg.HostedRulesMaxBytes())
	if stripped, _ := stripAvoidable(ext); !extOK || !ok || !bytes.Equal(stripped, legacy) {
		return nil, nil, false, true
	}
	return ext, legacy, true, false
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
// A cache this app no longer accepts, one the site withdrew, or one whose
// withdrawal could not be recorded gets no tag, so the site sends the bytes.
func HostedRulesETag(dir string) string {
	if rulesWithdrawn(dir) || !canMarkWithdrawn(dir) {
		return ""
	}
	ext, b, ok, _ := cachedPair(filepath.Join(dir, hostedRulesName))
	if ext != nil {
		b = ext // the document as downloaded; a refused copy gets no tag
	}
	if !ok {
		return ""
	}
	if _, err := checkRules(b); err != nil {
		return ""
	}
	return quotedHash(b)
}

// StoreHostedRules keeps raw as the cache only if the loader accepts it. It
// returns the document's revision. The cache changes all or nothing (see
// cachedPair): both files are first written as complete, synced temp files;
// then the extended file is replaced (the whole document, or when it has no
// section and an extended file exists, the same bytes as the legacy file),
// and the legacy file, which carries the revision every release reads, is
// renamed last. A failed first rename leaves the cache as it was (a plain
// error: the cached copy is kept); a failed last rename leaves two files of
// different revisions, which are never read (ErrHostedRulesNotKept). A
// document without the section then removes the extended copy; when that
// remove fails, the copy is the legacy file's twin and harmless.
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
	for _, name := range []string{hostedRulesExtendedName, hostedRulesName} {
		if st, err := os.Lstat(filepath.Join(dir, name)); err == nil && !st.Mode().IsRegular() {
			return 0, errors.New("hosted cache " + name + " is not a regular file")
		}
	}
	_, extErr := os.Lstat(filepath.Join(dir, hostedRulesExtendedName))
	extThere := extErr == nil
	var extTemp string
	if has || extThere {
		if extTemp, err = stageCache(dir, raw); err != nil {
			return 0, err
		}
		defer os.Remove(extTemp)
	}
	legacyTemp, err := stageCache(dir, legacy)
	if err != nil {
		return 0, err
	}
	defer os.Remove(legacyTemp)
	if extTemp != "" {
		if err = renameRetried(extTemp, filepath.Join(dir, hostedRulesExtendedName)); err != nil {
			return 0, err // nothing replaced: the cached copy is kept
		}
	}
	if err = renameRetried(legacyTemp, filepath.Join(dir, hostedRulesName)); err != nil {
		if extTemp == "" {
			return 0, err
		}
		return 0, fmt.Errorf("%w: %w", ErrHostedRulesNotKept, err)
	}
	if !has && extThere {
		_ = removeRegular(dir, hostedRulesExtendedName) // a twin of the legacy file if left
	}
	if err = clearWithdrawn(dir); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrWithdrawalNotLifted, err)
	}
	return c.RulesSource().Revision, nil
}

// ErrHostedRulesNotKept: a store failed after it had replaced part of the
// cache, so the cached copy is not used until the next download.
var ErrHostedRulesNotKept = errors.New("hosted raid rules: the download could not be saved and the cached copy is not kept")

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

// removeHostedRules removes both cache files, the extended one first;
// anything there that is not a regular file is left.
func removeHostedRules(dir string) error {
	if err := removeRegular(dir, hostedRulesExtendedName); err != nil {
		return err
	}
	return removeRegular(dir, hostedRulesName)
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
			ext, legacy, ok, broken := cachedPair(name)
			if rulesWithdrawn(filepath.Dir(name)) {
				log.Print("hosted raid rules: the site has no saved rules; scoring with the built-in rules")
			} else if broken {
				log.Print("hosted raid rules: the two cached files are not one revision, so the cached copy is not used until the next download; scoring with the built-in rules")
			} else if ok {
				if !canMarkWithdrawn(filepath.Dir(name)) {
					log.Print("hosted raid rules: the app data folder cannot be written, so the cached copy is not trusted; scoring with the built-in rules")
				} else {
					var c *cfg.Config
					var err error = errors.New("no extended copy")
					if ext != nil {
						c, err = cfg.LoadHostedFS(root, ext)
					}
					if err != nil && ext != nil {
						log.Print("hosted raid rules: the cached officer avoidable copy is not used; scoring with the same revision without it")
					}
					if err != nil {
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
