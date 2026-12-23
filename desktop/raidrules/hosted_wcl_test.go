package raidrules

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The shared Warcraft Logs fixture, written by Go (wclFixture below) from the
// shared Forever Logs fixture. The site's strict reader mirrors these bytes.
// RELAX_WRITE_WCL_FIXTURE=1 rewrites the file; only a contract change may.
const (
	wclFixtureName = "forever-snapshot-wcl-v1.json"
	wclFixtureSHA  = "6602d9b381a0e4de876c5c4683edaf4c14fc587a4eeda95fd0559e83edd02fad"
)

// wclFixture is the shared Forever Logs fixture as a Warcraft Logs file: the
// Warcraft Logs attribution pair, the all-enemies damage mode, every boss
// naming warcraftlogs, dated one
// day later (2026-12-02.1) so it never shares a version with the Forever Logs
// fixture. Cells, bosses and filters are unchanged.
func wclFixture(t *testing.T) []byte {
	t.Helper()
	var b cfg.ForeverBaseline
	d := json.NewDecoder(bytes.NewReader(sharedFixture(t)))
	d.DisallowUnknownFields()
	if err := d.Decode(&b); err != nil {
		t.Fatal(err)
	}
	b.Version, b.Date, b.Source.FetchedUTC = "2026-12-02.1", "2026-12-02", "2026-12-02"
	b.Source.Name, b.Source.URL = "Warcraft Logs", "https://forever.warcraftlogs.com/"
	b.Source.How = "Synthetic shared fixture: invented numbers, nothing downloaded; Warcraft Logs attribution, all enemies damage mode"
	b.Source.Filters.DamageMode = "all-enemies"
	for i := range b.Bosses {
		b.Bosses[i].Source = cfg.ForeverSourceWarcraftLogs
	}
	out, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, '\n')
}

func TestWarcraftLogsFixtureIsGoWritten(t *testing.T) {
	want := wclFixture(t)
	path := filepath.Join("testdata", wclFixtureName)
	if os.Getenv("RELAX_WRITE_WCL_FIXTURE") == "1" {
		writeFile(t, path, want)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("testdata Warcraft Logs fixture is not the Go-written one")
	}
	if sum := quotedSHA(got); sum != `"`+wclFixtureSHA+`"` {
		t.Fatalf("Warcraft Logs fixture sha256 = %s, pinned %s", sum, wclFixtureSHA)
	}
	for _, banned := range []string{"Forever Logs", "foreverlogs"} {
		if bytes.Contains(got, []byte(banned)) {
			t.Fatalf("Warcraft Logs fixture names %q", banned)
		}
	}
}

// The loader keeps the Warcraft Logs file, every boss on warcraftlogs.
func TestHostedStoresWarcraftLogsFixture(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	raw := wclFixture(t)
	version, err := StoreHosted(dir, raw)
	if err != nil || version != "2026-12-02.1" {
		t.Fatalf("version=%q err=%v", version, err)
	}
	if HostedETag(dir) != quotedSHA(raw) {
		t.Fatal("stored Warcraft Logs file has no conditional tag")
	}
	b, err := checkSnapshot(raw)
	if err != nil || b.Source.Name != "Warcraft Logs" {
		t.Fatalf("snapshot %+v err=%v", b, err)
	}
	for _, boss := range b.Bosses {
		if boss.Source != cfg.ForeverSourceWarcraftLogs {
			t.Fatalf("boss %d source %q", boss.BossID, boss.Source)
		}
	}
}

// releasedFileSource is the file-level source and damage-mode check of every
// released loader up to 1.9.18, verbatim from cfg/forever.go before the pair.
func releasedFileSource(b *cfg.ForeverBaseline) error {
	if b.Source.Name != "Forever Logs" || (b.Source.URL != "https://foreverlogs.gg" && !strings.HasPrefix(b.Source.URL, "https://foreverlogs.gg/")) {
		return fmt.Errorf("source: expected Forever Logs attribution")
	}
	if b.Source.Filters.DamageMode != "standard" {
		return fmt.Errorf("source.filters.damageMode: expected standard")
	}
	return nil
}

