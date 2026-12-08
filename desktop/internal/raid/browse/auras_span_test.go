package browse

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func TestAurasServerDurationAndRetainedSpan(t *testing.T) {
	n, f := auraFixture()
	f.DurationMs = model.Some(9000)
	f.Events = []model.Event{auraEvent(2000, model.AuraApplied, n.Players[0], 1), auraEvent(13050, model.AuraRemoved, n.Players[0], 1)}
	out, err := (Auras{}).Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	v := out[0].Value
	if v["durationMs"] != int64(9000) || v["spanMs"] != int64(12050) {
		t.Fatalf("server duration changed or retained span lost: %v", v)
	}
	f.DurationMs = model.Opt{}
	out, err = (Auras{}).Write(n, []model.Fight{f})
	if err != nil || out[0].Value["durationMs"] != nil {
		t.Fatal("unknown duration invented", out, err)
	}
	f.DurationMs = model.Some(9000)
	f.Events[1].TimeMs = f.StartMs + 9000 + 60001
	if _, err = (Auras{}).Write(n, []model.Fight{f}); err == nil {
		t.Fatal("broken clock accepted")
	}
	f.Events[1].TimeMs--
	if _, err = (Auras{}).Write(n, []model.Fight{f}); err != nil {
		t.Fatal("exact tail cap rejected", err)
	}
}

func TestAurasSpanDoesNotInventUnobservedEnd(t *testing.T) {
	n, f := auraFixture()
	f.DurationMs = model.Some(10000)
	f.Events = []model.Event{auraEvent(2000, model.AuraApplied, n.Players[0], 1), {TimeMs: 7000, Kind: model.Damage}}
	out, err := (Auras{}).Write(n, []model.Fight{f})
	if err != nil {
		t.Fatal(err)
	}
	if out[0].Value["spanMs"] != int64(6000) {
		t.Fatal("end is not last retained event")
	}
	d, _ := writeAuraTest(t, Auras{}, n, f)
	if d.Players[0].Auras[0].UptimeMs != 5000 {
		t.Fatal("uptime extended beyond evidence", d)
	}
}
