package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// A Hyjal-shaped boss pull (instances.json lists 2981): 20 players,
// difficulty 242, written as the clock log's one-minute pull.
func (l *clockLog) hyjalPull(start, id int64) {
	hit := append(fixture.Actor(l.p), fixture.Actor(l.boss)...)
	hit = append(hit, "900001", fixture.Text("Practice Bolt"), "0x4")
	hit = append(hit, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
	hit = append(hit, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
	swing := append(fixture.Actor(l.boss), fixture.Actor(l.p)...)
	swing = append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
	l.line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "242", "20", "2981")
	l.line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24)})...)
	l.line(start+29000, "SPELL_DAMAGE", hit...)
	l.line(start+30000, "SWING_DAMAGE_LANDED", swing...)
	l.line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "242", "20", "1", "60000")
}

// Review repro (a, b): map 2981 is seen once at difficulty 0, then a new
// header, the Hyjal zone-in at difficulty 242, boss 3337, a legacy graveyard
// exit, and boss 3338 with no zone line back. The night holds both bosses,
// as without the earlier line, its trimmed copy reads back the same, and the
// pipeline publishes it with both.
func TestListedRaidSeenOpenKeepsEncounterReturn(t *testing.T) {
	var nights [][]byte
	for _, seen := range []bool{false, true} {
		t.Run(map[bool]string{false: "never_seen_open", true: "seen_open_before_header"}[seen], func(t *testing.T) {
			l := newClockLog(t)
			if seen {
				l.header(0)
				l.zone(1, 2981, "Hyjal Summit", 0)
			}
			l.header(10000)
			l.zone(10001, 2981, "Hyjal Summit", 242)
			l.hyjalPull(11000, 3337)
			exit := int64(11000 + 60000 + 100)
			l.zone(exit, 0, "Synthetic Graveyard", 0)
			l.hyjalPull(exit+30000, 3338)
			raw := l.b.Bytes()
			checkRunsAndTrims(t, raw, []int64{2})
			built, err := pipeline.Build(bytes.NewReader(raw), nil, rules(t), pipeline.Options{Engine: Version, PackFormats: []int{2}})
			if err != nil {
				t.Fatal(err)
			}
			if len(built) != 1 || built[0].Status != pipeline.StatusPublished || built[0].PackError != "" {
				t.Fatalf("nights=%d, want one published night", len(built))
			}
			var doc struct {
				Fights []struct {
					EncounterID int64 `json:"encounterId"`
				} `json:"fights"`
			}
			if err := json.Unmarshal(built[0].File.Bytes, &doc); err != nil {
				t.Fatal(err)
			}
			var bosses []int64
			for _, f := range doc.Fights {
				if f.EncounterID != 0 {
					bosses = append(bosses, f.EncounterID)
				}
			}
			if len(bosses) != 2 || bosses[0] != 3337 || bosses[1] != 3338 {
				t.Fatalf("published bosses=%v want [3337 3338]", bosses)
			}
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(runs), err)
			}
			nights = append(nights, runs[0].Night.Bytes)
		})
	}
	if len(nights) == 2 {
		var a, b map[string]any
		if json.Unmarshal(nights[0], &a) != nil || json.Unmarshal(nights[1], &b) != nil {
			t.Fatal("night files do not decode")
		}
		if a["nightId"] != b["nightId"] {
			t.Fatal("the earlier difficulty-0 line changed the night id")
		}
	}
}
