package cfg_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

var shippedRules = os.DirFS(filepath.Join("..", "..", "..", "..", "rules", "raid"))

func hostedConfig(t *testing.T, raw []byte) *cfg.Config {
	t.Helper()
	c, err := cfg.LoadHostedFS(shippedRules, raw)
	if err != nil {
		t.Fatalf("hosted rules refused: %v", err)
	}
	return c
}

func cardFor(t *testing.T, c *cfg.Config, spec, class, role string) cfg.PrepCard {
	t.Helper()
	card, ok := c.PrepCardFor(spec, class, role)
	if !ok {
		t.Fatalf("no card for %q %q %q", spec, class, role)
	}
	return card
}

func groupsOf(card cfg.PrepCard) ([]string, int64) {
	if card.ElixirGroupsRequired == nil {
		return card.ElixirGroups, -1
	}
	return card.ElixirGroups, *card.ElixirGroupsRequired
}

// The shared golden laid over the built-in files: every card field, the
// penalty, the slots and the rules source come from the document.
func TestHostedOverlayGolden(t *testing.T) {
	t.Parallel()
	c := hostedConfig(t, hostedFixture(t, "raid-prep-rules-v1.json"))
	builtIn, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.RulesSource(); got != (cfg.RulesSource{Hosted: true, Revision: 3, Saved: "2026-12-08"}) {
		t.Fatalf("rules source %+v", got)
	}
	if got, want := c.ConfigVersion(), builtIn.Scoring.Version+"+rules.3"; got != want {
		t.Fatalf("config version %q, want %q", got, want)
	}
	if c.Scoring.Version != builtIn.Scoring.Version || c.PrepRules.Version != builtIn.PrepRules.Version {
		t.Fatal("a content version moved: the overlay never bumps versions")
	}
	if c.Scoring.CountPenalties["missing_prep_item"] != 25 || !slices.Equal(c.Enchants.EnchantableSlots, []string{"chest", "wrist", "hands", "feet", "back", "main_hand"}) {
		t.Fatalf("penalty or slots: %v %v", c.Scoring.CountPenalties, c.Enchants.EnchantableSlots)
	}
	melee := cardFor(t, c, "", "WARRIOR", "dps")
	if groups, n := groupsOf(melee); !melee.Flask.Required || melee.Flask.Only != nil || melee.Elixir.Required || n != 1 || !slices.Equal(groups, []string{"agility", "strength", "attack_power"}) ||
		!melee.Food.Required || !melee.WeaponBuff.Required || !melee.PotionShown {
		t.Fatalf("melee card %+v", melee)
	}
	if ranged := cardFor(t, c, "", "HUNTER", "dps"); !ranged.Food.Required || ranged.WeaponBuff.Required {
		t.Fatalf("ranged card %+v", ranged)
	}
	caster := cardFor(t, c, "", "MAGE", "dps")
	if groups, n := groupsOf(caster); !slices.Equal(caster.Flask.Only, []int64{900102}) || n != 1 || !slices.Equal(groups, []string{"spell_power", "school_frost"}) {
		t.Fatalf("caster card %+v", caster)
	}
	if healer := cardFor(t, c, "", "", "healer"); func() bool { _, n := groupsOf(healer); return n != 2 }() {
		t.Fatalf("healer card %+v", healer)
	}
	tank := cardFor(t, c, "", "", "tank")
	if _, n := groupsOf(tank); n != 0 || !slices.Equal(tank.Flask.Only, []int64{900101}) || tank.PotionShown {
		t.Fatalf("tank card %+v", tank)
	}
	fury := cardFor(t, c, "WARRIOR.fury", "WARRIOR", "dps")
	if groups, n := groupsOf(fury); !slices.Equal(fury.Flask.Only, []int64{900101, 900103}) || n != 4 || len(groups) != 4 {
		t.Fatalf("spec card %+v", fury)
	}
	// Owner ruling: a spec inherits its role card until customised.
	if arms := cardFor(t, c, "WARRIOR.arms", "WARRIOR", "dps"); !slices.Equal(arms.ElixirGroups, melee.ElixirGroups) || arms.Flask.Only != nil {
		t.Fatalf("an uncustomised spec did not get its role card: %+v", arms)
	}
	// The catalogue is the document's, keyed by aura id.
	byID := map[int64]cfg.PrepItem{}
	for _, it := range c.PrepRules.Catalogue {
		byID[it.ItemID] = it
	}
	if it := byID[900202]; it.Category != "elixir" || !slices.Equal(it.AuraIDs, []int64{900202}) || !slices.Equal(it.Groups, []string{"agility", "crit"}) {
		t.Fatalf("elixir entry %+v", it)
	}
	if it := byID[900103]; !it.Retired || it.Category != "flask" {
		t.Fatalf("retired flask %+v", it)
	}
	// The document has no temporary enchant ids: a weapon entry carries none.
	if it := byID[900401]; it.Category != "weapon" || len(it.AuraIDs) != 0 || len(it.TempEnchantIDs) != 0 {
		t.Fatalf("weapon entry %+v", it)
	}
	// The catalogue is the document's alone: a built-in flask with no aura id
	// keeps its item id out of the spell ids, yet "any flask" still leaves a
	// player with no flask aura unmeasured for the flask (he may be on it).
	if len(c.PrepRules.Catalogue) != 21 {
		t.Fatalf("catalogue size %d, want the document's 21", len(c.PrepRules.Catalogue))
	}
	if got := c.CheckPrep(melee, model.Combatant{Auras: []model.Aura{{SpellID: 900301}}}, nil); !got.Measured || slices.Contains(got.Required, "flask") {
		t.Fatalf("any flask beside a built-in flask with no aura id: %+v", got)
	}
	// Built-in mappings the document does not carry stay.
	if !slices.Equal(c.PrepRules.Groups, builtIn.PrepRules.Groups) || len(c.PrepRules.DPSCards) != len(builtIn.PrepRules.DPSCards) {
		t.Fatal("groups or dpsCards changed")
	}
}

