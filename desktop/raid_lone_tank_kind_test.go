package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// loneTankZoneLog is one boss fight in zone, whose ENCOUNTER_START reports
// bossInstance and a 10-player group. Only the first of three players takes
// the boss's melee, so he is the fight's single tank.
func loneTankZoneLog(t *testing.T, zone, bossInstance int64) []byte {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
	write := func(delta time.Duration, event string, fields ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
			t.Fatal(err)
		}
	}
	write(0, "ZONE_CHANGE", fixture.Number(zone), fixture.Text("Synthetic Instance"), fixture.Number(1))
	write(time.Second, "ENCOUNTER_START", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(10), fixture.Number(bossInstance))
	npc := model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Name: "Synthetic Construct", Flags: 0xa48}
	swing := func(delta time.Duration, src, dst model.Actor) {
		fields := append(fixture.Actor(src), fixture.Actor(dst)...)
		fields = append(fields, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		for _, v := range []int64{100, 100, -1, 1, 0, 0, 0, 0, 0, 0} {
			fields = append(fields, fixture.Number(v))
		}
		write(delta, "SWING_DAMAGE_LANDED", fields...)
	}
	// The lone tank is a warrior (class-spells.json cast): on a raid an unknown
	// spec needs a tank-capable class before the melee share makes a tank.
	write(1500*time.Millisecond, "SPELL_CAST_SUCCESS", append(append(fixture.Actor(admissionReviewActor(0)), fixture.Actor(model.Actor{})...), fixture.Number(20569), fixture.Text("Invented Class Cast"), "0x1")...)
	for s := 0; s < 20; s++ {
		for i := 0; i < 3; i++ {
			swing(time.Duration(2+s*2)*time.Second+time.Duration(i)*time.Millisecond, admissionReviewActor(i), npc)
		}
		swing(time.Duration(2+s*2)*time.Second+10*time.Millisecond, npc, admissionReviewActor(0))
	}
	write(61*time.Second, "ENCOUNTER_END", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
	write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
	return raw.Bytes()
}

// Follow-up ruling (b) with the run label from segmentation: a listed dungeon
// zone whose boss reports an unlisted raid-size instance is a dungeon run, so
// its single tank gets no lone-tank reason, although the fight's own admission
// says raid. An unlisted raid-size zone with the same fight keeps the reason.
func TestRaidPageLoneTankUsesSegmentedRunKind(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		zone int64
		kind model.RunKind
		want string
	}{
		// Ranking still follows main's admission label (raid here), so the
		// coverage reason may remain; only the lone-tank reason is ruled out.
		{"listed-dungeon-zone", 329, model.RunDungeon, ""},
		{"raid-control", 99, model.RunRaid, "no second tank to compare with"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var parsed logfmt.ParseReport
			var events []model.Event
			for e := range logfmt.Decode(bytes.NewReader(loneTankZoneLog(t, tc.zone, 99)), &parsed) {
				events = append(events, e)
			}
			if parsed.ReadError != nil || len(parsed.Skipped) != 0 {
				t.Fatalf("invalid generated log: read=%v skipped=%v", parsed.ReadError, parsed.Skipped)
			}
			built, err := fights.Build(events, admissionReviewParams(c, true))
			if err != nil || len(built.Runs) != 1 {
				t.Fatalf("runs=%d err=%v", len(built.Runs), err)
			}
			r := built.Runs[0]
			if r.Kind != tc.kind || len(r.Fights) != 1 || !r.Fights[0].Boss {
				t.Fatalf("fixture: kind=%d fights=%d", r.Kind, len(r.Fights))
			}
			if k, _ := r.Fights[0].AdmissionKind(c.InstanceKind); k != model.RunRaid {
				t.Fatalf("fixture: fight admission kind=%d, want raid", k)
			}
			page, err := buildRaidPage(r, parsed, nil, c)
			if err != nil {
				t.Fatal(err)
			}
			tank := admissionReviewActor(0).Name
			found := false
			for _, group := range [][]raidPlayerView{page.Ranked, page.Provisional, page.Unscored} {
				for _, p := range group {
					if p.Name != tank {
						continue
					}
					found = true
					if len(p.Fights) != 1 || p.Fights[0].Role != "tank" || p.Score == "not enough data" {
						t.Fatalf("tank row: fights=%d score=%s", len(p.Fights), p.Score)
					}
					lone := p.UnrankedReason == "no second tank to compare with"
					if (tc.want != "" && p.UnrankedReason != tc.want) || (tc.want == "" && lone) {
						t.Fatalf("tank reason=%q, want %q", p.UnrankedReason, tc.want)
					}
					if tc.kind != model.RunRaid && p.Rank != "" {
						t.Fatal("dungeon tank shows a rank")
					}
				}
			}
			if !found {
				t.Fatal("tank row missing")
			}
		})
	}
}
