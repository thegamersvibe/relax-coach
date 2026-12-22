package cfg

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"unicode/utf16"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// PrepRules is prep-rules.json: the consumables catalogue and the cards that
// say which consumables a role or spec must have at the pull. Its shape is the
// officer document's, so a hosted copy can later replace this file and pass
// through the same loader.
type PrepRules struct {
	Metadata
	Groups    []PrepGroup         `json:"groups"`
	Catalogue []PrepItem          `json:"catalogue"`
	DPSCards  map[string]string   `json:"dpsCards"` // CLASS or CLASS.spec -> melee, ranged or caster
	Roles     map[string]PrepCard `json:"roles"`    // exactly the five role cards
	Specs     map[string]PrepCard `json:"specs"`    // customised specs only; others use their role card
}

// PrepGroup is a stat group an elixir (or an "other" item family) belongs to.
type PrepGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PrepItem is one catalogue item. Aura ids are matched against the pull
// snapshot's aura list and auras applied during the fight; temporary enchant
// ids against the main hand's temporary enchant.
type PrepItem struct {
	ItemID         int64    `json:"itemId"`
	Name           string   `json:"name"`
	Category       string   `json:"category"`
	AuraIDs        []int64  `json:"auraIds,omitempty"`
	TempEnchantIDs []int64  `json:"tempEnchantIds,omitempty"`
	Groups         []string `json:"groups,omitempty"`
	Retired        bool     `json:"retired,omitempty"` // a retired item never counts
}

// PrepCard lists the ticked requirements. Every ticked pick or group is one
// item; potions are shown only and never required.
type PrepCard struct {
	Flask        PrepPick `json:"flask"`
	Elixir       PrepPick `json:"elixir"`       // one elixir, from Only when set
	ElixirGroups []string `json:"elixirGroups"` // one elixir per group
	// ElixirGroupsRequired, when set, asks for at least that many of
	// ElixirGroups (0 to their number) instead of every one: the officers'
	// document's "N of these groups" form.
	ElixirGroupsRequired *int64   `json:"elixirGroupsRequired,omitempty"`
	Food                 PrepPick `json:"food"`
	WeaponBuff           PrepPick `json:"weaponBuff"`
	PotionShown          bool     `json:"potionShown"`
}

// PrepPick is one requirement: any non-retired catalogue item of its category,
// or only the listed item ids.
type PrepPick struct {
	Required bool    `json:"required"`
	Only     []int64 `json:"only,omitempty"`
}

var (
	prepCategories = []string{"flask", "elixir", "food", "weapon", "potion", "scroll", "other"}
	prepRoleCards  = []string{"melee", "ranged", "caster", "healer", "tank"}
	prepGroupID    = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	prepDPSKey     = regexp.MustCompile(`^[A-Z]{1,20}(\.[a-z][a-z0-9_]{0,39})?$`)
)

const prepMaxID = math.MaxInt64 >> 10 // 2^53-1: ids stay exact in the site's JSON numbers

// PrepMaxIDsPerItem bounds each item's auraIds and tempEnchantIds: four times
// the longest such list in the shipped file (one id).
const PrepMaxIDsPerItem = 4

func (c *Config) validatePrepRules() error {
	r := c.PrepRules
	prefix := "prep-rules.json: "
	groups := map[string]bool{}
	for i, g := range r.Groups {
		if err := checkFields(fmt.Sprintf("%sgroups[%d].", prefix, i),
			fieldCheck{"id", !prepGroupID.MatchString(g.ID) || groups[g.ID]}, fieldCheck{"name", !nonblank(g.Name) || len(g.Name) > 80}); err != nil {
			return err
		}
		groups[g.ID] = true
	}
	items := map[int64]string{}
	for i, it := range r.Catalogue {
		p := fmt.Sprintf("%scatalogue[%d].", prefix, i)
		if err := checkFields(p,
			fieldCheck{"itemId", it.ItemID <= 0 || it.ItemID > prepMaxID || items[it.ItemID] != ""},
			fieldCheck{"name", !nonblank(it.Name) || !prepName(it.Name)},
			fieldCheck{"category", !oneOf(it.Category, prepCategories...)},
			fieldCheck{"auraIds", !prepIDs(it.AuraIDs)},
			fieldCheck{"tempEnchantIds", !prepIDs(it.TempEnchantIDs) || !prepReadableEnchantIDs(it.TempEnchantIDs) || len(it.TempEnchantIDs) > 0 && it.Category != "weapon"},
			fieldCheck{"groups", !prepGroups(it.Groups, groups) || len(it.Groups) > 0 && it.Category != "elixir" && it.Category != "other"},
		); err != nil {
			return err
		}
		items[it.ItemID] = it.Category
	}
	meetable := prepMeetable(r.Catalogue)
	for key, card := range r.DPSCards {
		// A key's form is checked, not its presence in specs.json: an unknown
		// class or spec simply never matches a player.
		if !prepDPSKey.MatchString(key) || !oneOf(card, "melee", "ranged", "caster") {
			return fmt.Errorf("%sdpsCards.%s: invalid value", prefix, key)
		}
	}
	if len(r.Roles) != len(prepRoleCards) {
		return fmt.Errorf("%sroles: exactly %v are required", prefix, prepRoleCards)
	}
	for _, role := range prepRoleCards {
		card, ok := r.Roles[role]
		if !ok {
			return fmt.Errorf("%sroles.%s is required", prefix, role)
		}
		if err := card.validate(prefix+"roles."+role+".", items, groups, meetable); err != nil {
			return err
		}
	}
	for spec, card := range r.Specs {
		if !c.prepProfile(spec) {
			return fmt.Errorf("%sspecs.%s: unknown spec", prefix, spec)
		}
		if err := card.validate(prefix+"specs."+spec+".", items, groups, meetable); err != nil {
			return err
		}
	}
	return nil
}