func editedGolden(t *testing.T, edit func(map[string]any)) []byte {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(hostedFixture(t, "raid-prep-rules-v1.json"), &d); err != nil {
		t.Fatal(err)
	}
	edit(d)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHostedOverlayPenaltyAndSlots(t *testing.T) {
	t.Parallel()
	c := hostedConfig(t, editedGolden(t, func(d map[string]any) {
		d["penalties"] = map[string]any{"missingPrepItem": 40}
		d["enchants"] = map[string]any{"slots": []any{"chest", "head"}}
	}))
	builtIn, _ := cfg.LoadFS(shippedRules)
	if c.Scoring.CountPenalties["missing_prep_item"] != 40 {
		t.Fatalf("penalty %v", c.Scoring.CountPenalties)
	}
	for k, v := range builtIn.Scoring.CountPenalties {
		if k != "missing_prep_item" && c.Scoring.CountPenalties[k] != v {
			t.Errorf("penalty %s moved: %v -> %v", k, v, c.Scoring.CountPenalties[k])
		}
	}
	if !slices.Equal(c.Enchants.EnchantableSlots, []string{"chest", "head"}) || len(c.Enchants.KnownEnchants) != len(builtIn.Enchants.KnownEnchants) {
		t.Fatalf("enchants %v", c.Enchants.EnchantableSlots)
	}
	// No slot is a valid choice: enchants are then unmeasured, never 0.
	c = hostedConfig(t, editedGolden(t, func(d map[string]any) { d["enchants"] = map[string]any{"slots": []any{}} }))
	if len(c.Enchants.EnchantableSlots) != 0 {
		t.Fatalf("slots %v", c.Enchants.EnchantableSlots)
	}
}

func TestHostedOverlayBuiltInSource(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	if c.RulesSource() != (cfg.RulesSource{}) || c.ConfigVersion() != c.Scoring.Version {
		t.Fatalf("built-in rules: source %+v version %q", c.RulesSource(), c.ConfigVersion())
	}
	// A snapshot keeps the source.
	h := hostedConfig(t, hostedFixture(t, "raid-prep-rules-v1.json"))
	snap := h.Snapshot()
	if snap.RulesSource() != h.RulesSource() || snap.ConfigVersion() != h.ConfigVersion() {
		t.Fatal("a snapshot lost the rules source")
	}
}

// The app refuses on top of the site only what its loader refuses: a ticked
// requirement no pull can meet (owner ruling), and a blank name.
func TestHostedOverlayAppRefusals(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]func(map[string]any){
		"food ticked, every food retired": func(d map[string]any) {
			for _, e := range d["catalogue"].([]any) {
				if e.(map[string]any)["category"] == "food" {
					e.(map[string]any)["retired"] = true
				}
			}
		},
		"flask list of retired flasks only": func(d map[string]any) {
			d["roles"].(map[string]any)["tank"].(map[string]any)["flask"] = map[string]any{"required": true, "only": []any{900103}}
		},
		"more groups than a pull can show": func(d map[string]any) {
			d["roles"].(map[string]any)["caster"].(map[string]any)["elixir"] = map[string]any{"required": 2, "only": []any{"spell_power", "school_frost"}}
		},
		"blank name": func(d map[string]any) {
			d["catalogue"].([]any)[0].(map[string]any)["name"] = " "
		},
	} {
		_, err := cfg.LoadHostedFS(shippedRules, editedGolden(t, edit))
		if !errors.Is(err, cfg.ErrHostedRulesRefused) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	// A site refusal comes back as the site's list.
	_, err := cfg.LoadHostedFS(shippedRules, bytes.Replace(hostedFixture(t, "raid-prep-rules-v1.json"), []byte(`"schema": 1`), []byte(`"schema": 2`), 1))
	var refused *cfg.HostedRulesError
	if !errors.As(err, &refused) || !errors.Is(err, cfg.ErrHostedRulesRefused) || refused.Refusals[0].Reason != "schema" {
		t.Fatalf("site refusal: %v", err)
	}
	// An unticked off-hand buff and a ticked one both load: the app cannot see
	// what is in the off hand, so that box is not measured.
	hostedConfig(t, editedGolden(t, func(d map[string]any) {
		d["roles"].(map[string]any)["melee"].(map[string]any)["offHandBuff"] = true
	}))
}

// The document's vocabulary is inside the app's: every elixir group is a
// prep-rules group, every app spec profile may carry a card, and the alcohol
// ids are the auras policy's.
func TestHostedVocabularyFitsTheApp(t *testing.T) {
	t.Parallel()
	c, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	var groups []string
	for _, g := range c.PrepRules.Groups {
		groups = append(groups, g.ID)
	}
	for _, g := range cfg.HostedRulesElixirGroups() {
		if !slices.Contains(groups, g) {
			t.Errorf("document group %s is not a prep-rules group", g)
		}
	}
	for _, p := range c.Specs.Profiles {
		if !slices.Contains(cfg.HostedRulesSpecIDs(), p.ID) {
			t.Errorf("app profile %s cannot carry a card in the document", p.ID)
		}
	}
	b, err := os.ReadFile(filepath.Join("..", "browse", "auras-policy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var policy struct {
		OtherOnly []int64 `json:"otherOnlySpellIds"`
	}
	if err := json.Unmarshal(b, &policy); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(policy.OtherOnly, cfg.HostedRulesAlcoholSpellIDs()) {
		t.Fatalf("alcohol ids %v, auras policy %v", cfg.HostedRulesAlcoholSpellIDs(), policy.OtherOnly)
	}
}

// The site's at-limits document (every list at its limit) also passes the
// app's loader after translation: the app is not stricter than the site. Each
// spec card keyed by an app profile is kept; any other id is left out.
func TestHostedOverlayAtLimitsDocumentLoads(t *testing.T) {
	t.Parallel()
	c := hostedConfig(t, hostedFixture(t, "raid-prep-rules-at-limits.json"))
	if c.ConfigVersion() != c.Scoring.Version+"+rules.3" {
		t.Fatalf("config version %q", c.ConfigVersion())
	}
	if len(c.PrepRules.Specs) != len(c.Specs.Profiles) {
		t.Fatalf("%d spec cards kept, want one per app profile (%d)", len(c.PrepRules.Specs), len(c.Specs.Profiles))
	}
	for _, p := range c.Specs.Profiles {
		if _, ok := c.PrepRules.Specs[p.ID]; !ok {
			t.Errorf("no card for app profile %s", p.ID)
		}
	}
}

// Owner ruling: hosted spell ids and built-in item ids are separate
// namespaces. A document spell id equal to the item id of a built-in flask
// with no aura id (Flask of Petrification, itemId 13506) keeps the officers'
// rules, and that flask never stands in for the listed spell.
func TestHostedSpellIDMayEqualABuiltInItemID(t *testing.T) {
	t.Parallel()
	raw := editedGolden(t, func(d map[string]any) {
		d["catalogue"] = append(d["catalogue"].([]any), map[string]any{"spellId": 13506, "name": "Synthetic Stoneskin Flask", "category": "flask"})
		d["roles"].(map[string]any)["tank"].(map[string]any)["flask"] = map[string]any{"required": true, "only": []any{13506}}
	})
	c, err := cfg.LoadHostedFS(shippedRules, raw)
	if err != nil {
		t.Fatalf("the officers' rules were refused: %v", err)
	}
	if c.RulesSource().Revision != 3 {
		t.Fatalf("rules source %+v", c.RulesSource())
	}
	pull := func(auras ...int64) model.Combatant {
		var s model.Combatant
		for _, id := range auras {
			s.Auras = append(s.Auras, model.Aura{SpellID: id})
		}
		return s
	}
	const food = 900301
	tank := cardFor(t, c, "", "", "tank")
	if !slices.Equal(tank.Flask.Only, []int64{13506}) {
		t.Fatalf("tank card %+v", tank)
	}
	// The listed spell is measured: not seen, it is charged; seen, it is met.
	if got := c.CheckPrep(tank, pull(food), nil); !slices.Contains(got.Required, "flask") || !slices.Contains(got.Missing, "flask") {
		t.Fatalf("listed spell 13506 not seen: %+v", got)
	}
	if got := c.CheckPrep(tank, pull(13506, food), nil); !slices.Contains(got.Required, "flask") || slices.Contains(got.Missing, "flask") {
		t.Fatalf("listed spell 13506 seen: %+v", got)
	}
	// "Any flask" still leaves a player with no flask aura unmeasured for the
	// flask: the built-in flask with no aura id is still there.
	melee := cardFor(t, c, "", "WARRIOR", "dps")
	if got := c.CheckPrep(melee, pull(food), nil); !got.Measured || slices.Contains(got.Required, "flask") {
		t.Fatalf("any flask, none seen: %+v", got)
	}
	if got := c.CheckPrep(melee, pull(13506, food), nil); !slices.Contains(got.Required, "flask") || slices.Contains(got.Missing, "flask") {
		t.Fatalf("any flask, the new flask seen: %+v", got)
	}
}
