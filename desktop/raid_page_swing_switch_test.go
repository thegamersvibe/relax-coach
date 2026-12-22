package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// The page passes the tank survival switch it scored with to the Why: while
// the switch is off a tank with boss swings and loaded melee cells for his
// profile gets no swing line on the page.
func TestRaidPageSwingLinesFollowTheSwitch(t *testing.T) {
	if score.MeleeCellsReady {
		t.Skip("switch on: the lines show")
	}
	r := raidPageFixture()
	f := &r.Fights[0]
	tank := f.Players[0]
	if f.Roles[tank.ID] != "tank" {
		t.Fatalf("fixture: %s is %q", tank.Name, f.Roles[tank.ID])
	}
	f.Specs = map[string]string{tank.ID: "WARRIOR.protection"}
	boss := model.Actor{ID: f.BossUnits[0], Name: "Training Colossus"}
	for i := int64(0); i < 4; i++ {
		e := model.Event{TimeMs: f.StartMs + 1000*(i+1), Src: boss, Dst: tank}
		if i < 2 {
			e.Kind, e.Sub, e.MissType = model.Missed, model.SubSwingMissed, "DODGE"
		} else {
			e.Kind, e.Stream, e.Amount = model.Damage, model.SwingLanded, model.Some(100)
		}
		f.Events = append(f.Events, e)
	}
	c := raidPrepConfig(t)
	cells := []map[string]any{}
	for _, m := range []string{"avoided", "crit_crush"} {
		cells = append(cells, map[string]any{"encounterId": f.EncounterID, "profile": "WARRIOR.protection", "metric": m, "median": .3, "kills": 20})
	}
	raw, err := json.Marshal(map[string]any{"schema": 1, "version": "2026-01-01.1",
		"source": map[string]string{"name": "Synthetic cells", "url": "https://example.invalid/melee", "fetchedUtc": "2026-01-01"}, "cells": cells})
	if err != nil {
		t.Fatal(err)
	}
	withCells, err := c.WithMelee(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := withCells.MeleeCell(f.EncounterID, "WARRIOR.protection", "avoided"); !ok {
		t.Fatal("fixture: no melee cell")
	}
	p, err := buildRaidPage(r, logfmt.ParseReport{}, nil, *withCells)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, v := range append(append(append([]pipeline.PlayerView{}, p.Ranked...), p.Provisional...), p.Unscored...) {
		if v.Name != tank.Name {
			continue
		}
		seen = true
		for _, l := range v.Why {
			if strings.Contains(l, "boss swings") || strings.Contains(l, "boss hits") {
				t.Fatalf("switch off, cells loaded: swing line on the page: %q", l)
			}
		}
	}
	if !seen {
		t.Fatal("tank not on the page")
	}
}
