package main

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestRaidPrepClassChronology(t *testing.T) {
	r := func(class string, stamp int64) model.PrepReport {
		return model.PrepReport{Class: class, Stamped: stamp}
	}
	for _, tc := range []struct {
		name string
		rows []model.PrepReport
		want string
	}{
		{"newest", []model.PrepReport{r("MAGE", 1), r("WARRIOR", 2)}, "WARRIOR"},
		{"newest_reverse", []model.PrepReport{r("WARRIOR", 2), r("MAGE", 1)}, "WARRIOR"},
		{"same_stamp_conflict", []model.PrepReport{r("MAGE", 2), r("WARRIOR", 2)}, ""},
		{"same_stamp_conflict_reverse", []model.PrepReport{r("WARRIOR", 2), r("MAGE", 2)}, ""},
		{"same_stamp_conflict_repeat", []model.PrepReport{r("MAGE", 2), r("WARRIOR", 2), r("MAGE", 2)}, ""},
		{"newer_repairs_conflict", []model.PrepReport{r("MAGE", 2), r("WARRIOR", 2), r("MAGE", 3)}, "MAGE"},
		{"unknown_newest", []model.PrepReport{r("MAGE", 2), r("UNKNOWN", 3)}, "MAGE"},
		{"unknown_only", []model.PrepReport{r("UNKNOWN", 2)}, ""},
		{"duplicate_same_class", []model.PrepReport{r("MAGE", 2), r("MAGE", 2)}, "MAGE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fn := raidPrepClass(map[string][]model.PrepReport{"Synthetic": tc.rows}, identityConfig(t))
			if got := fn("Synthetic"); got != tc.want {
				t.Fatalf("class=%q want=%q", got, tc.want)
			}
			if fn("Absent") != "" {
				t.Fatal("borrowed class")
			}
		})
	}
}
