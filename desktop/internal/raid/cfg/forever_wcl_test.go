package cfg_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The refusal strings, verbatim from the shared contract the site's mirror
// reader quotes next to its reason codes.
const (
	fileSourceRefusal = "source: expected Forever Logs or Warcraft Logs attribution"
	wclDamageRefusal  = "source.filters.damageMode: expected all-enemies"
	flDamageRefusal   = "source.filters.damageMode: expected standard"
	wclBossRefusal    = ".source: expected warcraftlogs in a Warcraft Logs file"
)

// wclFile turns the synthetic Forever Logs snapshot into a Warcraft Logs one:
// the Warcraft Logs file attribution, the all-enemies damage mode and every
// boss naming warcraftlogs.
func wclFile(v map[string]any) {
	src := v["source"].(map[string]any)
	src["name"] = "Warcraft Logs"
	src["url"] = "https://forever.warcraftlogs.com/"
	src["filters"].(map[string]any)["damageMode"] = "all-enemies"
	for i := range v["bosses"].([]any) {
		foreverBoss(v, i)["source"] = "warcraftlogs"
	}
}

// A Warcraft Logs file loads with the Warcraft Logs attribution pair, any
// https://forever.warcraftlogs.com/ path included, and every boss and cell
// keeps its warcraftlogs attribution.
func TestForeverWarcraftLogsFileAccepted(t *testing.T) {
	t.Parallel()
	for _, url := range []string{
		"https://forever.warcraftlogs.com",
		"https://forever.warcraftlogs.com/",
		"https://forever.warcraftlogs.com/zone/statistics/1",
	} {
		t.Run(url, func(t *testing.T) {
			c, err := foreverEdit(t, func(v map[string]any) {
				wclFile(v)
				v["source"].(map[string]any)["url"] = url
			})
			if err != nil {
				t.Fatalf("Warcraft Logs file refused: %v", err)
			}
			if c.Forever.Source.Name != "Warcraft Logs" || c.Forever.Source.URL != url {
				t.Fatalf("source = %+v", c.Forever.Source)
			}
			for _, boss := range []int64{42, 43, 44} {
				if got := c.ForeverSource(boss); got != cfg.ForeverSourceWarcraftLogs {
					t.Fatalf("ForeverSource(%d) = %q", boss, got)
				}
			}
			cell, date, ok := c.ForeverCell(3062, "WARRIOR.fury", "dps")
			if !ok || cell.BossID != 42 || cell.Median != 200 || date != "2026-01-02" {
				t.Fatalf("cell=%+v date=%q ok=%v", cell, date, ok)
			}
		})
	}
}

// The file attribution is a pair: Warcraft Logs only with a
// https://forever.warcraftlogs.com URL, Forever Logs only with a
// https://foreverlogs.gg URL. Any other URL, a crossed pair, or another name
// is refused with the one file-source string.
func TestForeverWarcraftLogsFileWrongURLRefused(t *testing.T) {
	t.Parallel()
	for name, url := range map[string]string{
		"www host":        "https://www.warcraftlogs.com/",
		"classic host":    "https://classic.warcraftlogs.com/",
		"bare host":       "https://warcraftlogs.com/",
		"http":            "http://forever.warcraftlogs.com/",
		"suffix host":     "https://forever.warcraftlogs.com.example/",
		"no slash":        "https://forever.warcraftlogs.comx",
		"user info":       "https://forever.warcraftlogs.com@example.com/",
		"case":            "https://Forever.WarcraftLogs.com/",
		"leading space":   " https://forever.warcraftlogs.com/",
		"forever logs":    "https://foreverlogs.gg/statistics",
		"forever logs gg": "https://foreverlogs.gg",
		"empty":           "",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) {
				wclFile(v)
				v["source"].(map[string]any)["url"] = url
			})
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), fileSourceRefusal) {
				t.Fatalf("url %q: %v", url, err)
			}
		})
	}
	for name, src := range map[string][2]string{
		"forever logs name, wcl url": {"Forever Logs", "https://forever.warcraftlogs.com/"},
		"lower case name":            {"warcraft logs", "https://forever.warcraftlogs.com/"},
		"short name":                 {"WCL", "https://forever.warcraftlogs.com/"},
		"spaced name":                {"Warcraft Logs ", "https://forever.warcraftlogs.com/"},
		"other name":                 {"Guild", "https://forever.warcraftlogs.com/"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) {
				wclFile(v)
				v["source"].(map[string]any)["name"] = src[0]
				v["source"].(map[string]any)["url"] = src[1]
			})
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), fileSourceRefusal) {
				t.Fatalf("source %q: %v", src, err)
			}
		})
	}
}

