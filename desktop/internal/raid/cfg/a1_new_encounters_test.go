package cfg_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
)

// The six encounters enabled in rules 1.7.0: each has one avoidable
// mechanic from a public cross-guild sample and no boss-unit override.
var a1Encounters = []struct {
	id    int64
	name  string
	mech  string
	spell int64
	roles string // as in the source block; empty is every role
}{
	{3341, "Anara Chillwind", "hyjal-anara-collapsing-star", 1271414, ""},
	{3342, "Elder Minderel", "hyjal-elder-minderel-lunar-rage-impact", 1306794, "dps,healer"},
	{3349, "The Wild King", "hyjal-the-wild-king-savage-slam", 1269877, "dps,healer"},
	{3487, "Del'lynar Songwood", "barrow-dellynar-arcane-cascade", 1295641, ""},
	{3490, "Sonya Darkhallow", "barrow-sonya-darkhallow-shadow-barrage", 1305053, ""},
	{3491, "Chillhowl", "barrow-chillhowl-furious-smash", 1304936, ""},
}

// T1.1: the six load and validate, on the disk tree and the embedded tree.
func TestA1NewEncountersLoadAndValidate(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{"../../../../rules/raid", "../../../raidrules/raid_rules"} {
		c, err := cfg.Load(dir)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		for _, want := range a1Encounters {
			e, ok := c.Encounter(want.id)
			if !ok {
				t.Fatalf("%s: encounter %d not enabled", dir, want.id)
			}
			if e.Name != want.name || len(e.BossUnits) != 0 || len(e.MeleeUnits) != 0 || (e.TargetRule != nil) != (want.id == 3342 || want.id == 3349 || want.id == 3490) ||
				e.ThreatResetMs != nil || len(e.ThreatResetSpellIDs) != 0 || strings.TrimSpace(e.Source) == "" {
				t.Errorf("%s: encounter %d shape: %+v", dir, want.id, e)
			}
			if len(e.Mechanics) != 1 {
				t.Fatalf("%s: encounter %d mechanics: %+v", dir, want.id, e.Mechanics)
			}
			m := e.Mechanics[0]
			if m.ID != want.mech || m.Spell.ID != want.spell || !m.Avoidable || strings.Join(m.Roles, ",") != want.roles || m.Charge != "" ||
				m.EvidenceSource.Kind != "real_log" || strings.TrimSpace(m.EvidenceSource.Note) == "" {
				t.Errorf("%s: encounter %d mechanic: %+v", dir, want.id, m)
			}
		}
	}
}

// T1.2: the candidate catalogue is still never read for an encounter.
// Anara Chillwind is in both files; changing her candidate entry (and
// dropping every other candidate) leaves Encounter(3341) as enabled says.
func TestA1CandidateFileNeverRead(t *testing.T) {
	t.Parallel()
	base, err := cfg.LoadFS(shippedRules)
	if err != nil {
		t.Fatal(err)
	}
	want, ok := base.Encounter(3341)
	if !ok || want.Mechanics[0].ID != "hyjal-anara-collapsing-star" {
		t.Fatalf("Encounter(3341) not from the enabled file: %+v", want)
	}
	m := fstest.MapFS{}
	entries, err := fs.ReadDir(shippedRules, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := fs.ReadFile(shippedRules, e.Name())
		if err != nil {
			t.Fatal(err)
		}
		m[e.Name()] = &fstest.MapFile{Data: b}
	}
	cand := string(m["encounters-candidate.json"].Data)
	if !strings.Contains(cand, `"name": "Anara Chillwind"`) {
		t.Fatal("candidate catalogue no longer lists Anara Chillwind")
	}
	m["encounters-candidate.json"] = &fstest.MapFile{Data: []byte(strings.Replace(cand, `"name": "Lunar Mark"`, `"name": "Changed Candidate Ability"`, 1))}
	c, err := cfg.LoadFS(m)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := c.Encounter(3341); !reflect.DeepEqual(got, want) {
		t.Fatalf("candidate edit changed Encounter(3341): %+v", got)
	}
}

// The officer vocabulary lists the six encounters and their pairs: an
// officer entry for each is applied, an unlisted spell on a new encounter is
// an unknown spell (not an unknown encounter), and a new encounter is a
// valid progress boss (its mechanic is then off).
func TestA1HostedOfficerEntriesForNewEncounters(t *testing.T) {
	t.Parallel()
	var parts []string
	for _, e := range a1Encounters {
		parts = append(parts, `{"encounterId":`+itoa(e.id)+`,"spellId":`+itoa(e.spell)+`,"enabled":true,"weight":0.5}`)
	}
	parts = append(parts, `{"encounterId":3341,"spellId":1271413,"enabled":false}`)
	doc := avoidableDocument(t, `{"enabled":true,"abilities":[`+strings.Join(parts, ",")+`],"progressBosses":[3341,3491]}`)
	for _, dir := range []fs.FS{shippedRules, embeddedRules(t)} {
		c, err := cfg.LoadHostedFS(dir, doc)
		if err != nil || !c.RulesSource().Hosted {
			t.Fatalf("document refused: %v", err)
		}
		want := []cfg.HostedRefusal{{Reason: "unknown_avoidable_spell", Path: "$.avoidable.abilities[6].spellId"}}
		if got := c.HostedAvoidableDropped(); !reflect.DeepEqual(got, want) {
			t.Fatalf("dropped %+v, want %+v", got, want)
		}
		for _, e := range a1Encounters {
			wantW, wantN := 0.5, "weight 0.5 set by officers"
			if e.id == 3341 || e.id == 3491 {
				wantW, wantN = 0, "turned off by officers (progress boss)"
			}
			if w, n := c.AvoidableAdjustment(e.id, e.spell); w != wantW || n != wantN {
				t.Errorf("%d/%d: %v %q", e.id, e.spell, w, n)
			}
		}
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// embeddedRules is the generated twin the app embeds.
func embeddedRules(t *testing.T) fs.FS {
	t.Helper()
	return os.DirFS(filepath.Join("..", "..", "..", "raidrules", "raid_rules"))
}
