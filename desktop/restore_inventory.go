package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const restoreStorage = "RelaxCoachRetired"
const restoreJournalLimit = 16 << 20

type restoreEntry struct {
	Source      string                     `json:"source"`
	Destination string                     `json:"destination"`
	Type        string                     `json:"type"`
	SHA256      string                     `json:"sha256,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}
type restoreManifest struct {
	Schema  int                        `json:"schema"`
	Entries []restoreEntry             `json:"entries"`
	Extra   map[string]json.RawMessage `json:"-"`
}
type restoreRun struct {
	game, run string
	root      *os.Root
}

func restoreLocal(s string) bool {
	if !filepath.IsLocal(filepath.FromSlash(s)) || filepath.ToSlash(filepath.Clean(filepath.FromSlash(s))) != s || strings.ContainsAny(s, "\\:\x00") {
		return false
	}
	for _, p := range strings.Split(s, "/") {
		if p == "" || strings.TrimRight(p, " .") != p {
			return false
		}
	}
	return true
}
func (q *restoreRun) validEntry(e restoreEntry) bool {
	if !restoreLocal(e.Source) || !restoreLocal(e.Destination) {
		return false
	}
	parts := strings.Split(e.Source, "/")
	mirror := e.Source
	if len(parts) >= 3 && parts[0] == "Interface" && parts[1] == "AddOns" {
		switch parts[2] {
		case "ForeverCoach", "RelaxRaid", "RelaxQuestPlanner", "Journey":
		default:
			return false
		}
		mirror = strings.Join(parts[1:], "/")
	} else {
		// Restore only the exact variable-named files the 1.9.0 mover could
		// record, not the addon filenames WoW actually writes. Never rename them.
		if (len(parts) != 5 && len(parts) != 7) || parts[0] != "WTF" || parts[1] != "Account" || parts[len(parts)-2] != "SavedVariables" || e.Type != "file" {
			return false
		}
		name := parts[len(parts)-1]
		if !strings.HasSuffix(name, ".lua") && !strings.HasSuffix(name, ".lua.bak") {
			return false
		}
		switch strings.TrimSuffix(strings.TrimSuffix(name, ".bak"), ".lua") {
		case "ForeverCoachDB", "RelaxRaidDB", "RelaxRaidCharDB", "RelaxQuestPlannerDB", "Journey_Account", "Journey_Character":
		default:
			return false
		}
	}
	if e.Destination != filepath.ToSlash(filepath.Join(q.run, filepath.FromSlash(mirror))) {
		return false
	}
	if e.Type == "dir" {
		return e.SHA256 == ""
	}
	return e.Type == "file" && len(e.SHA256) == 64 && strings.Trim(e.SHA256, "0123456789abcdef") == ""
}
func restoreTop(e restoreEntry) string {
	p := strings.Split(e.Source, "/")
	if p[0] == "Interface" {
		return strings.Join(p[:3], "/")
	}
	return e.Source
}
func (q *restoreRun) groups(m restoreManifest) ([][]restoreEntry, error) {
	if m.Schema != 1 {
		return nil, fmt.Errorf("unknown restore journal schema")
	}
	by := map[string][]restoreEntry{}
	seen := map[string]restoreEntry{}
	fold := map[string]bool{}
	for _, e := range m.Entries {
		key := strings.ToLower(e.Source)
		if !q.validEntry(e) || fold[key] {
			return nil, fmt.Errorf("unexpected entry or duplicate restore entry")
		}
		fold[key] = true
		seen[e.Source] = e
		top := restoreTop(e)
		by[top] = append(by[top], e)
	}
	var names []string
	for k := range by {
		names = append(names, k)
	}
	sort.Strings(names)
	var groups [][]restoreEntry
	for _, name := range names {
		group := by[name]
		sort.Slice(group, func(i, j int) bool { return group[i].Source < group[j].Source })
		if group[0].Source != name || (strings.HasPrefix(name, "Interface/") && group[0].Type != "dir") {
			return nil, fmt.Errorf("missing inventory root")
		}
		for _, e := range group[1:] {
			parent := filepath.ToSlash(filepath.Dir(filepath.FromSlash(e.Source)))
			if seen[parent].Type != "dir" {
				return nil, fmt.Errorf("missing inventory parent")
			}
		}
		groups = append(groups, group)
	}
	return groups, nil
}

// Validate missing paths through their nearest existing ancestor; do not create
// scaffolding while deciding whether a run is safe.
func (q *restoreRun) plain(rel string) error {
	if !restoreLocal(filepath.ToSlash(rel)) {
		return fmt.Errorf("unsafe relative path")
	}
	for {
		st, err := q.root.Lstat(rel)
		if os.IsNotExist(err) {
			rel = filepath.Dir(rel)
			if rel == "." {
				return appPlainDirectory(q.game)
			}
			continue
		}
		if err != nil {
			return err
		}
		abs := filepath.Join(q.game, rel)
		if err = appRejectReparse(abs); err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 || (!st.IsDir() && !st.Mode().IsRegular()) {
			return fmt.Errorf("linked or special restore path")
		}
		return appPlainDirectory(filepath.Dir(abs))
	}
}
func (q *restoreRun) tree(rel string) error {
	if err := q.plain(rel); err != nil {
		return err
	}
	if _, err := q.root.Lstat(rel); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return filepath.WalkDir(filepath.Join(q.game, rel), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 || (!d.IsDir() && !d.Type().IsRegular()) {
			return fmt.Errorf("linked or special restore tree")
		}
		if !d.IsDir() {
			rel, err := filepath.Rel(q.game, p)
			if err != nil {
				return err
			}
			f, err := q.root.Open(rel)
			if err != nil {
				return err
			}
			linkErr := appSingleLink(f)
			closeErr := f.Close()
			if linkErr != nil {
				return linkErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
		return appRejectReparse(p)
	})
}
func (q *restoreRun) preflight(groups [][]restoreEntry) error {
	if err := q.tree(q.run); err != nil {
		return err
	}
	for _, g := range groups {
		for _, p := range []string{g[0].Source, g[0].Destination} {
			if err := q.tree(filepath.FromSlash(p)); err != nil {
				return err
			}
		}
	}
	return nil
}
func (q *restoreRun) readJSON(name string, out any) error {
	p := filepath.Join(q.run, name)
	if err := q.plain(p); err != nil {
		return err
	}
	data, err := appReadFile(filepath.Join(q.game, p), restoreJournalLimit)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}
func (q *restoreRun) readManifest(name string) (restoreManifest, error) {
	var m restoreManifest
	err := q.readJSON(name, &m)
	if err == nil {
		_, err = q.groups(m)
	}
	return m, err
}
func (q *restoreRun) verify(g []restoreEntry, source bool) error {
	top := g[0]
	base := top.Destination
	if source {
		base = top.Source
	}
	if err := q.tree(filepath.FromSlash(base)); err != nil {
		return err
	}
	got := map[string]restoreEntry{}
	err := filepath.WalkDir(filepath.Join(q.game, filepath.FromSlash(base)), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		sub, err := filepath.Rel(filepath.Join(q.game, filepath.FromSlash(base)), p)
		if err != nil {
			return err
		}
		e := restoreEntry{Source: filepath.ToSlash(filepath.Join(top.Source, sub)), Destination: filepath.ToSlash(filepath.Join(top.Destination, sub)), Type: "dir"}
		if !d.IsDir() {
			e.Type = "file"
			rel, err := filepath.Rel(q.game, p)
			if err != nil {
				return err
			}
			f, err := q.root.Open(rel)
			if err != nil {
				return err
			}
			st, err := f.Stat()
			if err != nil {
				f.Close()
				return err
			}
			if !st.Mode().IsRegular() {
				f.Close()
				return fmt.Errorf("non-regular inventory file")
			}
			bound, err := q.root.Lstat(rel)
			if err != nil || !os.SameFile(st, bound) {
				f.Close()
				return fmt.Errorf("inventory file changed")
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			after, se := f.Stat()
			ce := f.Close()
			if err != nil {
				return err
			}
			if se != nil {
				return se
			}
			if ce != nil {
				return ce
			}
			if after.Size() != st.Size() || !after.ModTime().Equal(st.ModTime()) {
				return fmt.Errorf("inventory changed while hashing")
			}
			e.SHA256 = hex.EncodeToString(h.Sum(nil))
		}
		got[e.Source] = e
		return nil
	})
	if err != nil {
		return err
	}
	if len(got) != len(g) {
		return fmt.Errorf("full inventory differs")
	}
	for _, e := range g {
		if !restoreSameEntry(got[e.Source], e) {
			return fmt.Errorf("inventory hash/type differs")
		}
	}
	return nil
}
func (q *restoreRun) absent(rel string) (bool, error) {
	_, err := q.root.Lstat(filepath.FromSlash(rel))
	if os.IsNotExist(err) {
		return true, nil
	}
	return false, err
}
func (q *restoreRun) parents(rel string) error {
	parent := filepath.Dir(filepath.FromSlash(rel))
	if parent == "." {
		return nil
	}
	if err := q.plain(parent); err != nil {
		return err
	}
	var path string
	for _, part := range strings.Split(parent, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		if err := q.root.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		if err := appPlainDirectory(filepath.Join(q.game, path)); err != nil {
			return err
		}
	}
	return nil
}