// In a Warcraft Logs file every boss names warcraftlogs: an absent source
// (which reads as foreverlogs) or an explicit foreverlogs boss is refused at
// the first such boss, so a Warcraft Logs file can never write the
// forever-logs label.
func TestForeverWarcraftLogsFileBossSources(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		first  int
		change func(map[string]any)
	}{
		{"absent first", 0, func(v map[string]any) { delete(foreverBoss(v, 0), "source") }},
		{"absent last", 2, func(v map[string]any) { delete(foreverBoss(v, 2), "source") }},
		{"absent all", 0, func(v map[string]any) {
			for i := 0; i < 3; i++ {
				delete(foreverBoss(v, i), "source")
			}
		}},
		{"foreverlogs middle", 1, func(v map[string]any) { foreverBoss(v, 1)["source"] = "foreverlogs" }},
		{"foreverlogs last", 2, func(v map[string]any) { foreverBoss(v, 2)["source"] = "foreverlogs" }},
		{"foreverlogs all", 0, func(v map[string]any) {
			for i := 0; i < 3; i++ {
				foreverBoss(v, i)["source"] = "foreverlogs"
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) { wclFile(v); tc.change(v) })
			want := fmt.Sprintf("bosses[%d]%s", tc.first, wclBossRefusal)
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), want) {
				t.Fatalf("want %q, got %v", want, err)
			}
		})
	}
	// The value check comes first: an unknown value keeps its own refusal,
	// an explicit "" its empty-field refusal.
	got, err := foreverEdit(t, func(v map[string]any) { wclFile(v); foreverBoss(v, 1)["source"] = "guild" })
	if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "bosses[1].source: expected warcraftlogs or foreverlogs") {
		t.Fatalf("unknown boss source: %v", err)
	}
	got, err = foreverEdit(t, func(v map[string]any) { wclFile(v); foreverBoss(v, 0)["source"] = "" })
	if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "bosses[0].source: cannot be empty") {
		t.Fatalf("empty boss source: %v", err)
	}
	// An empty Warcraft Logs file (no bosses, no cells) is refused. It once
	// had nothing to refuse here, but stored as the cache it would silently
	// drop every outside comparison, so the loader now refuses it and the app
	// keeps the file it has (TestForeverWarcraftLogsFileEmptyRefused).
	got, err = foreverEdit(t, func(v map[string]any) { wclFile(v); v["bosses"] = []any{}; v["cells"] = []any{} })
	if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), "bosses: a Warcraft Logs file needs at least one boss") {
		t.Fatalf("empty Warcraft Logs file admitted: %v", err)
	}
}

// jsonNull marks a damageMode written as JSON null (nil means the key is absent).
type jsonNull struct{}

// damageMode pairs with the attribution: a Forever Logs file states
// "standard", a Warcraft Logs file "all-enemies"; each cross pairing and any
// other value is refused with the file's own expected value (absent and null
// are refused earlier by the schema check). The attribution wins over the mode.
func TestForeverDamageModePairsWithSource(t *testing.T) {
	t.Parallel()
	mode := func(v map[string]any, m any) {
		f := v["source"].(map[string]any)["filters"].(map[string]any)
		switch m.(type) {
		case nil:
			delete(f, "damageMode")
		case jsonNull:
			f["damageMode"] = nil
		default:
			f["damageMode"] = m
		}
	}
	for _, tc := range []struct {
		name string
		wcl  bool
		mode any
		want string
	}{
		{"wcl standard", true, "standard", wclDamageRefusal},
		{"wcl all", true, "all", wclDamageRefusal},
		{"wcl case", true, "All-Enemies", wclDamageRefusal},
		{"wcl empty", true, "", wclDamageRefusal},
		{"wcl absent", true, nil, "$.source.filters.damageMode is required"},
		{"wcl null", true, jsonNull{}, "$.source.filters.damageMode cannot be null"},
		{"fl all-enemies", false, "all-enemies", flDamageRefusal},
		{"fl empty", false, "", flDamageRefusal},
		{"fl unknown", false, "all", flDamageRefusal},
		{"fl absent", false, nil, "$.source.filters.damageMode is required"},
		{"fl null", false, jsonNull{}, "$.source.filters.damageMode cannot be null"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) {
				if tc.wcl {
					wclFile(v)
				}
				mode(v, tc.mode)
			})
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
	// The attribution is checked first: a cross pair names it whatever the
	// damage mode says.
	for _, m := range []string{"all-enemies", "standard", "other"} {
		for _, wcl := range []bool{true, false} {
			got, err := foreverEdit(t, func(v map[string]any) {
				if wcl {
					wclFile(v)
					v["source"].(map[string]any)["url"] = "https://foreverlogs.gg/"
				} else {
					v["source"].(map[string]any)["url"] = "https://forever.warcraftlogs.com/"
				}
				mode(v, m)
			})
			if got != nil || err == nil || !strings.Contains(err.Error(), fileSourceRefusal) {
				t.Fatalf("cross pair (wcl name %v, mode %q): %v", wcl, m, err)
			}
		}
	}
	var got *cfg.Config
	var err error
	// The damage mode is checked before the bosses.
	got, err = foreverEdit(t, func(v map[string]any) {
		wclFile(v)
		mode(v, "standard")
		delete(foreverBoss(v, 0), "source")
	})
	if got != nil || !strings.Contains(err.Error(), wclDamageRefusal) {
		t.Fatalf("damage mode before bosses: %v", err)
	}
}

