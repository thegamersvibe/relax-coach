package raidworker

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// oneHitLog is syntheticLog plus one trash pull of a single 12-damage hit.
func oneHitLog(t *testing.T) []byte {
	t.Helper()
	raw := syntheticLog(t, true, false)
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	foe := model.Actor{ID: "Creature-0-0-0-0-700009-00000009", Name: "Practice Imp", Flags: 0xa48}
	fields := append(fixture.Actor(p), fixture.Actor(foe)...)
	fields = append(fields, "900001", fixture.Text("Practice Bolt"), "0x4")
	fields = append(fields, fixture.Advanced(model.Event{InfoUnit: foe.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	fields = append(fields, "12", "12", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	var hit bytes.Buffer
	if err := fixture.Write(&hit, time.Date(2026, 1, 2, 19, 3, 20, 0, time.UTC), 0, "SPELL_DAMAGE", fields...); err != nil {
		t.Fatal(err)
	}
	last := bytes.LastIndexByte(bytes.TrimRight(raw, "\r\n"), '\n') + 1
	return append(append(append([]byte{}, raw[:last]...), hit.Bytes()...), raw[last:]...)
}

// The night of 23 Dec 2026: one zero-length trash pull refused the whole pack
// (pack_build_failed). The score job publishes it.
func TestScorePublishesNightWithOneHitPull(t *testing.T) {
	raw := oneHitLog(t)
	f := newFakeSite(t, raw)
	z := withScore(f, 1)
	z.publishEnabled = true
	z.stored = storedNight(t, raw)
	var out bytes.Buffer
	s, err := Run(context.Background(), scoreConfig(t, f, ScorePublish), &out)
	if err != nil || s.Score.Published != 1 {
		t.Fatalf("err=%v score=%+v notes=%+v", err, s.Score, s.PackNotes)
	}
	if len(s.PackNotes) != 0 || strings.Contains(out.String(), "SampleA") {
		t.Fatalf("log %s", out.String())
	}
}

// A refused pack logs its reason text beside pack_build_failed, on the score
// and the merge path, and never writes it to the state files.
func TestPackRefusalReasonIsLogged(t *testing.T) {
	const reason = "browse: fight span exceeds tail limit"
	refuse := func(r io.ReadSeeker, prep []byte, c cfg.Config, o pipeline.Options) ([]pipeline.Night, error) {
		ns, err := pipeline.Build(r, prep, c, o)
		for i := range ns {
			ns[i].Packs, ns[i].PackError = nil, "Browse pack not built: "+reason+". Night and raw uploads are kept."
		}
		return ns, err
	}
	t.Run("score", func(t *testing.T) {
		raw := syntheticLog(t, true, false)
		f := newFakeSite(t, raw)
		z := withScore(f, 1)
		z.stored = storedNight(t, raw)
		withBuilder(t, refuse)
		var out bytes.Buffer
		s, _ := Run(context.Background(), scoreConfig(t, f, ScoreShadow), &out)
		if len(s.Score.Jobs) != 1 || s.Score.Jobs[0].Code != "pack_build_failed" || !strings.Contains(out.String(), reason) {
			t.Fatalf("log %s", out.String())
		}
	})
	t.Run("merge", func(t *testing.T) {
		f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
		withBuilder(t, refuse)
		c := pipelineMergeConfig(t, f)
		s, err := Run(context.Background(), c, io.Discard)
		requireNothingPublished(t, f, s, err, ErrPackBuild)
		if len(s.PackNotes) != 1 || s.PackNotes[0] != (PackNote{NightID: f.night, Refused: reason}) {
			t.Fatalf("notes %+v", s.PackNotes)
		}
		state, err := os.ReadFile(filepath.Join(c.StateDir, "failures.json"))
		if err != nil || !bytes.Contains(state, []byte("pack_build_failed")) || bytes.Contains(state, []byte("tail limit")) {
			t.Fatalf("state %s %v", state, err)
		}
	})
}

// Every fixed text the pack writer can refuse with is logged as it is, so a new
// one that is missing from packReasons fails here.
func TestPackRefusalKnowsThePackWritersTexts(t *testing.T) {
	const dir = "../raid/browse"
	files, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Activity's own error, which the pack writer wraps.
	written := map[string]bool{"browse: activity timing configuration is unavailable": true}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, file.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if text, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(text, "browse: ") && !strings.Contains(text, "%") {
					written[text] = true
				}
			}
			return true
		})
	}
	if len(written) < 30 {
		t.Fatalf("only %d texts found", len(written))
	}
	for text := range written {
		if got := packRefusal("Browse pack not built: " + text + ". Night and raw uploads are kept."); got != text {
			t.Errorf("%q: %q", text, got)
		}
	}
	for text := range packReasons {
		if !written[text] {
			t.Errorf("%q is no longer written", text)
		}
	}
}

// Only the pack writer's known texts are logged: any other could hold a name,
// a path or a quoted value and is withheld.
func TestPackRefusalTextHoldsNoNames(t *testing.T) {
	wrap := func(s string) string { return "Browse pack not built: " + s + ". Night and raw uploads are kept." }
	for in, want := range map[string]string{
		wrap("browse: measured event outside usable fight clock"):                "browse: measured event outside usable fight clock",
		wrap("browse: tail deaths require site pack format 2"):                   "browse: tail deaths require site pack format 2",
		wrap("browse: bad row for SampleA-TestRealm"):                            packTextWithheld,
		wrap("browse: bad row for \u0633\u0627\u0631\u0629"):                     packTextWithheld,
		wrap("browse: player thrall-Area52 absent"):                              packTextWithheld,
		wrap("browse: invalid player name thrall-Area52"):                        packTextWithheld,
		wrap("browse: site schema violation: auras.thrall-Area52 has no schema"): "browse: site schema violation",
		wrap("browse: \"practice\""):                                             packTextWithheld,
		wrap("open /opt/x: permission denied"):                                   packTextWithheld,
		wrap("browse: " + strings.Repeat("a", 200)):                              packTextWithheld,
		"": packTextWithheld,
	} {
		if got := packRefusal(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