// prepCanMeet is what a pull can show: the items with an id to look for that
// are not retired, how many of them each category has, and the groups that
// have such an elixir.
type prepCanMeet struct {
	items      map[int64]bool
	retired    map[int64]bool
	categories map[string]int
	groups     map[string]bool
}

func prepMeetable(catalogue []PrepItem) prepCanMeet {
	out := prepCanMeet{map[int64]bool{}, map[int64]bool{}, map[string]int{}, map[string]bool{}}
	for _, it := range catalogue {
		ids := it.AuraIDs
		if it.Category == "weapon" {
			ids = it.TempEnchantIDs
		}
		if it.Retired {
			out.retired[it.ItemID] = true
		}
		if it.Retired || len(ids) == 0 {
			continue
		}
		out.items[it.ItemID] = true
		out.categories[it.Category]++
		if it.Category == "elixir" {
			for _, g := range it.Groups {
				out.groups[g] = true
			}
		}
	}
	return out
}

// validate also refuses a ticked requirement no pull can meet, since it would
// cost every player: a listed item that is retired or has no id to look for, a
// category with no such item, and a group with no such elixir. A weapon buff
// with no list is met by any temporary enchant, so it needs no item.
func (card PrepCard) validate(prefix string, items map[int64]string, groups map[string]bool, can prepCanMeet) error {
	for _, pick := range []struct {
		name, category string
		p              PrepPick
	}{{"flask", "flask", card.Flask}, {"elixir", "elixir", card.Elixir}, {"food", "food", card.Food}, {"weaponBuff", "weapon", card.WeaponBuff}} {
		seen := map[int64]bool{}
		for _, id := range pick.p.Only {
			if items[id] != pick.category || seen[id] {
				return fmt.Errorf("%s%s.only: unknown/duplicate %s item %d", prefix, pick.name, pick.category, id)
			}
			seen[id] = true
		}
		if !pick.p.Required {
			continue
		}
		// A listed item that is retired never counts; one a pull cannot show
		// (no id to look for) would charge a player who used it.
		meetable := 0
		for _, id := range pick.p.Only {
			switch {
			case can.items[id]:
				meetable++
			case !can.retired[id]:
				return fmt.Errorf("%s%s.only: item %d has no id a pull can show", prefix, pick.name, id)
			}
		}
		if len(pick.p.Only) > 0 && meetable == 0 {
			return fmt.Errorf("%s%s.only: every listed item is retired", prefix, pick.name)
		}
		if len(pick.p.Only) == 0 && pick.category != "weapon" && can.categories[pick.category] == 0 {
			return fmt.Errorf("%s%s: no %s item a pull can show", prefix, pick.name, pick.category)
		}
	}
	if !prepGroups(card.ElixirGroups, groups) {
		return fmt.Errorf("%selixirGroups: invalid value", prefix)
	}
	if n := card.ElixirGroupsRequired; n != nil {
		if *n < 0 || *n > int64(len(card.ElixirGroups)) {
			return fmt.Errorf("%selixirGroupsRequired: %d is not between 0 and the %d listed elixirGroups", prefix, *n, len(card.ElixirGroups))
		}
		meetable := int64(0)
		for _, g := range card.ElixirGroups {
			if can.groups[g] {
				meetable++
			}
		}
		if meetable < *n {
			return fmt.Errorf("%selixirGroupsRequired: only %d of the listed elixirGroups have an elixir a pull can show", prefix, meetable)
		}
		return nil
	}
	for _, g := range card.ElixirGroups {
		if !can.groups[g] {
			return fmt.Errorf("%selixirGroups: no elixir a pull can show in group %s", prefix, g)
		}
	}
	return nil
}

