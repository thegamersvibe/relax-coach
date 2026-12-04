package main

import (
	"bufio"
	"errors"
	"os"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// raidMemoryCeiling is the stated budget: any accepted log (up to
// raidMaxLogBytes, fights up to raidMaxFightBytes) peaks at most this much
// Go memory while it is read.
const raidMemoryCeiling = 3 << 29 // 1.5 GiB

// peakSampler records the peak of Go-mapped memory not yet returned to the OS,
// the figure that decides whether the read fits a PC's RAM.
type peakSampler struct {
	peak atomic.Int64
	stop chan struct{}
	done chan struct{}
}

func goMemory() int64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	return int64(s[0].Value.Uint64() - s[1].Value.Uint64())
}

func startPeak() *peakSampler {
	runtime.GC()
	debug.FreeOSMemory()
	p := &peakSampler{stop: make(chan struct{}), done: make(chan struct{})}
	p.peak.Store(goMemory())
	go func() {
		defer close(p.done)
		tick := time.NewTicker(time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-tick.C:
				if m := goMemory(); m > p.peak.Load() {
					p.peak.Store(m)
				}
			}
		}
	}()
	return p
}

func (p *peakSampler) Stop() int64 {
	close(p.stop)
	<-p.done
	if m := goMemory(); m > p.peak.Load() {
		p.peak.Store(m)
	}
	return p.peak.Load()
}

// TestRaidMemoryCeiling reads a generated 40-player night and fails above the
// ceiling. The night holds one worst-case pull just under raidMaxFightBytes.
// CI sets RELAX_RAID_CEILING_MIB=1024 for the full 1 GiB night; the default
// is a quick 160 MiB night. The race detector's own memory makes it moot there.
func TestRaidMemoryCeiling(t *testing.T) {
	if raceEnabled {
		t.Skip("memory is not measurable under the race detector")
	}
	mib := 160
	if v := os.Getenv("RELAX_RAID_CEILING_MIB"); v != "" {
		var err error
		if mib, err = strconv.Atoi(v); err != nil || mib < 160 || mib > 2000 {
			t.Fatalf("RELAX_RAID_CEILING_MIB=%q: want 160..2000", v)
		}
	}
	// The longest pull is the generator's 3300-second 40-player pull, under the cap.
	path, n := syntheticNightFile(t, int64(mib)<<20, 300, 3300)
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Now()
	p := startPeak()
	pages, err := readRaidPages(f, nil, c)
	peak := p.Stop()
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Players != 40 || len(pages[0].Ranked) == 0 || pages[0].Bosses < 20 {
		t.Fatalf("generated night not scored as a 40-player raid: pages=%d", len(pages))
	}
	t.Logf("%d MiB night with its longest pull: peak %d MiB (%.2fx the log) in %s", n>>20, peak>>20, float64(peak)/float64(n), time.Since(start).Round(time.Second))
	if peak > raidMemoryCeiling {
		t.Fatalf("peak %d MiB above the %d MiB ceiling for a %d MiB log", peak>>20, raidMemoryCeiling>>20, n>>20)
	}
}

func TestRaidRefusesFightAboveBudget(t *testing.T) {
	defer func(old int64) { raidMaxFightBytes = old }(raidMaxFightBytes)
	raidMaxFightBytes = 2 << 20
	path, _ := syntheticNightFile(t, 8<<20, 60, 300) // the second boss pull is about 5 MiB
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pages, err := readRaidPages(f, nil, c)
	if err == nil || len(pages) != 0 {
		t.Fatalf("oversized pull was read: pages=%d", len(pages))
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "this combat log was not scored: the pull \"Synthetic Boss 1\" starting ") || !strings.Contains(msg, "more than 2 MiB") || !strings.Contains(msg, "fresh combat log") {
		t.Fatalf("refusal not clear: %s", msg)
	}
	var large *fights.FightTooLargeError
	if errors.As(err, &large) {
		t.Fatal("the page error is a message, not the internal type")
	}
}

