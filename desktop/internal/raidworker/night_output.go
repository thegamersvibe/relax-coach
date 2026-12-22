package raidworker

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Use the engine's run membership and physical line offsets, not calendar dates
// or only complete bosses. This includes trash, partial fights, encounter tails
// and every intervening byte, including short exits/reentries in the same run.
// The range ends at the run's last consumed line (fights.Run.LastOffset): the
// line before whatever ended the run, or its zone exit. Those lines tell the
// engine how the last pull ended (the exit, idle lines past the pull gap, a
// cancelled exit); without them the trimmed file stops right after that pull,
// which reads as a log cut mid-pull. The event that ended the run is not kept.
func nightRange(run fights.Run) (offset, length int64) {
	if len(run.Fights) == 0 {
		return 0, 0
	}
	offset = run.Fights[0].Offset
	end := offset
	for _, f := range run.Fights {
		offset = min(offset, f.Offset)
		end = max(end, f.Offset+f.Len)
	}
	end = max(end, run.LastOffset+run.LastLen)
	return offset, end - offset
}

// The parser's zone state while trimNight scans the lines before a range.
const (
	zoneUnknown   = iota // after a header: inside, zone not known yet
	zoneInstance         // inside an instance (a zone with a difficulty)
	zoneOpenWorld        // inside an open-world map read as its own instance
	zoneOutside          // outside: lines belong to no run
	// Inside an instance only the first boss pull after a header named (no
	// zone line yet; fights.Build infers the instance from it).
	zoneInferred
	// Outside after an open-world map line left an inferred instance: no
	// context line puts a parser there (the pull that inferred the
	// instance would open a boss fight in the copy), see trimNight.
	zoneOutsideInferred
)