// An app up to 1.9.18 refuses the Warcraft Logs body and keeps its cached
// Forever Logs copy, tag included, so it never loses its baseline. The
// released loader is this loader with the file-source and damage-mode checks
// it shipped.
func TestHostedReleasedLoaderRefusesWarcraftLogsKeepsCache(t *testing.T) {
	old := loadSnapshotConfig
	t.Cleanup(func() { loadSnapshotConfig = old })
	loadSnapshotConfig = func(files fs.FS) (*cfg.Config, error) {
		c, err := cfg.LoadFS(files)
		if err == nil && c.Forever != nil {
			if err = releasedFileSource(c.Forever); err != nil {
				return nil, fmt.Errorf("%w: %w", cfg.ErrForeverBaseline, err)
			}
		}
		return c, err
	}
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	cached := sharedFixture(t)
	if _, err := StoreHosted(dir, cached); err != nil {
		t.Fatalf("released loader refused the Forever Logs fixture: %v", err)
	}
	tag := HostedETag(dir)
	_, err := StoreHosted(dir, wclFixture(t))
	if !errors.Is(err, ErrHostedRefused) || !strings.Contains(err.Error(), "source: expected Forever Logs attribution") {
		t.Fatalf("released loader kept the Warcraft Logs body: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, hostedName))
	if err != nil || !bytes.Equal(got, cached) || HostedETag(dir) != tag {
		t.Fatal("refused Warcraft Logs body replaced the cached Forever Logs copy")
	}
	// Positive control: with this loader the same body replaces it.
	loadSnapshotConfig = old
	if _, err := StoreHosted(dir, wclFixture(t)); err != nil {
		t.Fatalf("loader refused the Warcraft Logs body: %v", err)
	}
}

// wclVariant is the Warcraft Logs fixture after change edits it, versioned one
// revision later so only the edit can explain a refusal.
func wclVariant(t *testing.T, change func(*cfg.ForeverBaseline)) []byte {
	t.Helper()
	var b cfg.ForeverBaseline
	if err := json.Unmarshal(wclFixture(t), &b); err != nil {
		t.Fatal(err)
	}
	b.Version = "2026-12-02.2"
	change(&b)
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A Warcraft Logs body with no bosses or no cells is refused and the cached
// file stays byte-equal with the same ETag: stored, it would drop every
// outside comparison at once until the next good file.
func TestHostedRefusesEmptyWarcraftLogsKeepsCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	cached := wclFixture(t)
	if _, err := StoreHosted(dir, cached); err != nil {
		t.Fatal(err)
	}
	tag := HostedETag(dir)
	if tag != quotedSHA(cached) {
		t.Fatal("cached Warcraft Logs file has no tag")
	}
	for name, tc := range map[string]struct {
		change func(*cfg.ForeverBaseline)
		want   string
	}{
		"no bosses and no cells": {func(b *cfg.ForeverBaseline) { b.Bosses, b.Cells = []cfg.ForeverBoss{}, []cfg.ForeverCell{} }, "bosses: a Warcraft Logs file needs at least one boss"},
		"bosses but no cells":    {func(b *cfg.ForeverBaseline) { b.Cells = []cfg.ForeverCell{} }, "cells: a Warcraft Logs file needs at least one cell"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := StoreHosted(dir, wclVariant(t, tc.change))
			if !errors.Is(err, ErrHostedRefused) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want refusal %q, got %v", tc.want, err)
			}
			got, err := os.ReadFile(filepath.Join(dir, hostedName))
			if err != nil || !bytes.Equal(got, cached) || HostedETag(dir) != tag {
				t.Fatal("refused empty body changed the cached file or its tag")
			}
		})
	}
	// Positive control: the same edit path with a cell kept is stored.
	if v, err := StoreHosted(dir, wclVariant(t, func(*cfg.ForeverBaseline) {})); err != nil || v != "2026-12-02.2" {
		t.Fatalf("unedited variant refused: %q %v", v, err)
	}
}

// A Forever Logs body that marks a boss warcraftlogs is refused and the cached
// file stays byte-equal with the same ETag.
func TestHostedRefusesForeverLogsWithWarcraftLogsBossKeepsCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "raid-baseline")
	cached := sharedFixture(t)
	if _, err := StoreHosted(dir, cached); err != nil {
		t.Fatal(err)
	}
	tag := HostedETag(dir)
	var b cfg.ForeverBaseline
	if err := json.Unmarshal(cached, &b); err != nil {
		t.Fatal(err)
	}
	b.Version, b.Date, b.Source.FetchedUTC = "2026-12-02.1", "2026-12-02", "2026-12-02"
	b.Bosses[len(b.Bosses)-1].Source = cfg.ForeverSourceWarcraftLogs
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("bosses[%d].source: expected foreverlogs in a Forever Logs file", len(b.Bosses)-1)
	if _, err := StoreHosted(dir, raw); !errors.Is(err, ErrHostedRefused) || !strings.Contains(err.Error(), want) {
		t.Fatalf("want refusal %q, got %v", want, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, hostedName))
	if err != nil || !bytes.Equal(got, cached) || HostedETag(dir) != tag {
		t.Fatal("refused Forever Logs body changed the cached file or its tag")
	}
}
