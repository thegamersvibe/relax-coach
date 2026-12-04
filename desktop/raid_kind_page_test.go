package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"fmt"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func raidKindLog(t *testing.T, instance int64, boss bool, members int) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	if instance != 0 {
		write(0, "ZONE_CHANGE", fixture.Number(instance), fixture.Text("Synthetic Instance"), fixture.Number(1))
	}
	if boss {
		write(time.Second, "ENCOUNTER_START", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(int64(members)), fixture.Number(instance))
	}
	npc := model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Name: "Synthetic Construct", Flags: 0xa48}
	damage := func(delta time.Duration, src, dst model.Actor) {
		fields := append(fixture.Actor(src), fixture.Actor(dst)...)
		fields = append(fields, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{100, 100, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(v))
		}
		write(delta, "SWING_DAMAGE_LANDED", fields...)
	}
	for i := 0; i < members; i++ {
		p := admissionReviewActor(i)
		damage(time.Duration(i+2)*time.Second, p, npc)
		damage(time.Duration(i+2)*time.Second+time.Millisecond, npc, p)
	}
	if boss {
		write(61*time.Second, "ENCOUNTER_END", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(int64(members)), fixture.Number(1), fixture.Number(60000))
	}
	if instance != 0 {
		write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	}
	return raw.Bytes()
}

func TestRaidPageUsesRunKind(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		instance int64
		boss     bool
		members  int
		kind     model.RunKind
		label    string
	}{
		{"unlisted", 99, false, 7, model.RunUnknown, "Unlisted instance run"},
		{"no-zone", 0, false, 7, model.RunUnknown, "Unlisted instance run"},
		{"dungeon", 329, false, 7, model.RunDungeon, "Dungeon run"},
		{"raid", 99, true, 10, model.RunRaid, "Raids"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := raidKindLog(t, tc.instance, tc.boss, tc.members)
			var parsed logfmt.ParseReport
			var events []model.Event
			for e := range logfmt.Decode(bytes.NewReader(raw), &parsed) {
				events = append(events, e)
				if tc.instance == 0 && e.Kind == model.ZoneChange {
					t.Fatal("no-zone control contains a zone event")
				}
			}
			if parsed.ReadError != nil || len(parsed.Skipped) != 0 {
				t.Fatalf("invalid generated log: read=%v skipped=%v", parsed.ReadError, parsed.Skipped)
			}
			built, err := fights.Build(events, admissionReviewParams(c, true))
			if err != nil || len(built.Runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(built.Runs), err)
			}
			r := built.Runs[0]
			if r.Kind != tc.kind || len(r.Fights) != 1 || r.Fights[0].ObservedGroupSize != tc.members {
				t.Fatalf("fixture kind=%d fights=%d", r.Kind, len(r.Fights))
			}
			page, err := buildRaidPage(r, parsed, nil, c)
			if err != nil {
				t.Fatal(err)
			}
			pages, err := readRaidPages(bytes.NewReader(raw), nil, c)
			if err != nil || len(pages) != 1 {
				t.Fatalf("pages=%d err=%v", len(pages), err)
			}
			for _, p := range []raidPageModel{page, pages[0]} {
				rows := 0
				for _, group := range [][]raidPlayerView{p.Ranked, p.Provisional, p.Unscored} {
					for _, player := range group {
						rows += len(player.Fights)
						if !tc.boss && player.Rank != "" {
							t.Error("non-raid player has a rank")
						}
					}
				}
				if p.Players != tc.members || rows != tc.members {
					t.Errorf("admitted evidence hidden: players=%d rows=%d want=%d", p.Players, rows, tc.members)
				}
				body, err := renderRaidBody(p)
				if err != nil {
					t.Fatal(err)
				}
				screen, err := renderRaidScreen(raidScreen{Page: &p, Nights: []raidNightChoice{{Index: 0, Label: fmt.Sprintf("%s — %s", p.Title, p.Date)}}})
				if err != nil {
					t.Fatal(err)
				}
				if tc.boss {
					for _, want := range []string{"<h2>Raids</h2>", "<h3>Raids &gt; <bdi>Unlisted instance 99</bdi>, 1 Jan 2026</h3>", "Scoring " + c.Scoring.Version + " · Baseline: same role, same fight (first raid, no history)"} {
						if !strings.Contains(screen, want) {
							t.Errorf("raid control changed: missing %q", want)
						}
					}
				} else {
					if !strings.Contains(body, "<h3>"+tc.label+"</h3>") || !strings.Contains(screen, "<h2>"+tc.label+"</h2>") {
						t.Errorf("non-raid header must be %q", tc.label)
					}
					// Inspect all text nodes, including breadcrumb, hidden details and
					// headings. DOM identifiers are not user-visible raid labels.
					text := html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(screen, " "))
					if regexp.MustCompile(`(?i)\braids?\b`).MatchString(text) {
						t.Error("non-raid page contains a raid label")
					}
					if strings.Contains(screen, "first raid") {
						t.Error("non-raid page contains first-raid history")
					}
					if !strings.Contains(screen, "<h3>Scored — no ranks</h3>") {
						t.Error("non-raid score section suggests a ranking")
					}
				}
				// Mutants inherit the CI export path. Never replace the good UI
				// fixture with a page this test just rejected.
				if out := os.Getenv("NATIVE_HTML_OUT"); out != "" && !t.Failed() {
					if err := os.WriteFile(out+".raid-kind-"+tc.name, []byte(screen), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}
