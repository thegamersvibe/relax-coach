package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Check the directory as well as the final component. Lstat alone on the file
// follows a linked parent; EvalSymlinks must keep the target in this directory.
func raidArtifactTarget(dir, path string, source *os.File) (os.FileInfo, error) {
	folder, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !folder.IsDir() || folder.Mode()&os.ModeSymlink != 0 || appRejectReparse(dir) != nil {
		return nil, errors.New("refusing linked raids directory")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	resolvedDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, err
	}
	if resolvedDir != absDir {
		return nil, errors.New("refusing linked raids directory")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(absPath) != resolvedDir {
		return nil, errors.New("refusing night file outside raids directory")
	}
	if source != nil {
		selected, err := filepath.Abs(source.Name())
		if err != nil {
			return nil, err
		}
		if selected == absPath {
			return nil, errors.New("refusing to change selected combat log")
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || appRejectReparse(path) != nil {
		return nil, errors.New("refusing to remove non-regular night file")
	}
	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(resolved) != resolvedDir {
		return nil, errors.New("refusing night file outside raids directory")
	}
	if source != nil {
		selected, err := source.Stat()
		if err != nil {
			return nil, err
		}
		if os.SameFile(info, selected) {
			return nil, errors.New("refusing to change selected combat log")
		}
	}
	return info, nil
}

// A reserved-looking basename is not ownership evidence. Recognize only an
// intact old version-one empty-boss result, including its raw-byte content hash.
func raidOwnedNoBossFile(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var v struct {
		FormatVersion              int
		Kind, NightID, ContentHash string
		Fights                     []struct {
			Type    string
			Partial bool
		}
	}
	if json.Unmarshal(raw, &v) != nil || v.FormatVersion != 1 || len(v.Fights) == 0 || v.NightID != fmt.Sprintf("%x", sha256.Sum256(nil)) {
		return false
	}
	prefix := "night-"
	if v.Kind == "dungeon" {
		prefix = "dungeon-"
	} else if v.Kind != "raid" {
		return false
	}
	if !strings.HasPrefix(filepath.Base(path), prefix) {
		return false
	}
	for _, f := range v.Fights {
		if f.Type != "boss" && f.Type != "pull" || f.Type == "boss" && !f.Partial {
			return false
		}
	}
	marker := []byte(`"contentHash":"` + v.ContentHash + `"`)
	if len(v.ContentHash) != 64 || bytes.Count(raw, marker) != 1 {
		return false
	}
	zeroed := bytes.Replace(raw, marker, []byte(`"contentHash":"`+strings.Repeat("0", 64)+`"`), 1)
	return fmt.Sprintf("%x", sha256.Sum256(zeroed)) == v.ContentHash
}
