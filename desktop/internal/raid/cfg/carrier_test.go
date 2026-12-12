package cfg_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func carrierHitsMechanic(grace, linger int64, capAt *int64) cfg.Mechanic {
	return cfg.Mechanic{ID: "synthetic-carrier", Charge: cfg.ChargeCarrier, CarrierAura: 501, CarrierSpellIDs: []int64{502}, GraceMs: &grace, LingerMs: &linger, MaxChargePerApplication: capAt}
}

func markEvent(at int64, who string, k model.Kind) model.Event {
	return model.Event{TimeMs: at, Kind: k, SpellID: 501, Src: model.Actor{ID: "boss"}, Dst: model.Actor{ID: who}}
}

func splashEvent(at int64, src, dst string) model.Event {
	return model.Event{TimeMs: at, Kind: model.Damage, SpellID: 502, Src: model.Actor{ID: src}, Dst: model.Actor{ID: dst}, Amount: model.Some(100)}
}

type hitWant struct {
	own            bool
	carrier        string
	grace, charged bool
}

func carrierHitsOf(events []model.Event, m cfg.Mechanic, snapshot ...model.Combatant) []hitWant {
	players := map[string]bool{"a": true, "b": true, "c": true}
	owners := map[string]string{"pet": "a"}
	var out []hitWant
	for _, h := range cfg.CarrierHits(events, m, players, owners, snapshot) {
		out = append(out, hitWant{h.Own, h.Carrier, h.AfterGrace, h.Charged})
	}
	return out
}

// E1b attribution: own hit free, splash charged to its holding source (pets
// to their owners) and never to another holder in its place (no fallback, so
// an absent, unheld or boss source charges nobody), a dead carrier's
// application ends, grace, linger and the per-application cap.
func TestCarrierHits(t *testing.T) {
	t.Parallel()
	one := int64(1)
	for _, tc := range []struct {
		name   string
		m      cfg.Mechanic
		events []model.Event
		want   []hitWant
	}{
		{"own", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "boss", "a")}, []hitWant{{own: true}}},
		{"own_self_source", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "a")}, []hitWant{{own: true}}},
		{"boss_source_no_fallback", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "boss", "b")}, []hitWant{{}}},
		{"empty_source_no_fallback", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "", "b")}, []hitWant{{}}},
		{"holder_source", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
		{"cross_holder", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), markEvent(1000, "b", model.AuraApplied), splashEvent(2000, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
		{"dead_carrier", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), {TimeMs: 1500, Kind: model.UnitDied, Dst: model.Actor{ID: "a"}, DiedFlag: model.Some(0)}, splashEvent(2000, "a", "b")}, []hitWant{{}}},
		{"holding_source_first", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), markEvent(1000, "b", model.AuraApplied), splashEvent(2000, "b", "c")}, []hitWant{{carrier: "b", grace: true, charged: true}}},
		{"pet_source", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), markEvent(1000, "b", model.AuraApplied), splashEvent(2000, "pet", "c")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
		{"ambiguous", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), markEvent(1000, "b", model.AuraApplied), splashEvent(2000, "boss", "c")}, []hitWant{{}}},
		{"unheld", carrierHitsMechanic(0, 0, nil), []model.Event{splashEvent(2000, "boss", "c")}, []hitWant{{}}},
		{"within_grace", carrierHitsMechanic(3000, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(3999, "a", "b"), splashEvent(4000, "a", "b")}, []hitWant{{carrier: "a"}, {carrier: "a", grace: true, charged: true}}},
		{"removed", carrierHitsMechanic(0, 100, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), markEvent(1900, "a", model.AuraRemoved), splashEvent(2000, "a", "b"), splashEvent(2001, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}, {}}},
		{"held_no_linger", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), markEvent(1900, "a", model.AuraRemoved), splashEvent(1901, "a", "b")}, []hitWant{{}}},
		{"cap", carrierHitsMechanic(0, 0, &one), []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "b"), splashEvent(2100, "a", "c"), markEvent(3000, "a", model.AuraRemoved), markEvent(4000, "a", model.AuraApplied), splashEvent(4100, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}, {carrier: "a", grace: true}, {carrier: "a", grace: true, charged: true}}},
		{"dead_victim_uses_no_cap", carrierHitsMechanic(0, 0, &one), []model.Event{markEvent(1000, "a", model.AuraApplied), {TimeMs: 1500, Kind: model.UnitDied, Dst: model.Actor{ID: "b"}, DiedFlag: model.Some(0)}, splashEvent(2000, "a", "b"), splashEvent(2100, "a", "c")}, []hitWant{{}, {carrier: "a", grace: true, charged: true}}},
		{"resurrected_victim", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), {TimeMs: 1500, Kind: model.UnitDied, Dst: model.Actor{ID: "b"}, DiedFlag: model.Some(0)}, {TimeMs: 1800, Kind: model.Resurrect, Dst: model.Actor{ID: "b"}}, splashEvent(2000, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
		{"melee_ignored", carrierHitsMechanic(0, 0, nil), []model.Event{markEvent(1000, "a", model.AuraApplied), {TimeMs: 2000, Kind: model.Damage, SpellID: 502, Stream: model.SwingSource, Src: model.Actor{ID: "boss"}, Dst: model.Actor{ID: "b"}}}, nil},
		{"not_carrier", cfg.Mechanic{ID: "x"}, []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "boss", "b")}, nil},
	} {
		got := carrierHitsOf(tc.events, tc.m)
		if len(got) != len(tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%s[%d]: got %+v, want %+v", tc.name, i, got[i], tc.want[i])
			}
		}
	}
}