// The Forever Logs file stays accepted (the rollback path) with absent
// or foreverlogs bosses. A warcraftlogs boss in it is refused
// (TestForeverForeverLogsFileRefusesWarcraftLogsBoss).
func TestForeverForeverLogsFileStillAccepted(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(map[string]any){
		"as shipped":       func(map[string]any) {},
		"foreverlogs boss": func(v map[string]any) { foreverBoss(v, 0)["source"] = "foreverlogs" },
		"bare host":        func(v map[string]any) { v["source"].(map[string]any)["url"] = "https://foreverlogs.gg" },
	} {
		t.Run(name, func(t *testing.T) {
			c, err := foreverEdit(t, change)
			if err != nil || c.Forever.Source.Name != "Forever Logs" {
				t.Fatalf("Forever Logs file refused: %v", err)
			}
		})
	}
	for name, url := range map[string]string{
		"other host": "https://foreverlogs.gg.example/",
		"http":       "http://foreverlogs.gg/",
		"no slash":   "https://foreverlogs.ggx",
		"wcl url":    "https://forever.warcraftlogs.com/",
	} {
		t.Run("refused "+name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) { v["source"].(map[string]any)["url"] = url })
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) || !strings.Contains(err.Error(), fileSourceRefusal) {
				t.Fatalf("url %q: %v", url, err)
			}
		})
	}
}

// A Warcraft Logs file loosens nothing else: every other snapshot check still
// applies (threshold refusal, damage mode, bosses, cells).
func TestForeverWarcraftLogsFileKeepsEveryCheck(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(map[string]any){
		"snapshot threshold":  func(v map[string]any) { v["min_entries"] = 15 },
		"duplicate encounter": func(v map[string]any) { foreverBoss(v, 2)["encounterId"] = 3062 },
		"negative median":     func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["median"] = -1 },
		"unknown boss cell":   func(v map[string]any) { v["cells"].([]any)[0].(map[string]any)["bossId"] = 999 },
		"empty boss source":   func(v map[string]any) { foreverBoss(v, 0)["source"] = "" },
		"version date":        func(v map[string]any) { v["version"] = "2026-01-03.1" },
	} {
		t.Run(name, func(t *testing.T) {
			got, err := foreverEdit(t, func(v map[string]any) { wclFile(v); change(v) })
			if got != nil || !errors.Is(err, cfg.ErrForeverBaseline) {
				t.Fatalf("Warcraft Logs file loosened %s: %v", name, err)
			}
		})
	}
}

// source.how is free text: the loader neither inspects nor rewrites it, for
// either provider (A2 spells the damage-mode outcome into it).
func TestForeverSourceHowCarriedThrough(t *testing.T) {
	t.Parallel()
	how := "  all enemies; overkill excluded, enemy-shield absorbs removed (D5/D6)\n\t\"quoted\" \u00e9\u062f 100%  "
	for _, wcl := range []bool{true, false} {
		got, err := foreverEdit(t, func(v map[string]any) {
			if wcl {
				wclFile(v)
			}
			v["source"].(map[string]any)["how"] = how
		})
		if err != nil {
			t.Fatalf("wcl %v: %v", wcl, err)
		}
		if got.Forever == nil || got.Forever.Source.How != how {
			t.Fatalf("wcl %v: how rewritten: %q", wcl, got.Forever.Source.How)
		}
	}
}
