package logfmt

import (
	"fmt"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Synthetic minimal fields exercise every accepted width, including structural
// events and known pass-throughs. No recorded combat log is needed.
func subeventLine(name string, width int) string {
	f := make([]string, width)
	for i := range f {
		f[i] = "0"
	}
	f[0] = name
	switch name {
	case "COMBAT_LOG_VERSION":
		copy(f[1:], []string{"22", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", "1.2.3.456", "PROJECT_ID", "11"})
	case "COMBATANT_INFO":
		f[1] = "Player-999-FA001ABC"
		f[26], f[28], f[29] = "[]", "[]", "[]"
	case "ENCOUNTER_START", "ENCOUNTER_END", "ZONE_CHANGE", "MAP_CHANGE":
	default:
		f[3], f[7] = "0x0", "0x0"
		if name == "SPELL_ABSORBED" {
			if width == 19 {
				f[11] = "0x0"
			} else {
				f[14] = "0x0"
			}
		}
	}
	return "6/7/2026 08:09:10.1232  " + strings.Join(f, ",") + "\n"
}

func TestDecodeDistinctSubeventForEveryLayout(t *testing.T) {
	seen := make(map[model.Sub]string)
	for name, layout := range formats {
		var sub model.Sub
		for width := range layout.widths {
			t.Run(fmt.Sprintf("%s/%d", name, width), func(t *testing.T) {
				var report ParseReport
				var events []model.Event
				for e := range Decode(strings.NewReader(subeventLine(name, width)), &report) {
					events = append(events, e)
				}
				if len(events) != 1 || len(report.Skipped) != 0 || len(report.UnknownEvents) != 0 {
					t.Fatalf("decode events=%d report=%+v", len(events), report)
				}
				e := events[0]
				if e.Kind != layout.kind || e.Sub == model.SubUnknown {
					t.Fatalf("kind=%v sub=%d, want %v with a known subevent", e.Kind, e.Sub, layout.kind)
				}
				if e.Sub != layout.sub || model.SubName(e.Sub) != name {
					t.Fatalf("sub=%d name=%q, want layout sub=%d name=%q", e.Sub, model.SubName(e.Sub), layout.sub, name)
				}
				if got, want := e.Sub.IsPeriodic(), strings.HasPrefix(name, "SPELL_PERIODIC_"); got != want || e.Periodic != want {
					t.Fatalf("periodic sub=%v field=%v, want %v", got, e.Periodic, want)
				}
				if sub != 0 && e.Sub != sub {
					t.Fatalf("width changed subevent: %d != %d", e.Sub, sub)
				}
				sub = e.Sub
			})
		}
		if sub == 0 {
			t.Errorf("no subevent for %s", name)
			continue
		}
		if prev, duplicate := seen[sub]; duplicate {
			t.Errorf("%s and %s share subevent %d", prev, name, sub)
		}
		seen[sub] = name
	}
	if len(seen) != len(formats) {
		t.Fatalf("distinct subevents=%d, layouts=%d", len(seen), len(formats))
	}
	for i := 0; i <= 255; i++ {
		sub := model.Sub(i)
		if name := model.SubName(sub); name != "" && seen[sub] != name {
			t.Errorf("named subevent %d (%s) has no matching layout", sub, name)
		}
	}
	t.Logf("distinct subevents for all %d layouts", len(seen))
}

func TestDecodeSubeventUsesMatchedLayoutKey(t *testing.T) {
	for name, layout := range formats {
		for width := range layout.widths {
			for _, encoded := range []string{`"` + name + `"`, " " + name + " "} {
				line := strings.Replace(subeventLine(name, width), name, encoded, 1)
				var report ParseReport
				count := 0
				for e := range Decode(strings.NewReader(line), &report) {
					count++
					if e.Sub != layout.sub || model.SubName(e.Sub) != name {
						t.Errorf("accepted %q as %v but sub=%d name=%q", encoded, e.Kind, e.Sub, model.SubName(e.Sub))
					}
				}
				if count != 1 || len(report.Skipped) != 0 || len(report.UnknownEvents) != 0 {
					t.Fatalf("%q width=%d events=%d report=%+v", encoded, width, count, report)
				}
			}
		}
	}
}

func TestDecodeUnknownSubeventDoesNotInheritPrevious(t *testing.T) {
	input := subeventLine("MAP_CHANGE", 7) + "6/7/2026 08:09:10.1232  INVENTED_EVENT,0\n"
	var report ParseReport
	var events []model.Event
	for e := range Decode(strings.NewReader(input), &report) {
		events = append(events, e)
	}
	if len(events) != 2 || events[0].Sub == 0 || events[1].Sub != 0 || events[1].Kind != model.Other {
		t.Fatalf("known pass-through then unknown: %+v", events)
	}
	if report.UnknownEvents["INVENTED_EVENT"] != 1 || len(report.Skipped) != 0 {
		t.Fatalf("unknown accounting: %+v", report)
	}
}
