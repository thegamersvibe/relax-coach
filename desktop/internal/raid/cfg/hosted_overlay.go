package cfg

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strconv"
	"time"
)

// ErrHostedRulesRefused: the officers' document is not used. Either the site
// reader's checks refuse it (a *HostedRulesError is in the chain), or the
// built-in rules with the document laid over them do not pass this app's
// loader (for example a ticked requirement no pull can meet).
var ErrHostedRulesRefused = errors.New("hosted raid rules refused")

// RulesSource says which officer rules a config carries: the built-in
// files (zero value), or the officers' hosted document laid over them.
type RulesSource struct {
	Hosted   bool
	Revision int64  // the document's revision (hosted only)
	Saved    string // the document's saved date, YYYY-MM-DD (hosted only)
}

// RulesSource reports where this config's officer rules come from.
func (c *Config) RulesSource() RulesSource { return c.readOnly().rules }

// ConfigVersion is what a night file records as its configVersion: the
// scoring content version, plus "+rules.<revision>" when the officers' rules
// scored the night. The scoring version itself is never changed.
func (c *Config) ConfigVersion() string {
	c = c.readOnly()
	if !c.rules.Hosted {
		return c.Scoring.Version
	}
	return c.Scoring.Version + "+rules." + strconv.FormatInt(c.rules.Revision, 10)
}

// LoadHostedFS loads the rule files at the root of files with the officers'
// document raw laid over them, through the same loader as LoadFS. The files
// must load on their own first. The document is translated into the shapes of
// three built-in files, plus a separate avoidable scoring policy:
//
//	catalogue          -> prep-rules.json catalogue (one item per entry, keyed by
//	                      its spell id, which is also its one aura id; weapon
//	                      entries carry no id). Built-in item ids stay out of
//	                      it: a spell id may equal one. A built-in flask with
//	                      no aura id (no document can list it) is kept only as
//	                      the fact that "any flask" may be unseen (unseenFlask)
//	roles, specs       -> prep-rules.json roles and specs (flask -> flask,
//	                      elixir {required N, only groups} -> elixirGroups +
//	                      elixirGroupsRequired, food/weaponBuff -> required
//	                      picks with no list, potionShown -> potionShown);
//	                      offHandBuff has no app field and is not measured;
//	                      a spec card for an id with no app profile is left out
//	enchants.slots     -> enchants.json enchantable_slots
//	penalties          -> scoring.json count_penalties.missing_prep_item
//	avoidable          -> optional scoring-only policy; mechanic facts stay built-in
//
// raidBuffs is read and checked but not applied: class buffs are display only.
// Groups, dpsCards, known enchants and every content version stay built-in.
func LoadHostedFS(files fs.FS, raw []byte) (*Config, error) {
	doc, err := ReadHostedRules(raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHostedRulesRefused, err)
	}
	base, err := LoadFS(files)
	if err != nil {
		return nil, err
	}
	// Entries the loaded bundle cannot apply are dropped, never the document.
	avoidable, dropped := applicableHostedAvoidable(doc.Avoidable, base)
	entries := doc.avoidableDroppedEntries + len(dropped) // one record per entry here
	dropped = capDropped(append(slices.Clone(doc.AvoidableDropped), dropped...))
	overlay, err := doc.overlay(files, base)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHostedRulesRefused, err)
	}
	c, err := LoadFS(overlay)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrHostedRulesRefused, err)
	}
	source := RulesSource{Hosted: true, Revision: doc.Revision, Saved: doc.Saved}
	c.rules, c.snapshot.rules = source, source
	c.avoidable, c.snapshot.avoidable = cloneHostedAvoidable(avoidable), cloneHostedAvoidable(avoidable)
	c.avoidableDropped, c.snapshot.avoidableDropped = slices.Clone(dropped), slices.Clone(dropped)
	c.avoidableDroppedEntries, c.snapshot.avoidableDroppedEntries = entries, entries
	c.healerDropped, c.snapshot.healerDropped = slices.Clone(doc.HealerDropped), slices.Clone(doc.HealerDropped)
	c.nightDropped, c.snapshot.nightDropped = slices.Clone(doc.NightDropped), slices.Clone(doc.NightDropped)
	unseen := unseenFlask(base.PrepRules.Catalogue)
	c.unseenFlask, c.snapshot.unseenFlask = unseen, unseen
	return c, nil
}

// overlay returns files with the three translated files laid over them.
func (doc *HostedRules) overlay(files fs.FS, base *Config) (fs.FS, error) {
	note := fmt.Sprintf(" Laid over by the officers' raid rules, revision %d (saved %s).", doc.Revision, doc.Saved)
	prep := hostedCards(doc, base.PrepRules, base.prepProfile)
	prep.Source += note
	prep.Catalogue = hostedCatalogue(doc)
	prepRaw, err := json.Marshal(prep)
	if err != nil {
		return nil, err
	}
	enchants := base.Enchants
	enchants.EnchantableSlots = append([]string{}, doc.EnchantSlots...)
	enchants.Source += note
	enchantsRaw, err := json.Marshal(enchants)
	if err != nil {
		return nil, err
	}
	scoring, err := fs.ReadFile(files, "scoring.json")
	if err != nil {
		return nil, err
	}
	scoringRaw, err := hostedPenalty(scoring, doc.MissingPrepItem, note)
	if err != nil {
		return nil, err
	}
	if scoringRaw, err = hostedHealerScoring(scoringRaw, doc.Healer); err != nil {
		return nil, err
	}
	if scoringRaw, err = hostedNightScoring(scoringRaw, doc.Night); err != nil {
		return nil, err
	}
	return hostedFS{files, map[string][]byte{
		"prep-rules.json": prepRaw, "enchants.json": enchantsRaw, "scoring.json": scoringRaw,
	}}, nil
}

