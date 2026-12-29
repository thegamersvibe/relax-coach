// Package wclog rebuilds a combat log from a Warcraft Logs report.
//
// Warcraft Logs does not hand out the log a player uploaded, only the report's
// events, so the result is a reconstruction: it covers the report's pulls and
// nothing between them, and it lacks what the site drops (failed casts, server
// ids). Marker, on the file's second line, says so to every later reader.
package wclog

import (
	"bufio"
	"bytes"
	"io"
)

// Marker is the event name of the line naming the source report. The decoder
// counts it as an unknown event and scoring ignores it.
const Marker = "RELAX_REBUILT_FROM_WARCRAFTLOGS"

// IsRebuilt reports whether a log holds a line Writer marked, anywhere in it:
// a rebuilt log pasted behind another one still counts.
func IsRebuilt(r io.Reader) (bool, error) {
	mark := []byte("  " + Marker + ",")
	b := bufio.NewReader(r)
	for {
		line, err := b.ReadSlice('\n')
		if bytes.Contains(line, mark) {
			return true, nil
		}
		if err == io.EOF {
			return false, nil
		}
		if err != nil && err != bufio.ErrBufferFull { // a longer line goes on; the mark starts one
			return false, err
		}
	}
}

type Actor struct {
	ID       int64  `json:"id"`
	GameID   int64  `json:"gameID"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	PetOwner int64  `json:"petOwner"`
	Server   string `json:"server"`
}

type Ability struct {
	GameID int64  `json:"gameID"`
	Name   string `json:"name"`
	Type   string `json:"type"` // the spell school mask, in decimal
}

type unitRef struct {
	ID int64 `json:"id"`
}

type Fight struct {
	ID        int64   `json:"id"`
	Encounter int64   `json:"encounterID"`
	Original  int64   `json:"originalEncounterID"` // set when Encounter is 0: a reset pull
	StartTime float64 `json:"startTime"`
	EndTime   float64 `json:"endTime"`
	GameZone  *struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"gameZone"`
	FriendlyPlayers []int64   `json:"friendlyPlayers"`
	EnemyPlayers    []int64   `json:"enemyPlayers"`
	FriendlyNPCs    []unitRef `json:"friendlyNPCs"`
	EnemyNPCs       []unitRef `json:"enemyNPCs"`
	EnemyPets       []unitRef `json:"enemyPets"`
}

type Report struct {
	Code      string  `json:"code"`
	Title     string  `json:"title"`
	StartTime float64 `json:"startTime"` // UTC milliseconds
	EndTime   float64 `json:"endTime"`
	Region    struct {
		Slug string `json:"slug"`
	} `json:"region"`
	MasterData struct {
		Actors    []Actor   `json:"actors"`
		Abilities []Ability `json:"abilities"`
	} `json:"masterData"`
	Fights []Fight `json:"fights"`
}

type resource struct {
	Amount float64 `json:"amount"`
	Max    float64 `json:"max"`
	Type   int64   `json:"type"`
	Cost   float64 `json:"cost"`
}

type item struct {
	ID        int64 `json:"id"`
	Level     int64 `json:"itemLevel"`
	Permanent int64 `json:"permanentEnchant"`
	Temporary int64 `json:"temporaryEnchant"`
	OnUse     int64 `json:"onUseEnchant"`
}

// Event is one Warcraft Logs event; which fields are set depends on Type.
type Event struct {
	Timestamp        float64 `json:"timestamp"` // milliseconds into the report
	Type             string  `json:"type"`
	Fight            int64   `json:"fight"`
	Source           int64   `json:"sourceID"`
	SourceInstance   int64   `json:"sourceInstance"`
	Target           int64   `json:"targetID"`
	TargetInstance   int64   `json:"targetInstance"`
	Attacker         int64   `json:"attackerID"`
	AttackerInstance int64   `json:"attackerInstance"`
	Ability          int64   `json:"abilityGameID"`
	ExtraAbility     int64   `json:"extraAbilityGameID"`
	HitType          int64   `json:"hitType"`
	Amount           int64   `json:"amount"`
	Unmitigated      int64   `json:"unmitigatedAmount"`
	Overkill         int64   `json:"overkill"`
	Overheal         int64   `json:"overheal"`
	Absorbed         int64   `json:"absorbed"`
	Blocked          int64   `json:"blocked"`
	Resisted         int64   `json:"resisted"`
	Tick             bool    `json:"tick"`
	Melee            bool    `json:"melee"`
	IsBuff           bool    `json:"isBuff"`
	IsAoE            bool    `json:"isAoE"`
	Feign            bool    `json:"feign"`
	Stack            int64   `json:"stack"`
	ExtraAttacks     int64   `json:"extraAttacks"`

	ResourceChange     int64 `json:"resourceChange"`
	ResourceChangeType int64 `json:"resourceChangeType"`
	OtherChange        int64 `json:"otherResourceChange"`
	MaxResource        int64 `json:"maxResourceAmount"`
	Waste              int64 `json:"waste"`

	// The unit the advanced fields describe: 1 source, 2 target, 0 none.
	ResourceActor int64      `json:"resourceActor"`
	Resources     []resource `json:"classResources"`
	HP            int64      `json:"hitPoints"`
	HPMax         int64      `json:"maxHitPoints"`
	AttackPower   int64      `json:"attackPower"`
	SpellPower    int64      `json:"spellPower"`
	Armor         int64      `json:"armor"`
	Shield        int64      `json:"absorb"`
	X             int64      `json:"x"`
	Y             int64      `json:"y"`
	Facing        int64      `json:"facing"`
	MapID         int64      `json:"mapID"`
	Level         int64      `json:"itemLevel"`

	EncounterID int64  `json:"encounterID"`
	Name        string `json:"name"`
	Difficulty  int64  `json:"difficulty"`
	Size        int64  `json:"size"`
	Kill        bool   `json:"kill"`

	Gear  []item `json:"gear"`
	Auras []struct {
		Source  int64 `json:"source"`
		Ability int64 `json:"ability"`
		Stacks  int64 `json:"stacks"`
	} `json:"auras"`
	Talents []struct {
		ID   int64 `json:"id"`
		Rank int64 `json:"rank"`
		Node int64 `json:"nodeID"`
	} `json:"talentTree"`
	Stats
}

// Stats are COMBATANT_INFO's numbers.
type Stats struct {
	Faction       int64 `json:"faction"`
	Strength      int64 `json:"strength"`
	Agility       int64 `json:"agility"`
	Stamina       int64 `json:"stamina"`
	Intellect     int64 `json:"intellect"`
	Spirit        int64 `json:"spirit"`
	Dodge         int64 `json:"dodge"`
	Parry         int64 `json:"parry"`
	Block         int64 `json:"block"`
	CritMelee     int64 `json:"critMelee"`
	CritRanged    int64 `json:"critRanged"`
	CritSpell     int64 `json:"critSpell"`
	Speed         int64 `json:"speed"`
	Leech         int64 `json:"leech"`
	HasteMelee    int64 `json:"hasteMelee"`
	HasteRanged   int64 `json:"hasteRanged"`
	HasteSpell    int64 `json:"hasteSpell"`
	Avoidance     int64 `json:"avoidance"`
	Mastery       int64 `json:"mastery"`
	VersDamage    int64 `json:"versatilityDamageDone"`
	VersHealing   int64 `json:"versatilityHealingDone"`
	VersReduction int64 `json:"versatilityDamageReduction"`
	Spec          int64 `json:"specID"`
}