func TestRaidRefusesLogAboveBudget(t *testing.T) {
	defer func(old int64) { raidMaxLogBytes = old }(raidMaxLogBytes)
	raidMaxLogBytes = 1 << 30
	f, err := os.Create(t.TempDir() + "/WoWCombatLog-sparse.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(3 << 29); err != nil { // sparse 1.5 GiB, nothing written
		t.Fatal(err)
	}
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(f, nil, c)
	if err == nil || len(pages) != 0 || err.Error() != "this combat log was not scored: it is 1.5 GiB and Relax reads logs of up to 1 GiB to stay within this PC's memory; move the old WoWCombatLog file out of WoW's Logs folder (keep a copy if you need it) and log the next night into a fresh file" {
		t.Fatalf("oversized log not refused clearly: pages=%d err=%v", len(pages), err)
	}
	if at, _ := f.Seek(0, 1); at != 0 {
		t.Fatalf("size check moved the read position to %d", at)
	}
}

// writeDensePull writes one boss pull of about size bytes made of the shortest
// rows that still decode (a plain swing without advanced info), the worst case
// for memory per log byte.
func writeDensePull(t testing.TB, size int64) (string, int64) {
	t.Helper()
	path := t.TempDir() + "/WoWCombatLog-dense.txt"
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	at := time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC)
	p := model.Actor{ID: "Player-9999-00000001", Name: "Synthetic01-Example", Flags: 0x511}
	q := model.Actor{ID: "Player-9999-00000002", Name: "Synthetic02-Example", Flags: 0x514}
	boss := model.Actor{ID: "Creature-0-1-99-1-424200-00000001", Name: "Dense Boss", Flags: 0xa48}
	put := func(after time.Duration, event string, fields ...fixture.Field) {
		at = at.Add(after)
		if err := fixture.Write(w, at, 3, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	put(0, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
	at = at.Add(2 * time.Minute)
	put(30*time.Second, "ENCOUNTER_START", fixture.Number(424200), fixture.Text("Dense Boss"), fixture.Number(1), fixture.Number(40), fixture.Number(99))
	for _, a := range []model.Actor{p, q} {
		put(0, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: a.ID})...)
	}
	var n int64
	counted := func() int64 { return n + int64(w.Buffered()) }
	for i := 0; ; i++ {
		src, dst := p, boss
		if i%2 == 1 {
			src, dst = boss, q
		}
		fs := append(fixture.Actor(src), fixture.Actor(dst)...)
		for _, v := range []int64{1, 1, -1, 1, 0, 0, 0, 0, 0, 0} {
			fs = append(fs, fixture.Number(v))
		}
		before := w.Buffered()
		put(time.Millisecond, "SWING_DAMAGE", fs...)
		if w.Buffered() < before { // flushed to the file
			n += int64(before)
		}
		if counted() >= size {
			break
		}
	}
	put(time.Second, "ENCOUNTER_END", fixture.Number(424200), fixture.Text("Dense Boss"), fixture.Number(1), fixture.Number(40), fixture.Number(1), fixture.Number(300000))
	put(time.Minute, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	st, _ := f.Stat()
	return path, st.Size()
}

// TestRaidMemoryCeilingDensePull reads a night whose one pull is a dense run of
// short rows just under raidMaxFightBytes (the worst case per log byte) and
// fails above the stated ceiling.
func TestRaidMemoryCeilingDensePull(t *testing.T) {
	if raceEnabled {
		t.Skip("memory is not measurable under the race detector")
	}
	path, size := writeDensePull(t, raidMaxFightBytes-(1<<20))
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p := startPeak()
	pages, err := readRaidPages(f, nil, c)
	peak := p.Stop()
	if err != nil {
		t.Fatalf("dense pull of %d MiB under the %d MiB cap refused: %v", size>>20, raidMaxFightBytes>>20, err)
	}
	if len(pages) != 1 || pages[0].Bosses != 1 || pages[0].Parsed.Parsed < 100000 {
		t.Fatalf("dense pull not read as one boss fight: pages=%d", len(pages))
	}
	t.Logf("%d MiB dense pull (%d rows): peak %d MiB", size>>20, pages[0].Parsed.Parsed, peak>>20)
	if peak > raidMemoryCeiling {
		t.Fatalf("peak %d MiB above the %d MiB ceiling for a %d MiB dense pull", peak>>20, raidMemoryCeiling>>20, size>>20)
	}
}