// Always materialize the selected night, including the unchanged-reference and
// unchanged-baseline paths. The analysis range starts after the previous run's
// end (its last consumed line, or byte zero), so every gap byte belongs to the
// later run.
// Prepend the governing header when it lies before that range; use the engine's
// decoder to recognize it, and copy the original line bytes without rewriting.
// After it, prepend the zone state the same way: when the parser is outside an
// instance at the range's start, the zone change that put it there (a zone
// exit to instance 0, after that header; for an exit to an open-world map id,
// the instance's zone-in and then that exit). It is context only, never part of
// the range (it is usually the previous run's last line): without it the copy
// would start inside, and read outdoor encounters the source ignored as runs.
// When the instance the parser left was inferred from a boss pull (a header,
// no zone line, the pull, then an open-world map line), no context line can
// restore the outside state: the pull would open a boss fight in the copy, and
// the map line alone reads as an open-world run. The copy then leaves out the
// range's first lines, which the source read outside and so into no run, up
// to the first line the source reads again: a header, a zone line into an
// instance, or the run's first fight line. After a zone exit the copy skips
// the same way only where the source cleared what it read outside (a flask) as
// the previous run ended: a cutting header in the gap, or leaving an instance
// with a nonzero id and difficulty (fights.go resetPrep, Run.PrepReset). The
// copy's parser cannot tell those lines from a night-start prelude (B1,
// rulings R9 and R9c). After a difficulty-0 run the source keeps them for the
// next pull, so the copy keeps the exit context and the whole gap, unless a
// cutting header lies in the gap or the left instance was inferred (above).
// The scanner makes the source's inside/outside call for each zone line
// (R9d): inside a known zone, a line naming the entered instance again stays
// inside whatever its difficulty, so the context is the real exit after it.
// Either way the copy is the file header, the zone context and one contiguous
// span of the source's own bytes; the worker still reparses it and refuses a
// night that differs from the source's.
// Re-encoding and scoring read this same bounded file.
func trimNight(ctx context.Context, dir, source string, a Analysis) (string, error) {
	if a.offset < 0 || a.length <= 0 || a.length > maxRawBytes || a.offset > maxRawBytes-a.length {
		return "", ErrParseBudget
	}
	f, err := os.Open(source)
	if err != nil {
		return "", ErrLocal
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || a.offset+a.length > st.Size() {
		return "", ErrIntegrity
	}
	var headerOffset, headerLength int64
	// zones holds the context lines that put the parser outside: an instance 0
	// line, or an instance's zone-in followed by the open-world map line
	// (difficulty 0) that left it; read alone, a map line after a header is
	// an outdoor instance, so the zone-in it left comes first.
	var zone, entered [2]int64
	var enteredID int64 // the instance id the entered zone line named
	var zones [][2]int64
	state := zoneUnknown
	// current is the instance id fights.Build is inside (0: none). A pull can
	// enter a listed instance from outside with no zone line; state and zones
	// then stay as they are, only current follows.
	var current int64
	// outside is fights.Build's: the unlisted id the last exit from a listed
	// instance named, outside whatever its difficulty until the next header.
	var outside int64
	inferred := false // the first pull after the header was read (fights.Build infers once)
	if a.offset > 0 {
		var report logfmt.ParseReport
		for event := range logfmt.Decode(contextReader{ctx, io.NewSectionReader(f, 0, a.offset)}, &report) {
			if event.Kind == model.Header {
				// A header resets the parser to inside, zone unknown.
				headerOffset, headerLength = event.Offset, event.Len
				zones, state, inferred, enteredID, current, outside = nil, zoneUnknown, false, 0, 0, 0
				continue
			}
			if event.Kind == model.EncounterStart && event.Enc != nil && event.Enc.InstanceID.Present && state == zoneUnknown && !inferred {
				inferred, current = true, event.Enc.InstanceID.V
				if event.Enc.InstanceID.V != 0 {
					state = zoneInferred // instance 0 stays unknown: a map line is an open-world run
				}
				continue
			}
			if event.Kind == model.EncounterStart && event.Enc != nil && event.Enc.Difficulty != 0 && a.listed[event.Enc.InstanceID.V] && current == 0 && (state == zoneOutside || state == zoneOutsideInferred) {
				current = event.Enc.InstanceID.V
			}
			if event.Kind != model.ZoneChange || event.Zone == nil {
				continue
			}
			zone = [2]int64{event.Offset, event.Len}
			next := event.Zone.InstanceID
			// Inside a listed instance, an id instances.json does not list is
			// outside even with a difficulty, as in fights.Build.
			exits := a.listed[current] && !a.listed[next]
			outdoor := next == 0 || event.Zone.Difficulty == 0 || next == outside || exits
			if exits {
				outside = next
			}
			if !outdoor {
				current = next
			} else if next != current || state != zoneInstance && state != zoneOutside {
				current = 0 // left; the entered id named again stays inside
			}
			switch {
			case !outdoor:
				zones, entered, enteredID, state = nil, zone, event.Zone.InstanceID, zoneInstance // inside an instance again
			case state == zoneOutside:
				// Repeated outside zones leave the line that set the
				// outside state as it is, as fights.Build does.
			case state == zoneInstance && event.Zone.InstanceID == enteredID:
				// R9d: inside a known zone, a line naming the entered
				// instance again (difficulty 0 included) stays inside, as
				// fights.Build does (fights.go:603-610), so the line that
				// entered stays the context; the real exit comes later.
			case event.Zone.InstanceID == 0:
				zones, state = [][2]int64{zone}, zoneOutside
			case state == zoneInstance:
				zones, state = [][2]int64{entered, zone}, zoneOutside
			case state == zoneInferred, state == zoneOutsideInferred:
				zones, state = nil, zoneOutsideInferred
			default:
				zones, state = nil, zoneOpenWorld // an outdoor instance, read inside
			}
		}
		if ctx.Err() != nil {
			return "", ErrBudget
		}
		if report.ReadError != nil {
			return "", ErrTransfer
		}
	}
	start, length := a.offset, a.length
	// R9c: after a zone exit, skip the gap only where the source cleared
	// preparation as the previous run ended. fights.go:360 computes
	// resetPrep := cut || instance != 0 && difficulty != 0 for the instance
	// being left (before pendingExit is normalized); :381-391 return early for
	// an uninitialized run, then clear and record that decision
	// (Run.PrepReset); the engine passes it as a.gapReset. After a
	// difficulty-0 run the source keeps a flask drunk outside for the next
	// pull, so the copy keeps the exit context and the whole gap (K's layout).
	if state == zoneOutsideInferred || state == zoneOutside && a.gapReset {
		if a.first < a.offset || a.first >= a.offset+a.length {
			return "", ErrIntegrity
		}
		start = a.first
		var report logfmt.ParseReport
		for event := range logfmt.Decode(contextReader{ctx, io.NewSectionReader(f, a.offset, a.first-a.offset)}, &report) {
			inside := event.Kind == model.ZoneChange && event.Zone != nil && event.Zone.InstanceID != 0 && event.Zone.Difficulty != 0 && event.Zone.InstanceID != outside
			if event.Kind == model.Header || inside {
				start = a.offset + event.Offset
				break
			}
		}
		if ctx.Err() != nil {
			return "", ErrBudget
		}
		if report.ReadError != nil {
			return "", ErrTransfer
		}
		length -= start - a.offset
	}
	prefix := [][2]int64{{headerOffset, headerLength}}
	prefix = append(prefix, zones...)
	var prefixLength int64
	for _, part := range prefix {
		prefixLength += part[1]
	}
	if prefixLength > maxRawBytes-length {
		return "", ErrParseBudget
	}
	path := filepath.Join(dir, "night.log")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", ErrLocal
	}
	defer out.Close()
	w := &budgetWriter{ctx: ctx, w: out, left: maxRawBytes}
	for _, part := range prefix {
		if part[1] == 0 {
			continue
		}
		n, err := io.Copy(w, io.NewSectionReader(f, part[0], part[1]))
		if err != nil {
			return "", err
		}
		if n != part[1] {
			return "", ErrTransfer
		}
	}
	n, err := io.Copy(w, io.NewSectionReader(f, start, length))
	if err != nil {
		return "", err
	}
	if n != length {
		return "", ErrTransfer
	}
	if err := out.Close(); err != nil {
		return "", ErrLocal
	}
	return path, nil
}
