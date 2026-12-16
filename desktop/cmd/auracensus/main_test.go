package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const syntheticLog = `12/1/2026 20:00:00.0000  COMBAT_LOG_VERSION,20,ADVANCED_LOG_ENABLED,1,BUILD_VERSION,1.60.1,PROJECT_ID,1
12/1/2026 20:00:01.0000  SPELL_AURA_APPLIED,Player-1-0001,"Invented Actor One",0x511,0x0,Player-1-0001,"Invented Actor One",0x511,0x0,111,"Synthetic Ward",1,BUFF
12/1/2026 20:00:03.0000  SPELL_AURA_REMOVED,Player-1-0001,"Invented Actor One",0x511,0x0,Player-1-0001,"Invented Actor One",0x511,0x0,111,"Synthetic Ward",1,BUFF
12/1/2026 20:00:02.0000  SPELL_AURA_APPLIED,Player-1-0002,"Invented Actor Two",0x511,0x0,Player-1-0002,"Invented Actor Two",0x511,0x0,111,"Synthetic Ward",1,BUFF
12/1/2026 20:00:06.0000  SPELL_AURA_REMOVED,Player-1-0002,"Invented Actor Two",0x511,0x0,Player-1-0002,"Invented Actor Two",0x511,0x0,111,"Synthetic Ward",1,BUFF
`

func TestCensusDurationsAndPrivacy(t *testing.T) {
	// Interleaved actors need not have globally monotone timestamps.
	var out bytes.Buffer
	if err := census(strings.NewReader(syntheticLog), &out); err != nil {
		t.Fatal(err)
	}
	var result struct {
		LinesRead int
		Auras     []struct {
			SpellID          int
			Name             string
			Players          int
			MedianDurationMs int64
			Intervals        int
		}
	}
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.LinesRead != 5 || len(result.Auras) != 1 || result.Auras[0].SpellID != 111 || result.Auras[0].MedianDurationMs != 3000 || result.Auras[0].Players != 2 || result.Auras[0].Intervals != 2 {
		t.Fatal(out.String())
	}
	if strings.Contains(out.String(), "Invented Actor") || strings.Contains(out.String(), "Player-") {
		t.Fatal("identity leak")
	}
	if dst := os.Getenv("AURACENSUS_SYNTHETIC_LOG"); dst != "" {
		if err := os.WriteFile(dst, []byte(syntheticLog), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestCensusRefusesRepoOutputAndOverwrite(t *testing.T) {
	// A valid input first, so only the repository guard can refuse the output.
	log := filepath.Join(t.TempDir(), "synthetic.log")
	if err := os.WriteFile(log, []byte(syntheticLog), 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, repoOut := range []string{filepath.Join(dir, "private.json"), filepath.Join(dir, "nested", "private.json")} {
		err := run([]string{log, repoOut}, &bytes.Buffer{})
		if err == nil || err.Error() != "census: output must be outside a repository" {
			t.Fatalf("repository output %s: err=%v; want the repository refusal", strings.TrimPrefix(repoOut, dir), err)
		}
		if _, statErr := os.Lstat(repoOut); !os.IsNotExist(statErr) {
			t.Fatalf("repository output was written: %v", statErr)
		}
	}
	out := filepath.Join(t.TempDir(), "census.json")
	if err := run([]string{log, out}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(out)
	// Windows has no POSIX mode bits: Go reports 0666 for any writable file.
	if err != nil || (runtime.GOOS != "windows" && stat.Mode().Perm() != 0600) {
		t.Fatal(stat, err)
	}
	if err := run([]string{log, out}, &bytes.Buffer{}); err == nil {
		t.Fatal("overwrote existing output")
	}
}
