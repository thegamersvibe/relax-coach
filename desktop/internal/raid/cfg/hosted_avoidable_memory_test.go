package cfg_test

import (
	"runtime"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// hostedParseAllocCeiling bounds what reading one rules document may allocate
// (runtime.MemStats.TotalAlloc). The document below is about 80 KB; read
// with paths and refusals bounded it costs a few MB, while keeping every
// refusal with its full path costs a quarter of a GB (quadratic: the 256 KiB
// cap would reach GBs, in the desktop app and in the worker). STATE.md has
// the measured numbers behind the ceiling.
//
// The race detector roughly quadruples what the same read allocates (34-35 MB
// measured), so under -race the ceiling is raceAllocFactor (4) times larger:
// still well under the bug, which the detector only inflates.
const hostedParseAllocCeiling = 32 << 20

// One avoidable ability carries a long unknown key whose value is an array
// of overflowing numbers. The entry is dropped and listed as before (51
// records, the rest of the section kept) and reading it stays linear.
func TestHostedAvoidableLongKeyRefusalsBoundedMemory(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"enabled":true,"abilities":[{"encounterId":3345,"spellId":1328846,"enabled":true,"`)
	b.WriteString(strings.Repeat("k", 30000))
	b.WriteString(`":[`)
	for i := 0; i < 8000; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("1e999")
	}
	b.WriteString(`]},{"encounterId":3337,"spellId":1250494,"enabled":true,"weight":0.5}],"progressBosses":[]}`)
	raw := avoidableDocument(t, b.String())

	runtime.GC()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	doc, err := cfg.ReadHostedRules(raw)
	runtime.ReadMemStats(&m1)
	alloc := m1.TotalAlloc - m0.TotalAlloc
	t.Logf("document %d bytes, allocated %.1f MB", len(raw), float64(alloc)/1e6)

	if err != nil {
		t.Fatalf("document refused: %v", err)
	}
	if doc.Avoidable == nil || len(doc.Avoidable.Abilities) != 1 || doc.Avoidable.Abilities[0].SpellID != 1250494 {
		t.Fatalf("kept abilities %+v, want only the valid second entry", doc.Avoidable)
	}
	if len(doc.AvoidableDropped) != cfg.HostedRulesMaxRefusals+1 {
		t.Fatalf("drop record length %d", len(doc.AvoidableDropped))
	}
	if got := doc.AvoidableDropped[0]; got.Reason != "number_out_of_range" || !strings.HasPrefix(got.Path, "$.avoidable.abilities[0].kkk") {
		t.Fatalf("first drop %+v", got)
	}
	if got := doc.AvoidableDropped[cfg.HostedRulesMaxRefusals]; got != (cfg.HostedRefusal{Reason: "too_many_refusals", Path: "$.avoidable"}) {
		t.Fatalf("missing truncation marker: %+v", got)
	}
	if ceiling := uint64(hostedParseAllocCeiling * raceAllocFactor); alloc > ceiling {
		t.Fatalf("reading a %d-byte document allocated %d bytes, ceiling %d", len(raw), alloc, ceiling)
	}
}
