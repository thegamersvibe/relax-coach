package prepread

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/upload"
)

// A4 sizing gate (EXTRACTION-CONTRACT v1 sections 6 and 8.8): a synthetic
// 60-pull, 40-player night must fit BOTH upload caps (raw excerpt and its
// gzip, 1 MiB each) with at least 25% unused, i.e. <= 786,432 bytes each.
// Every player gets a new receipt and a new, different body on every pull
// (stocks drop as consumables are used), which is more than the addon stores
// for an ordinary night. Counts only are printed.
const sizingHeadroom = 786432

func sizingNight(pulls, players int, consumables func(p, i int) string) ([]byte, []string, int64, int64) {
	n := xNight{day: (epoch + 43200) / 86400, bodies: map[string][]string{}}
	names := make([]string, players)
	for p := range names {
		names[p] = fmt.Sprintf("Sizing%02d-Testrealm", p)
	}
	first := epoch
	for i := 0; i < pulls; i++ {
		at := first + int64(i)*120
		w := xWin{opened: at}
		for p, name := range names {
			k := key(name)
			reason := "encounter"
			if i == 0 {
				reason = "join"
			}
			n.bodies[k] = append(n.bodies[k], xBody(name, reason, at+int64(p%7), consumables(p, i)))
			w.refs = append(w.refs, xRef{k, at + int64(p%7), len(n.bodies[k])})
		}
		n.wins = append(n.wins, w)
	}
	return xSave(n), names, first, first + int64(pulls)*120
}

func realisticStocks(p, i int) string {
	return strings.Join([]string{
		"flask,13512," + strconv.Itoa(5-i/20),
		"potion,13444," + strconv.Itoa(20-i/3),
		"elixir,9206," + strconv.Itoa(10-i/6),
		"food,13931," + strconv.Itoa(20-i/4),
		"scroll,10307," + strconv.Itoa(4+p%3),
		"bandage,14530," + strconv.Itoa(20-i/5),
	}, ";")
}

func TestExcerptA4SizingGate(t *testing.T) {
	src, names, first, last := sizingNight(60, 40, realisticStocks)
	out, rep := Excerpt(src, []ExcerptRun{xRun(first, last, names...)})
	if out == nil {
		t.Fatalf("60x40 night yields no excerpt: %+v", rep)
	}
	d, err := upload.FreezePrep(t.TempDir(), out)
	if err != nil {
		t.Fatalf("60x40 excerpt not frozen: %v (raw %d)", err, len(out))
	}
	t.Logf("A4 60x40: source=%d raw=%d gzip=%d retainedBodies=%d windows=%d nights=%d rawUnused=%.1f%% gzipUnused=%.1f%%",
		len(src), d.RawBytes, d.Bytes, rep.Bodies, rep.Windows, rep.Nights,
		100*(1-float64(d.RawBytes)/float64(upload.PrepMaxBytes)), 100*(1-float64(d.Bytes)/float64(upload.PrepMaxBytes)))
	if rep.Bodies != 60*40 || rep.Windows != 60 {
		t.Fatalf("not every body and window retained: %+v", rep)
	}
	if upload.PrepMaxBytes != 1048576 || d.RawBytes > sizingHeadroom || d.Bytes > sizingHeadroom {
		t.Fatalf("A4 headroom gate: raw %d gzip %d, want both <= %d", d.RawBytes, d.Bytes, sizingHeadroom)
	}
}

// Maximum-width valid bodies: the excerpt either fits both caps whole or is
// omitted (ErrPrepOversize); it is never truncated.
func TestExcerptMaxWidthBodiesFitOrOmit(t *testing.T) {
	// The widest consumable list the wire accepts: 32 distinct rows with
	// maximum-width ids and counts.
	wide := func(p, i int) string {
		items := make([]string, 32)
		for j := range items {
			items[j] = fmt.Sprintf("temporary,%d,%d", limits.MaxItemID-int64(j), limits.MaxCount)
		}
		return strings.Join(items, ";")
	}
	src, names, first, last := sizingNight(60, 40, wide)
	out, rep := Excerpt(src, []ExcerptRun{xRun(first, last, names...)})
	if out == nil {
		// Past a reader bound the store is refused whole, never cut.
		if rep.Reason != ExcerptStoreInvalid {
			t.Fatalf("max-width 60x40 refused for %+v", rep)
		}
		t.Logf("max-width 60x40: source=%d refused whole by the store reader: no excerpt", len(src))
		return
	}
	d, err := upload.FreezePrep(t.TempDir(), out)
	switch {
	case errors.Is(err, upload.ErrPrepOversize):
		t.Logf("max-width: source=%d raw=%d retainedBodies=%d: prep_oversize, omitted", len(src), len(out), rep.Bodies)
	case err != nil:
		t.Fatal(err)
	default:
		if d.RawBytes != int64(len(out)) || d.RawBytes > upload.PrepMaxBytes || d.Bytes > upload.PrepMaxBytes {
			t.Fatalf("max-width descriptor %+v for %d bytes", d, len(out))
		}
		t.Logf("max-width: source=%d raw=%d gzip=%d retainedBodies=%d: fits", len(src), d.RawBytes, d.Bytes, rep.Bodies)
	}
}
