package browse

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// AuraSpell is a candidate, not an enabled requirement. Only explicit ticks
// activate a mapping; evidence must describe the census, never contain actors.
type AuraSpell struct {
	SpellID  int64  `json:"spellId"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Evidence string `json:"evidence"`
	Ticked   bool   `json:"ticked"`
}
type AuraConfig struct {
	Consumables, RaidBuffs []AuraSpell
	// Catalogue is the consumables catalogue whose aura ids join the pull-
	// snapshot id set. The app gives it the EMBEDDED prep rules' catalogue
	// (raidrules.Auras), never the hosted revision used for scoring, so one
	// app version writes the same rows for the same night on every PC.
	// LoadAuraConfig leaves it empty.
	Catalogue []cfg.PrepItem
}

//go:embed auras-policy.json
var auraPolicyBytes []byte
var auraPolicy = func() (v struct {
	Categories        []string
	OtherOnlySpellIDs []int64
	Source            string
}) {
	if err := json.Unmarshal(auraPolicyBytes, &v); err != nil {
		panic(err)
	}
	return
}()

// NewAuras owns detached, sorted config. Neither input slices nor caller edits
// can change an in-flight pack. All scoring/prep configuration stays separate.
func NewAuras(c AuraConfig) (Auras, error) {
	out := Auras{}
	for group, rows := range [][]AuraSpell{c.Consumables, c.RaidBuffs} {
		copyRows := append([]AuraSpell{}, rows...)
		seen := map[int64]bool{}
		for _, r := range copyRows {
			categoryOK := false
			if group == 0 {
				for _, s := range auraPolicy.Categories {
					categoryOK = categoryOK || s == r.Category
				}
			} else {
				categoryOK = r.Category == "world" || r.Category == "class"
			}
			if r.SpellID <= 0 || r.SpellID > maxSafe || !validText(r.Name) || !validText(r.Evidence) || !categoryOK || seen[r.SpellID] {
				return Auras{}, fmt.Errorf("auras: invalid config entry")
			}
			for _, id := range auraPolicy.OtherOnlySpellIDs {
				if r.SpellID == id && (group != 0 || r.Category != "other") {
					return Auras{}, fmt.Errorf("auras: alcohol is never required")
				}
			}
			seen[r.SpellID] = true
		}
		sort.Slice(copyRows, func(i, j int) bool { return copyRows[i].SpellID < copyRows[j].SpellID })
		if group == 0 {
			out.consumables = copyRows
		} else {
			out.raidBuffs = copyRows
		}
	}
	out.pull = out.pullBuffs(c.Catalogue)
	return out, nil
}

// sharedBuffNames name a snapshot-only row whose aura several catalogue items
// with different names share: the log cannot tell which one the player used.
var sharedBuffNames = map[string]string{
	"flask": "Flask buff", "elixir": "Elixir buff", "food": "Food buff",
	"potion": "Potion buff", "scroll": "Scroll buff", "other": "Other buff",
}

// sharedBuffName is the neutral name for items of one category, or
// "Consumable buff" when they span categories or the category has none.
func sharedBuffName(category string, mixed bool) string {
	if name, ok := sharedBuffNames[category]; ok && !mixed {
		return name
	}
	return "Consumable buff"
}

// pullBuffs is the pull-snapshot id set with the name a row uses when no
// event names its spell: every row of the two browse lists, ticked or not
// (the list's name), and the aura ids of every item of the given catalogue
// (the embedded rules' in the app) that is neither retired nor a weapon buff:
// the item's name when every item listing the aura has one name, else a
// neutral category name (sharedBuffName), so foods sharing one Well Fed aura
// never name a food the player did not eat, in any catalogue order. A list
// row's name wins over the catalogue's. The rows are display only; the cells still read the ticked rows alone. The
// catalogue loader already refuses a blank or overlong item name; an item
// whose name the wire cannot carry is skipped, never a failed lane.
func (w Auras) pullBuffs(catalogue []cfg.PrepItem) map[int64]string {
	type naming struct {
		name, category string
		names, mixed   bool
	}
	seen := map[int64]*naming{}
	for _, it := range catalogue {
		if it.Retired || it.Category == "weapon" || !validText(it.Name) {
			continue
		}
		for _, id := range it.AuraIDs {
			if id <= 0 || id > maxSafe {
				continue
			}
			n := seen[id]
			if n == nil {
				seen[id] = &naming{name: it.Name, category: it.Category}
				continue
			}
			n.names = n.names || n.name != it.Name
			n.mixed = n.mixed || n.category != it.Category
		}
	}
	out := map[int64]string{}
	for id, n := range seen {
		out[id] = n.name
		if n.names {
			out[id] = sharedBuffName(n.category, n.mixed)
		}
	}
	for _, group := range [][]AuraSpell{w.consumables, w.raidBuffs} {
		for _, r := range group {
			out[r.SpellID] = r.Name
		}
	}
	return out
}

// LoadAuraConfig reads just the two display-only files at the supplied rules
// root. Missing/invalid files refuse, rather than masquerading as unconfigured.
func LoadAuraConfig(root fs.FS) (AuraConfig, error) {
	c := AuraConfig{}
	for i, name := range []string{"consumable-spells.json", "raid-buffs.json"} {
		file, err := root.Open(name)
		if err != nil {
			return AuraConfig{}, fmt.Errorf("auras: config unavailable")
		}
		b, err := io.ReadAll(io.LimitReader(file, int64(limits.ExtraJSONBytes)+1))
		closeErr := file.Close()
		if err != nil || closeErr != nil || len(b) > limits.ExtraJSONBytes {
			return AuraConfig{}, fmt.Errorf("auras: config read refused")
		}
		// Missing tick is not false: every candidate requires an explicit decision.
		var doc struct {
			Schema  int    `json:"schema"`
			Version string `json:"version"`
			Source  string `json:"source"`
			Entries []struct {
				SpellID  int64  `json:"spellId"`
				Name     string `json:"name"`
				Category string `json:"category"`
				Evidence string `json:"evidence"`
				Ticked   *bool  `json:"ticked"`
			} `json:"entries"`
		}
		if err := auraUniqueJSON(b); err != nil {
			return AuraConfig{}, err
		}
		if err := auraExactKeys(b); err != nil {
			return AuraConfig{}, err
		}
		d := json.NewDecoder(bytes.NewReader(b))
		d.DisallowUnknownFields()
		if err := d.Decode(&doc); err != nil || doc.Schema != 1 || !validText(doc.Version) || !validText(doc.Source) || doc.Entries == nil {
			return AuraConfig{}, fmt.Errorf("auras: invalid config document")
		}
		rows := []AuraSpell{}
		for _, r := range doc.Entries {
			if r.Ticked == nil {
				return AuraConfig{}, fmt.Errorf("auras: config tick required")
			}
			rows = append(rows, AuraSpell{r.SpellID, r.Name, r.Category, r.Evidence, *r.Ticked})
		}
		if i == 0 {
			c.Consumables = rows
		} else {
			c.RaidBuffs = rows
		}
	}
	if _, err := NewAuras(c); err != nil {
		return AuraConfig{}, err
	}
	return c, nil
}

// encoding/json matches struct fields case-insensitively, so a variant-case key
// ("TICKED") could silently override an officer decision. Keys are
// case-sensitive: refuse any key that is not an exact field name.
func auraExactKeys(b []byte) error {
	exact := func(raw json.RawMessage, allowed ...string) error {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return fmt.Errorf("auras: invalid config document")
		}
		for key := range fields {
			if !slices.Contains(allowed, key) {
				return fmt.Errorf("auras: unknown config key")
			}
		}
		return nil
	}
	if err := exact(b, "schema", "version", "source", "entries"); err != nil {
		return err
	}
	var doc struct {
		Entries []json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return fmt.Errorf("auras: invalid config document")
	}
	for _, entry := range doc.Entries {
		if err := exact(entry, "spellId", "name", "category", "evidence", "ticked"); err != nil {
			return err
		}
	}
	return nil
}

// encoding/json accepts duplicate keys. Refuse them before decoding decisions.
func auraUniqueJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	var walk func() error
	walk = func() error {
		token, err := d.Token()
		if err != nil {
			return err
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		if delim == '{' {
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok || seen[key] {
					return fmt.Errorf("duplicate config key")
				}
				seen[key] = true
				if err := walk(); err != nil {
					return err
				}
			}
		} else if delim == '[' {
			for d.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		} else {
			return fmt.Errorf("invalid delimiter")
		}
		_, err = d.Token()
		return err
	}
	if err := walk(); err != nil {
		return fmt.Errorf("auras: invalid config JSON")
	}
	if _, err := d.Token(); err != io.EOF {
		return fmt.Errorf("auras: trailing config JSON")
	}
	return nil
}
