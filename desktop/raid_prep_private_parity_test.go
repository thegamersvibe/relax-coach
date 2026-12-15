package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
)

// Private A4 parity (EXTRACTION-CONTRACT v1 section 8.12), gated: it runs
// only when RELAX_PRIVATE_PARITY_RAW and RELAX_PRIVATE_PARITY_SAVE name a
// private raw log and RelaxRaid.lua, and writes counts, P-codes and hashes
// only (never a name) to RELAX_PRIVATE_PARITY_OUT with mode 0600. Same build
// for every arm: full store, the excerpt, and no save.
func TestPrivatePrepParity(t *testing.T) {
	rawPath, savePath, outPath := os.Getenv("RELAX_PRIVATE_PARITY_RAW"), os.Getenv("RELAX_PRIVATE_PARITY_SAVE"), os.Getenv("RELAX_PRIVATE_PARITY_OUT")
	if rawPath == "" || savePath == "" || outPath == "" {
		t.Skip("private parity inputs not set")
	}
	raw, err := os.ReadFile(rawPath)
	if err != nil {
		t.Fatal("raw unreadable")
	}
	save, err := os.ReadFile(savePath)
	if err != nil {
		t.Fatal("save unreadable")
	}
	_, _, b := raidOpeningFixture(t)
	if b.raidRulesErr != nil {
		t.Fatal(b.raidRulesErr)
	}
	sum := func(p []byte) string { h := sha256.Sum256(p); return hex.EncodeToString(h[:]) }
	var lines []string
	check := func(name string, pass bool, detail string) {
		v := "PASS"
		if !pass {
			v = "FAIL"
			t.Errorf("%s: %s", name, detail)
		}
		lines = append(lines, fmt.Sprintf("%s %s %s", v, name, detail))
	}
	lines = append(lines, "rawSha256="+sum(raw), fmt.Sprintf("rawBytes=%d", len(raw)), "saveSha256="+sum(save), fmt.Sprintf("saveBytes=%d", len(save)))

	refs, err := pipeline.NightIDs(bytes.NewReader(raw), b.raidRules, raidPipelineOptions())
	check("find pass", err == nil && len(refs) > 0, fmt.Sprintf("nightIds=%d", len(refs)))
	ids := make([]string, 0, len(refs))
	for i, r := range refs {
		ids = append(ids, r.ID)
		lines = append(lines, fmt.Sprintf("P%d nightId=%s", i+1, r.ID))
	}
	runs, source, err := pipeline.PrepScope(bytes.NewReader(raw), b.raidRules, raidPipelineOptions(), ids)
	declared, names, refused := 0, 0, 0
	for _, r := range runs {
		if r.Declared {
			declared++
		}
		names += len(r.Names)
		refused += len(r.Refused)
	}
	check("scope", err == nil && declared == len(ids) && source.SHA256 == sum(raw), fmt.Sprintf("runs=%d declared=%d rosterNames=%d refusedNames=%d", len(runs), declared, names, refused))

	parsed, diag := prepread.Parse(save, 0, 9999999999)
	lines = append(lines, fmt.Sprintf("fullStoreReportsAllTime=%d warnings=%d skippedKinds=%d", len(parsed), len(diag.Warnings), len(diag.Skipped)))
	cut, rep := prepread.Excerpt(save, runs)
	omitted := []string{}
	for k, v := range rep.Omitted {
		omitted = append(omitted, fmt.Sprintf("%s:%d", k, v))
	}
	sort.Strings(omitted)
	lines = append(lines, fmt.Sprintf("excerpt present=%v bytes=%d reason=%q nights=%d windows=%d bodies=%d omitted=[%s]", cut != nil, len(cut), rep.Reason, rep.Nights, rep.Windows, rep.Bodies, strings.Join(omitted, " ")))

	pages := func(s []byte) map[string]string {
		ps, err := pipeline.ReadPages(bytes.NewReader(raw), s, b.raidRules, raidPipelineOptions())
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, p := range ps {
			if p.Kind() == model.RunRaid && len(p.NightFile.Bytes) > 0 {
				out[p.NightFile.Name] = sum(p.NightFile.Bytes)
			}
		}
		return out
	}
	full, none := pages(save), pages(nil)
	excerpt := none
	if cut != nil {
		excerpt = pages(cut)
	}
	keys := make([]string, 0, len(full))
	for k := range full {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		check(fmt.Sprintf("P%d night full-store vs excerpt", i+1), excerpt[k] == full[k], fmt.Sprintf("full=%s excerpt=%s", full[k], excerpt[k]))
		lines = append(lines, fmt.Sprintf("P%d full-store vs no-save identical=%v", i+1, none[k] == full[k]))
	}
	check("raid night count", len(full) == len(excerpt) && len(full) == len(refs), fmt.Sprintf("full=%d excerpt=%d refs=%d", len(full), len(excerpt), len(refs)))
	if err := os.WriteFile(outPath, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}
