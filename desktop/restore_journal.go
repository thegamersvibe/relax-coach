package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Metadata is append-only too: no replacing renames and no cleanup deletes.
// Interrupted temporary files are inert; names are never reused or truncated.
func (q *restoreRun) publish(name string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err = q.plain(q.run); err != nil {
		return err
	}
	var f *os.File
	var temp string
	for n := 0; ; n++ {
		temp = filepath.Join(q.run, fmt.Sprintf("restore-metadata-%d.tmp", n))
		f, err = q.root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		break
	}
	_, err = f.Write(append(data, '\n'))
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return restoreRename(q.root, temp, filepath.Join(q.run, name))
}
func (q *restoreRun) archive(from, to string) error {
	return restoreRename(q.root, filepath.Join(q.run, from), filepath.Join(q.run, to))
}
func restoreEqualJSON(a, b any) bool {
	x, e := json.Marshal(a)
	y, f := json.Marshal(b)
	return e == nil && f == nil && bytes.Equal(x, y)
}
func restoreMergeManifest(a, b restoreManifest) (restoreManifest, error) {
	var err error
	a.Schema = 1
	a.Extra, err = restoreMergeJSON(a.Extra, b.Extra)
	if err != nil {
		return a, err
	}
	for _, e := range b.Entries {
		found := false
		for i, p := range a.Entries {
			if p.Source == e.Source {
				if !restoreSameEntry(p, e) {
					return a, fmt.Errorf("conflicting pending inventory")
				}
				a.Entries[i].Extra, err = restoreMergeJSON(p.Extra, e.Extra)
				if err != nil {
					return a, err
				}
				found = true
				break
			}
		}
		if !found {
			a.Entries = append(a.Entries, e)
		}
	}
	return a, nil
}

// Resolve the *published* pending journal first. Unlike 1.9.0, source-only
// evidence is also hashed. Original manifest and intent bytes are retained.
// If interrupted between archiving and publishing, the archived original is
// the bounded pre-state; pending.json remains until final publication verifies.
func (q *restoreRun) resolvePending() error {
	intent, err := q.readManifest("pending.json")
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	groups, err := q.groups(intent)
	if err != nil {
		return err
	}
	if len(groups) != 1 {
		return fmt.Errorf("pending journal must describe one move")
	}
	previous, originalErr := q.readManifest("restore-manifest-original.json")
	if os.IsNotExist(originalErr) {
		previous, err = q.readManifest("manifest.json")
		if os.IsNotExist(err) {
			previous = restoreManifest{Schema: 1}
			err = nil
		}
	} else {
		err = originalErr
	}
	if err != nil {
		return err
	}
	priorGroups, err := q.groups(previous)
	if err != nil {
		return err
	}
	if err = q.preflight(append(priorGroups, groups...)); err != nil {
		return err
	}
	g := groups[0]
	srcAbsent, err := q.absent(g[0].Source)
	if err != nil {
		return err
	}
	dstAbsent, err := q.absent(g[0].Destination)
	if err != nil {
		return err
	}
	if srcAbsent == dstAbsent {
		return fmt.Errorf("ambiguous pending move")
	}
	if err = q.verify(g, !srcAbsent); err != nil {
		return fmt.Errorf("pending evidence could not be verified: %w", err)
	}
	completed := previous
	if srcAbsent {
		completed, err = restoreMergeManifest(previous, intent)
	} else {
		for _, p := range previous.Entries {
			for _, e := range g {
				if p.Source == e.Source {
					return fmt.Errorf("unperformed intent conflicts with completed manifest")
				}
			}
		}
		// Keep extensions even for a move that never happened; the archived intent
		// retains its complete entries and bytes as well.
		completed.Extra, err = restoreMergeJSON(previous.Extra, intent.Extra)
	}
	if err != nil {
		return err
	}
	if _, err = q.groups(completed); err != nil {
		return err
	}
	current, currentErr := q.readManifest("manifest.json")
	if !os.IsNotExist(currentErr) && currentErr != nil {
		return currentErr
	}
	if originalErr == nil && currentErr == nil && !restoreEqualJSON(current, completed) {
		return fmt.Errorf("manifest changed during pending resolution")
	}
	if os.IsNotExist(originalErr) && currentErr == nil {
		if err = q.archive("manifest.json", "restore-manifest-original.json"); err != nil {
			return err
		}
		currentErr = os.ErrNotExist
	}
	if os.IsNotExist(currentErr) {
		if err = q.publish("manifest.json", completed); err != nil {
			return err
		}
	}
	check, err := q.readManifest("manifest.json")
	if err != nil || !restoreEqualJSON(check, completed) {
		return fmt.Errorf("resolved manifest verification failed")
	}
	return q.archive("pending.json", "restore-pending-resolved.json")
}

type restoreOutcome struct {
	Schema  int            `json:"schema"`
	Entries []restoreEntry `json:"entries"`
	Outcome string         `json:"outcome"`
}

func (q *restoreRun) record(key string, g []restoreEntry, outcome string) error {
	value := restoreOutcome{1, g, outcome}
	if err := q.publish("restore-result-"+key+".json", value); err != nil {
		return err
	}
	var check restoreOutcome
	if err := q.readJSON("restore-result-"+key+".json", &check); err != nil || !restoreEqualJSON(check, value) {
		return fmt.Errorf("restore result verification failed")
	}
	return q.clearIntent(key)
}
func (q *restoreRun) clearIntent(key string) error {
	name := "restore-intent-" + key + ".json"
	absent, err := q.absent(filepath.ToSlash(filepath.Join(q.run, name)))
	if err != nil || absent {
		return err
	}
	return q.archive(name, "restore-intent-"+key+"-settled.json")
}
