package raidrules

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// extendedCacheName is the cache file of the extended rules (reader token
// avoidable-1): older apps never read it.
const extendedCacheName = "raid-prep-rules-avoidable-1.json"

func readerFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "internal", "raid", "cfg", "testdata", "hosted-rules", "raid-rules-reader", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// buiden review blocker 3: the extended rules (with the officers' avoidable
// section) go in a new cache file. The file older apps read keeps the same
// revision without the section, byte for byte the copy the site serves a
// reader below the floor (older-reader.json), so a 1.9.9 app started against
// this cache after a rollback, or offline, still loads the officers' rules.
func TestHostedRulesRollbackReaderLoadsLegacyCache(t *testing.T) {
	full, older := readerFixture(t, "with-avoidable.json"), readerFixture(t, "older-reader.json")
	dir := t.TempDir()
	if _, err := StoreHostedRules(dir, full); err != nil {
		t.Fatal(err)
	}
	legacy, err := os.ReadFile(filepath.Join(dir, hostedRulesName))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(legacy, older) {
		t.Fatalf("%s is not the older-reader copy (%d bytes, want %d): a 1.9.9 reader refuses $.avoidable", hostedRulesName, len(legacy), len(older))
	}
	if doc, err := cfg.ReadHostedRules(legacy); err != nil || doc.Avoidable != nil {
		t.Fatalf("legacy cache carries the section: %v", err)
	}
	extended, err := os.ReadFile(filepath.Join(dir, extendedCacheName))
	if err != nil || !bytes.Equal(extended, full) {
		t.Fatalf("extended cache: %d bytes, %v", len(extended), err)
	}
	// This app reads the extended copy: the officers' choices apply.
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	if err != nil || c.RulesSource().Revision != 4 {
		t.Fatalf("config: %+v, %v", c.RulesSource(), err)
	}
	if w, n := c.AvoidableAdjustment(3345, 1328846); w != 0.5 || n != "weight 0.5 set by officers" {
		t.Fatalf("extended copy not read: %v %q", w, n)
	}
	if got, want := HostedRulesETag(dir), quotedHash(full); got != want {
		t.Fatalf("etag %s, want the extended copy's %s", got, want)
	}
}

// After a rollback the older app stores a newer revision under the legacy
// name only. Upgraded again, this app never reads the stale extended copy of
// an older revision, nor one file without the other: the two files are not
// one revision, so the cache is not used (the built-in rules score) and no
// tag is sent, until the next download replaces both.
func TestHostedRulesStaleExtendedCopyIsNotRead(t *testing.T) {
	dir := t.TempDir()
	full := readerFixture(t, "with-avoidable.json")
	if _, err := StoreHostedRules(dir, full); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, extendedCacheName)); err != nil || !bytes.Equal(b, full) {
		t.Fatalf("control: the extended copy is the stored document: %d bytes, %v", len(b), err)
	}
	if err := writeCache(dir, hostedRulesName, ".rules-*", rulesGolden(t)); err != nil {
		t.Fatal(err)
	}
	c, err := cachedWithRules(embedded, nil, rulesAt(filepath.Join(dir, hostedRulesName)))()
	if err != nil || c.RulesSource().Hosted {
		t.Fatalf("config: %+v, %v (want the built-in rules: the two files are not one revision)", c.RulesSource(), err)
	}
	if w, n := c.AvoidableAdjustment(3345, 1328846); w != 1 || n != "" {
		t.Fatalf("stale extended copy read: %v %q", w, n)
	}
	if tag := HostedRulesETag(dir); tag != "" {
		t.Fatalf("tag %s, want none (download again)", tag)
	}
}

// A document without the section replaces both files: no extended copy of an
// earlier revision is left, and clearing removes both.
func TestHostedRulesStoreWithoutSectionRemovesExtendedCopy(t *testing.T) {
	dir := t.TempDir()
	full := readerFixture(t, "with-avoidable.json")
	if _, err := StoreHostedRules(dir, full); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, extendedCacheName)); err != nil || !bytes.Equal(b, full) {
		t.Fatalf("control: the extended copy is the stored document: %d bytes, %v", len(b), err)
	}
	if _, err := StoreHostedRules(dir, readerFixture(t, "older-reader.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, extendedCacheName)); !os.IsNotExist(err) {
		t.Fatalf("extended copy left: %v", err)
	}
	if _, err := StoreHostedRules(dir, readerFixture(t, "with-avoidable.json")); err != nil {
		t.Fatal(err)
	}
	if err := ClearHostedRules(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{hostedRulesName, extendedCacheName} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("%s left after clear: %v", name, err)
		}
	}
}
