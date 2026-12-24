package cfg_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// Scoring 1.10.5 section 12: the officers' "night" section, {"killsOnly":
// bool}. On, the overlay writes the four values into scoring.json and the
// config says so (NightMode); omitted or false is off. A bad entry drops
// only itself, with a refusal.

func nightDocument(t *testing.T, section string) []byte {
	t.Helper()
	return editedGolden(t, func(d map[string]any) { d["night"] = json.RawMessage(section) })
}

func TestHostedNightKillsOnly(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadHostedFS(shippedRules, nightDocument(t, `{"killsOnly":true}`))
	if err != nil {
		t.Fatal(err)
	}
	n := c.Scoring.Night
	if !n.KillsOnly || n.TrashShare != 0 || n.WipeWeight != 0 || n.FarmWipeWeight != 0 || n.ProgressRule != "off" || c.NightMode() != "killsOnly" {
		t.Fatalf("kills only: %+v mode %q", n, c.NightMode())
	}
	if n.MinBossShare+n.MaxTrashShare != 1 || n.KillWeight != 1 {
		t.Fatalf("untouched values changed: %+v", n)
	}
	for _, section := range []string{`{"killsOnly":false}`, `{}`} {
		off, err := cfg.LoadHostedFS(shippedRules, nightDocument(t, section))
		if err != nil {
			t.Fatal(err)
		}
		if off.Scoring.Night.KillsOnly || off.NightMode() != "" || off.Scoring.Night.TrashShare != 0.05 {
			t.Fatalf("%s: %+v", section, off.Scoring.Night)
		}
	}
}

func TestHostedNightDropsBadEntries(t *testing.T) {
	t.Parallel()
	for section, want := range map[string][]cfg.HostedRefusal{
		`{"killsOnly":"yes"}`:             {{"wrong_type", "$.night.killsOnly"}},
		`{"killsOnly":true,"bossOnly":1}`: {{"unknown_key", "$.night.bossOnly"}},
		`true`:                            {{"wrong_type", "$.night"}},
	} {
		c, err := cfg.LoadHostedFS(shippedRules, nightDocument(t, section))
		if err != nil {
			t.Fatalf("%s refused the document: %v", section, err)
		}
		if got := c.HostedNightDropped(); !slices.Equal(got, want) {
			t.Fatalf("%s: dropped %+v, want %+v", section, got, want)
		}
		if section == `{"killsOnly":true,"bossOnly":1}` != c.Scoring.Night.KillsOnly {
			t.Fatalf("%s: kills only %v", section, c.Scoring.Night.KillsOnly)
		}
	}
}

// KO6: the engine already accepts the four values; kills_only itself
// requires them.
func TestKillsOnlyValidation(t *testing.T) {
	dir := copyValidationData(t)
	change(t, dir, "scoring.json", func(d map[string]any) {
		setScoringValue(d, "night.trash_share", 0)
		setScoringValue(d, "night.wipe_weight", 0)
		setScoringValue(d, "night.farm_wipe_weight", 0)
		setScoringValue(d, "night.progress_rule", "off")
	})
	load(t, dir)
	change(t, dir, "scoring.json", func(d map[string]any) { setScoringValue(d, "night.kills_only", true) })
	load(t, dir)
	change(t, dir, "scoring.json", func(d map[string]any) { setScoringValue(d, "night.wipe_weight", 0.5) })
	refusedField(t, dir, "scoring.json", "night.kills_only")
}