// Movement locks: no charge while the carrier or the victim is locked or
// within LockAfterMs of the lock's removal; a charge resumes after it.
func TestCarrierHitsLocks(t *testing.T) {
	t.Parallel()
	m := carrierHitsMechanic(0, 0, nil)
	after := int64(500)
	m.LockAuras, m.LockAfterMs = []int64{777}, &after
	lock := func(at int64, who string, k model.Kind) model.Event {
		return model.Event{TimeMs: at, Kind: k, SpellID: 777, Src: model.Actor{ID: "boss"}, Dst: model.Actor{ID: who}}
	}
	for _, tc := range []struct {
		name   string
		events []model.Event
		want   []hitWant
	}{
		{"carrier_locked", []model.Event{markEvent(1000, "a", model.AuraApplied), lock(1500, "a", model.AuraApplied), splashEvent(2000, "a", "b")}, []hitWant{{}}},
		{"victim_locked", []model.Event{markEvent(1000, "a", model.AuraApplied), lock(1500, "b", model.AuraApplied), splashEvent(2000, "a", "b")}, []hitWant{{}}},
		{"within_after", []model.Event{markEvent(1000, "a", model.AuraApplied), lock(1500, "a", model.AuraApplied), lock(1800, "a", model.AuraRemoved), splashEvent(2300, "a", "b")}, []hitWant{{}}},
		{"after_lock", []model.Event{markEvent(1000, "a", model.AuraApplied), lock(1500, "a", model.AuraApplied), lock(1800, "a", model.AuraRemoved), splashEvent(2301, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
		{"other_locked", []model.Event{markEvent(1000, "a", model.AuraApplied), lock(1500, "c", model.AuraApplied), splashEvent(2000, "a", "b")}, []hitWant{{carrier: "a", grace: true, charged: true}}},
	} {
		got := carrierHitsOf(tc.events, m)
		if len(got) != len(tc.want) || (len(got) > 0 && got[0] != tc.want[0]) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

// A lock known from a REFRESH or the pull-start snapshot locks too.
func TestCarrierHitsLockEvidence(t *testing.T) {
	t.Parallel()
	m := carrierHitsMechanic(0, 0, nil)
	after := int64(500)
	m.LockAuras, m.LockAfterMs = []int64{777}, &after
	refresh := func(who string) model.Event {
		return model.Event{TimeMs: 1500, Kind: model.AuraRefresh, SpellID: 777, Src: model.Actor{ID: "boss"}, Dst: model.Actor{ID: who}}
	}
	held := func(who string) model.Combatant {
		return model.Combatant{PlayerID: who, Auras: []model.Aura{{SpellID: 777}}}
	}
	charged := []hitWant{{carrier: "a", grace: true, charged: true}}
	for _, tc := range []struct {
		name   string
		events []model.Event
		snap   []model.Combatant
		want   []hitWant
	}{
		{"carrier_refresh", []model.Event{markEvent(1000, "a", model.AuraApplied), refresh("a"), splashEvent(2000, "a", "b")}, nil, []hitWant{{}}},
		{"victim_refresh", []model.Event{markEvent(1000, "a", model.AuraApplied), refresh("b"), splashEvent(2000, "a", "b")}, nil, []hitWant{{}}},
		{"other_refresh", []model.Event{markEvent(1000, "a", model.AuraApplied), refresh("c"), splashEvent(2000, "a", "b")}, nil, charged},
		{"carrier_snapshot", []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "b")}, []model.Combatant{held("a")}, []hitWant{{}}},
		{"victim_snapshot", []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "b")}, []model.Combatant{held("b")}, []hitWant{{}}},
		{"other_snapshot", []model.Event{markEvent(1000, "a", model.AuraApplied), splashEvent(2000, "a", "b")}, []model.Combatant{held("c")}, charged},
	} {
		got := carrierHitsOf(tc.events, m, tc.snap...)
		if len(got) != len(tc.want) || (len(got) > 0 && got[0] != tc.want[0]) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