// hostedCatalogue is the document's catalogue in the app's item form, keyed by
// spell id. Built-in item ids are a separate namespace and are not added.
func hostedCatalogue(doc *HostedRules) []PrepItem {
	out := make([]PrepItem, 0, len(doc.Catalogue))
	for _, e := range doc.Catalogue {
		it := PrepItem{ItemID: e.SpellID, Name: e.Name, Category: e.Category, Groups: slices.Clone(e.Groups), Retired: e.Retired}
		// The spell id is the buff a pull shows. A weapon buff is read from
		// the main hand's temporary enchant, which the document cannot name.
		if e.Category != "weapon" {
			it.AuraIDs = []int64{e.SpellID}
		}
		out = append(out, it)
	}
	return out
}

// unseenFlask reports whether the built-in files list a flask that is not
// retired and has no aura id: no log can show it and no document can list
// it, so "any flask" must not charge a player who may be on it (CheckPrep).
func unseenFlask(builtIn []PrepItem) bool {
	for _, it := range builtIn {
		if it.Category == "flask" && !it.Retired && len(it.AuraIDs) == 0 {
			return true
		}
	}
	return false
}

// hostedCards is base with the document's role cards and the spec cards of
// known profiles.
func hostedCards(doc *HostedRules, base PrepRules, profile func(string) bool) PrepRules {
	out := clonePrepRules(base)
	out.Roles, out.Specs = map[string]PrepCard{}, map[string]PrepCard{}
	for role, card := range doc.Roles {
		out.Roles[role] = card.prepCard()
	}
	for spec, card := range doc.Specs {
		if profile(spec) {
			out.Specs[spec] = card.prepCard()
		}
	}
	return out
}

func (c HostedCard) prepCard() PrepCard {
	n := c.Elixir.Required
	return PrepCard{
		Flask:                PrepPick{Required: c.Flask.Required, Only: slices.Clone(c.Flask.Only)},
		ElixirGroups:         append([]string{}, c.Elixir.Only...),
		ElixirGroupsRequired: &n,
		Food:                 PrepPick{Required: c.Food},
		WeaponBuff:           PrepPick{Required: c.WeaponBuff},
		PotionShown:          c.PotionShown,
	}
}

// hostedPenalty sets count_penalties.missing_prep_item in scoring.json's bytes
// and appends note to its source; every other value is kept as written.
func hostedPenalty(raw []byte, penalty int64, note string) ([]byte, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	var penalties map[string]json.RawMessage
	if err := json.Unmarshal(root["count_penalties"], &penalties); err != nil {
		return nil, err
	}
	penalties["missing_prep_item"] = json.RawMessage(strconv.FormatInt(penalty, 10))
	var source string
	if err := json.Unmarshal(root["source"], &source); err != nil {
		return nil, err
	}
	var err error
	if root["count_penalties"], err = json.Marshal(penalties); err != nil {
		return nil, err
	}
	if root["source"], err = json.Marshal(source + note); err != nil {
		return nil, err
	}
	return json.Marshal(root)
}

// hostedFS serves translated files over the built-in ones.
type hostedFS struct {
	fs.FS
	files map[string][]byte
}

func (f hostedFS) ReadFile(name string) ([]byte, error) {
	if b, ok := f.files[name]; ok {
		return slices.Clone(b), nil
	}
	return fs.ReadFile(f.FS, name)
}

func (f hostedFS) Open(name string) (fs.File, error) {
	if b, ok := f.files[name]; ok {
		return &hostedFile{name: name, Reader: bytes.NewReader(b), size: int64(len(b))}, nil
	}
	return f.FS.Open(name)
}

type hostedFile struct {
	*bytes.Reader
	name string
	size int64
}

func (f *hostedFile) Stat() (fs.FileInfo, error) { return hostedFileInfo{f.name, f.size}, nil }
func (f *hostedFile) Close() error               { return nil }

var _ io.Reader = (*hostedFile)(nil)

type hostedFileInfo struct {
	name string
	size int64
}

func (i hostedFileInfo) Name() string       { return i.name }
func (i hostedFileInfo) Size() int64        { return i.size }
func (i hostedFileInfo) Mode() fs.FileMode  { return 0444 }
func (i hostedFileInfo) ModTime() time.Time { return time.Time{} }
func (i hostedFileInfo) IsDir() bool        { return false }
func (i hostedFileInfo) Sys() any           { return nil }

// HostedRulesAlcoholSpellIDs is the site's ALCOHOL_SPELL_IDS.
func HostedRulesAlcoholSpellIDs() []int64 { return slices.Clone(hostedVocab.AlcoholSpellIDs) }
