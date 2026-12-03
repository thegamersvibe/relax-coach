package main

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

func TestRaidObservedActingKinds(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []model.Kind{model.Heal, model.AuraApplied, model.AuraRefresh, model.CastSuccess, model.CastStart, model.CastFailed, model.Summon, model.Absorb} {
		for _, control := range []string{"member", "outsider", "unaffiliated", "pet", "guardian", "npc", "duplicate", "charmed"} {
			for _, detail := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/detail=%v", kind, control, detail), func(t *testing.T) {
					start, end := modeltest.Encounter(model.Encounter{ID: 424242, GroupSize: 5, InstanceID: model.Some(99), Success: model.Some(1), FightMs: model.Some(60000)}, 100000, 160000)
					es := append([]model.Event{start}, admissionReviewDamage(110000, 5)...)
					actor := admissionReviewActor(5)
					want := 5
					switch control {
					case "member":
						want = 6
					case "charmed":
						actor.Flags = 0x1112
						want = 6
					case "outsider":
						actor.Flags = 0x518
					case "unaffiliated":
						actor.Flags = 0x510
					case "pet":
						actor.ID = "Pet-0-1-99-1-81-00000001"
						actor.Flags = 0x1114
					case "guardian":
						actor.ID = "Creature-0-1-99-1-81-00000002"
						actor.Flags = 0x2114
					case "npc":
						actor.ID = "Creature-0-1-99-1-81-00000003"
					case "duplicate":
						actor = admissionReviewActor(0)
					}
					e := model.Event{Kind: kind, TimeMs: 120000, Src: actor, Dst: admissionReviewActor(0), Amount: model.Some(500)}
					if kind == model.Absorb {
						e.Src = model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Flags: 0xa48}
						e.Caster = actor
					}
					es = append(es, e, e, end)
					result, err := fights.Build(es, admissionReviewParams(c, detail))
					if err != nil || len(result.Runs) != 1 {
						t.Fatalf("runs=%d err=%v", len(result.Runs), err)
					}
					r := result.Runs[0]
					f := r.Fights[0]
					if f.ObservedGroupSize != want {
						t.Errorf("observed=%d want=%d", f.ObservedGroupSize, want)
					}
					if (r.Kind == model.RunRaid) != (want == 6) {
						t.Errorf("kind=%v wantRaid=%v", r.Kind, want == 6)
					}
					if (r.Details[0].UnscoredReason == "unknownInstance") != (want == 5) {
						t.Errorf("reason=%q wantUnknown=%v", r.Details[0].UnscoredReason, want == 5)
					}
					rows := admissionReviewRows(r.Fights, c)[f.ID]
					if (!detail || want == 5) && rows != 0 {
						t.Errorf("excluded rows=%d", rows)
					}
					if detail && want == 6 {
						wantRows := 5 // Admission does not invent a role for buff/cast-only players.
						if kind == model.Heal || kind == model.Absorb {
							wantRows = 6
						}
						if rows != wantRows {
							t.Errorf("admitted rows=%d want=%d", rows, wantRows)
						}
					}
				})
			}
		}
	}
}

// Real log grammar and page boundary; the shield contributor is neither Src nor Dst.
func TestRaidDecodedAbsorbCasterAdmission(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		reported int64
		flags    uint32
		want     int
	}{{5, 0x514, 6}, {6, 0x514, 6}, {5, 0x518, 0}} {
		t.Run(fmt.Sprintf("reported=%d/flags=%#x", tc.reported, tc.flags), func(t *testing.T) {
			var raw bytes.Buffer
			at := time.Date(2026, 1, 1, 20, 0, 0, 0, time.UTC)
			write := func(delta time.Duration, event string, fields ...fixture.Field) {
				t.Helper()
				if err := fixture.Write(&raw, at.Add(delta), 4, event, fields...); err != nil {
					t.Fatal(err)
				}
			}
			write(0, "ZONE_CHANGE", fixture.Number(99), fixture.Text("Synthetic Instance"), fixture.Number(1))
			write(time.Second, "ENCOUNTER_START", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(tc.reported), fixture.Number(99))
			npc := model.Actor{ID: "Creature-0-1-99-1-424242-00000001", Name: "Synthetic Construct", Flags: 0xa48}
			damage := func(delta time.Duration, src, dst model.Actor) {
				f := append(fixture.Actor(src), fixture.Actor(dst)...)
				f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
				for _, n := range []int64{100, 100, -1, 1, 0, 0, 0, 0, 0, 0} {
					f = append(f, fixture.Number(n))
				}
				write(delta, "SWING_DAMAGE_LANDED", f...)
			}
			for i := 0; i < 5; i++ {
				p := admissionReviewActor(i)
				damage(time.Duration(i+2)*time.Second, p, npc)
				damage(time.Duration(i+2)*time.Second+time.Millisecond, npc, p)
			}
			caster := admissionReviewActor(5)
			caster.Flags = tc.flags
			fields := append(fixture.Actor(npc), fixture.Actor(admissionReviewActor(0))...)
			fields = append(fields, fixture.Actor(caster)...)
			fields = append(fields, fixture.Number(17), fixture.Text("Synthetic Shield"), fixture.Number(2), fixture.Number(500), fixture.Number(500), fixture.Number(0))
			write(20*time.Second, "SPELL_ABSORBED", fields...)
			write(61*time.Second, "ENCOUNTER_END", fixture.Number(424242), fixture.Text("Synthetic Construct"), fixture.Number(1), fixture.Number(tc.reported), fixture.Number(1), fixture.Number(60000))
			write(70*time.Second, "ZONE_CHANGE", fixture.Number(0), fixture.Text("Synthetic Outside"), fixture.Number(0))
			var report logfmt.ParseReport
			casters := 0
			for e := range logfmt.Decode(bytes.NewReader(raw.Bytes()), &report) {
				if e.Kind == model.Absorb && e.Caster.ID == caster.ID && e.Caster.Flags == tc.flags {
					casters++
				}
			}
			if len(report.Skipped) != 0 || casters != 1 {
				t.Fatalf("fixture skipped=%v casterEvents=%d", report.Skipped, casters)
			}
			pages, err := readRaidPages(bytes.NewReader(raw.Bytes()), nil, c)
			if err != nil || len(pages) != 1 {
				t.Fatalf("pages=%d err=%v", len(pages), err)
			}
			rows := 0
			for _, group := range [][]raidPlayerView{pages[0].Ranked, pages[0].Provisional, pages[0].Unscored} {
				for _, p := range group {
					rows += len(p.Fights)
				}
			}
			if rows != tc.want {
				t.Errorf("scoreRows=%d want=%d", rows, tc.want)
			}
		})
	}
}