func prepIDs(ids []int64) bool {
	if len(ids) > PrepMaxIDsPerItem {
		return false
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || id > prepMaxID || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// prepName is the site's name rule: at most 256 UTF-16 units (its JavaScript
// length), so a name the officers' page accepts is never refused here.
func prepName(name string) bool {
	return len(utf16.Encode([]rune(name))) <= hostedVocab.NameMaxUnits
}

// prepReadableEnchantIDs refuses an id longer than the gear reader accepts
// (model.MaxEnchantDigits): no snapshot could ever show it.
func prepReadableEnchantIDs(ids []int64) bool {
	for _, id := range ids {
		if len(fmt.Sprint(id)) > model.MaxEnchantDigits {
			return false
		}
	}
	return true
}

func prepGroups(names []string, known map[string]bool) bool {
	seen := map[string]bool{}
	for _, g := range names {
		if !known[g] || seen[g] {
			return false
		}
		seen[g] = true
	}
	return true
}

func (c *Config) prepProfile(id string) bool {
	for _, p := range c.Specs.Profiles {
		if p.ID == id {
			return true
		}
	}
	return false
}

func clonePrepRules(r PrepRules) PrepRules {
	r.Groups = slices.Clone(r.Groups)
	r.Catalogue = slices.Clone(r.Catalogue)
	for i := range r.Catalogue {
		it := &r.Catalogue[i]
		it.AuraIDs, it.TempEnchantIDs, it.Groups = slices.Clone(it.AuraIDs), slices.Clone(it.TempEnchantIDs), slices.Clone(it.Groups)
	}
	r.DPSCards = maps.Clone(r.DPSCards)
	r.Roles, r.Specs = clonePrepCards(r.Roles), clonePrepCards(r.Specs)
	return r
}

func clonePrepCards(in map[string]PrepCard) map[string]PrepCard {
	out := maps.Clone(in)
	for k, card := range out {
		out[k] = card.clone()
	}
	return out
}

func (card PrepCard) clone() PrepCard {
	card.Flask.Only, card.Elixir.Only = slices.Clone(card.Flask.Only), slices.Clone(card.Elixir.Only)
	card.Food.Only, card.WeaponBuff.Only = slices.Clone(card.Food.Only), slices.Clone(card.WeaponBuff.Only)
	card.ElixirGroups = slices.Clone(card.ElixirGroups)
	card.ElixirGroupsRequired = copyPointer(card.ElixirGroupsRequired)
	return card
}

// PrepCheck is one player's pull against a card.
type PrepCheck struct {
	// Measured is false when no card applies, the card ticks nothing, there is
	// no snapshot, the snapshot's aura list is empty, or nothing ticked could
	// be read (a weapon buff with no readable main hand is left out).
	Measured bool
	// Requirement names in card order: flask, elixir, elixir_group.<id> (every
	// listed group) or elixir_groups.<k> (k = 1..N of "N of these groups"),
	// food, weapon_buff.
	Required []string
	Missing  []string
}

// PrepCardFor returns the card for a player: the spec's own card, else the role's
// (a dps role picks melee, ranged or caster from dpsCards by spec, then class).
func (c *Config) PrepCardFor(spec, class, role string) (PrepCard, bool) {
	r := c.readOnly().PrepRules
	if card, ok := r.Specs[spec]; ok && spec != "" {
		return card.clone(), true
	}
	name := ""
	switch role {
	case "tank", "healer":
		name = role
	case "dps":
		if class == "" {
			for _, p := range c.readOnly().Specs.Profiles {
				if p.ID == spec {
					class = p.ClassName
				}
			}
		}
		if spec != "" && r.DPSCards[spec] != "" {
			name = r.DPSCards[spec]
		} else if class != "" {
			name = r.DPSCards[class]
		}
	}
	card, ok := r.Roles[name]
	return card.clone(), ok && name != ""
}

// Ticked reports whether the card requires anything.
func (card PrepCard) Ticked() bool {
	return card.Flask.Required || card.Elixir.Required || card.groupsWanted() > 0 || card.Food.Required || card.WeaponBuff.Required
}

// groupsWanted is how many of ElixirGroups the card requires.
func (card PrepCard) groupsWanted() int {
	if card.ElixirGroupsRequired != nil {
		return int(*card.ElixirGroupsRequired)
	}
	return len(card.ElixirGroups)
}

// PrepAuraCategories limits cross-pull tracking to the effective catalogue.
// Keep retired flasks as replacement evidence; CheckPrep still excludes
// retired items, and applies each card's restrictions, at scoring time.
func (c *Config) PrepAuraCategories() map[int64]string {
	out := map[int64]string{}
	for _, item := range c.readOnly().PrepRules.Catalogue {
		switch item.Category {
		case "flask", "elixir", "food":
			for _, id := range item.AuraIDs {
				out[id] = item.Category
			}
		}
	}
	return out
}

// CheckPrep reads one player's pull snapshot (and the auras active at pull
// or applied during the fight) against a card. The second value of the main hand's
// enchant triple is read as its temporary enchant: an inference from logs,
// not a documented field.
func (c *Config) CheckPrep(card PrepCard, snapshot model.Combatant, applied []int64) PrepCheck {
	r := c.readOnly().PrepRules
	if len(snapshot.Auras) == 0 {
		return PrepCheck{}
	}
	have := map[int64]bool{}
	for _, a := range snapshot.Auras {
		have[a.SpellID] = true
	}
	for _, id := range applied {
		have[id] = true
	}
	present := func(it PrepItem) bool {
		for _, id := range it.AuraIDs {
			if have[id] {
				return true
			}
		}
		return false
	}
	matches := func(category string, only []int64, ok func(PrepItem) bool) bool {
		for _, it := range r.Catalogue {
			if it.Retired || it.Category != category || len(only) > 0 && !slices.Contains(only, it.ItemID) {
				continue
			}
			if ok(it) {
				return true
			}
		}
		return false
	}
	var out PrepCheck
	add := func(name string, met bool) {
		out.Required = append(out.Required, name)
		if !met {
			out.Missing = append(out.Missing, name)
		}
	}
	if card.Flask.Required {
		// Owner ruling: a flask the catalogue lists without an aura id cannot be
		// seen in a log. Unless a flask is seen, a player may be on it, so the
		// requirement is left out (unmeasured), never charged. Under the
		// officers' rules such a built-in flask is not in the catalogue (its
		// item id is no spell id): it can only be "any flask" (unseenFlask).
		met := matches("flask", card.Flask.Only, present)
		unseen := matches("flask", card.Flask.Only, func(it PrepItem) bool { return len(it.AuraIDs) == 0 }) ||
			len(card.Flask.Only) == 0 && c.readOnly().unseenFlask
		if met || !unseen {
			add("flask", met)
		}
	}
	if card.Elixir.Required {
		add("elixir", matches("elixir", card.Elixir.Only, present))
	}
	groups := slices.Clone(card.ElixirGroups)
	sort.Strings(groups)
	groupMet := func(g string) bool {
		return matches("elixir", nil, func(it PrepItem) bool { return slices.Contains(it.Groups, g) && present(it) })
	}
	if card.ElixirGroupsRequired != nil {
		// At least N of the listed groups: each group short is one item.
		met := 0
		for _, g := range groups {
			if groupMet(g) {
				met++
			}
		}
		for k := 1; k <= card.groupsWanted(); k++ {
			add(fmt.Sprintf("elixir_groups.%d", k), k <= met)
		}
	} else {
		for _, g := range groups {
			add("elixir_group."+g, groupMet(g))
		}
	}
	if card.Food.Required {
		add("food", matches("food", card.Food.Only, present))
	}
	if card.WeaponBuff.Required && len(snapshot.Gear) == combatantGearEntries && snapshot.Gear[mainHandPosition].ItemID == 0 {
		// An empty main hand holds no weapon buff: missing, as an unbuffed one.
		add("weapon_buff", false)
	} else if card.WeaponBuff.Required && len(snapshot.Gear) == combatantGearEntries {
		if _, temp, ok := snapshot.Gear[mainHandPosition].Enchants(); ok {
			add("weapon_buff", temp != 0 && weaponBuffCounts(r.Catalogue, card.WeaponBuff.Only, temp))
		}
	}
	// A card with nothing ticked, or only an unreadable weapon buff, measures nothing.
	out.Measured = len(out.Required) > 0
	if !out.Measured {
		return PrepCheck{}
	}
	return out
}

// mainHandPosition is the main hand's place in the COMBATANT_INFO gear list.
const mainHandPosition = 15

// weaponBuffCounts: with no list, any temporary enchant counts (class imbues and
// poisons are not catalogue items) unless only retired items carry that id;
// with a list, only the listed items' ids count.
func weaponBuffCounts(catalogue []PrepItem, only []int64, temp int64) bool {
	listed, retired := false, false
	for _, it := range catalogue {
		if it.Category != "weapon" || !slices.Contains(it.TempEnchantIDs, temp) {
			continue
		}
		if len(only) > 0 && !slices.Contains(only, it.ItemID) {
			continue
		}
		if it.Retired {
			retired = true
		} else {
			listed = true
		}
	}
	if len(only) > 0 {
		return listed
	}
	return listed || !retired
}
