package main

// Generated log grammar only; no recorded player data.
import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// raidPrepClassStore is raidPrepStore with the report's class replaced (the
// store quotes the report body, so its tabs are written as \t).
func raidPrepClassStore(at int64, name, class string) []byte {
	return []byte(strings.Replace(string(raidPrepStore([]int64{at}, []string{name})), `\tMAGE\t`, `\t`+class+`\t`, 1))
}

// raidNightClass is one player's published class in a night file.
func raidNightClass(t *testing.T, night []byte, name string) string {
	t.Helper()
	var doc struct {
		Players map[string]struct{ Class *string }
	}
	if err := json.Unmarshal(night, &doc); err != nil {
		t.Fatalf("night: %v", err)
	}
	if got := doc.Players[name].Class; got != nil {
		return *got
	}
	return ""
}

// Raid run, every spec unknown, Sharepeer takes 37.5% of the boss melee
// damage. The prep class decides the tank class gate before roles settle, so
// the published class and the published role follow one class: prep WARRIOR
// with no class cast is a tank; prep MAGE beside a warrior cast is dps (the
// prep class wins over the cast, as the published class does).
func TestRaidPagePrepClassDecidesShareTank(t *testing.T) {
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	stamp := time.Date(2026, 2, 5, 16, 0, 0, 0, time.UTC).Unix() // the log writes 20:00 at offset +4
	for _, tc := range []struct {
		name      string
		peerSpell int64
		prep      string
		want      string
		night     string // the page's night role: boss two leaves Sharepeer dps
	}{
		{"prep warrior, no cast", 0, "WARRIOR", "tank", "split evenly"},
		{"prep mage, warrior cast", 20569, "MAGE", "dps", "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := raidMeasuredKindLog(t, model.RunRaid, tc.peerSpell)
			save := raidPrepClassStore(stamp, sharePeer.Name, tc.prep)
			pages, err := readRaidPagesSelected(bytes.NewReader(raw), save, c, "", -1, true)
			if err != nil || len(pages) != 1 {
				t.Fatalf("stream read: %v, %d pages", err, len(pages))
			}
			page := pages[0]
			if page.PrepPlayers != 1 {
				t.Fatalf("prep matched %d players, want 1", page.PrepPlayers)
			}
			if got := raidNightClass(t, page.NightFile.Bytes, sharePeer.Name); got != tc.prep {
				t.Fatalf("published class %q, want %q", got, tc.prep)
			}
			roles := raidMeasuredKindNightRoles(t, page.NightFile.Bytes)
			if roles[0][shareTank.Name] != "tank" || roles[0][sharePeer.Name] != tc.want {
				t.Fatalf("boss roles %v, want %s tank beside %s=%q", roles[0], shareTank.Name, sharePeer.Name, tc.want)
			}
			for _, row := range append(append(page.Ranked, page.Provisional...), page.Unscored...) {
				if row.Name == sharePeer.Name && row.Role != tc.night {
					t.Fatalf("page night role %q, want %q", row.Role, tc.night)
				}
			}
		})
	}
}
