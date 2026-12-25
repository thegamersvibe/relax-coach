package main

import (
	"os"
	"strings"
	"testing"
)

func gearTestChar(t *testing.T, body string) CharView {
	t.Helper()
	vars, err := ParseSavedVariables(`ForeverCoachDB = {schema=1, chars={ ["Probe-Test"]={` + body + `} } }`)
	if err != nil {
		t.Fatal(err)
	}
	chars := buildChars(M(vars["ForeverCoachDB"]))
	if len(chars) != 1 {
		t.Fatalf("character count = %d", len(chars))
	}
	return chars[0]
}

func gearTestSlot(t *testing.T, c CharView, name string) SlotView {
	t.Helper()
	for _, slot := range c.Slots {
		if slot.Name == name {
			return slot
		}
	}
	t.Fatalf("missing slot %q", name)
	return SlotView{}
}

func TestGearViewUncachedItemKeepsIdentity(t *testing.T) {
	c := gearTestChar(t, `snapshot={name="Probe",level=20,class="WARRIOR",xpMax=10000,
		equipped={[5]={id=987654}}, equipmentState={[5]="equipped"}},
		gear={status="ok",slots={[5]={scoreStatus="unknown"}}}`)
	s := gearTestSlot(t, c, "Chest")
	if !s.Equipped || s.Item != "Item #987654 (name pending)" || s.GapPct != -1 || s.Status != "unknown" {
		t.Fatalf("uncached equipped item lost identity or was scored: %+v", s)
	}
	html, err := renderReportBody(View{Chars: []CharView{c}})
	if err != nil || !strings.Contains(html, "Item #987654 (name pending)") {
		t.Fatalf("equipped ID not shown in actual report: %v", err)
	}
	if !strings.Contains(html, "Not scored for this spec") {
		t.Fatal("unknown tooltip falsely asserts the item is absent from the provider")
	}
}

func TestGearViewUnreadableNeverClaimsEmpty(t *testing.T) {
	c := gearTestChar(t, `snapshot={name="Probe",level=20,class="WARRIOR",xpMax=10000,
		equipped={}, equipmentState={[5]="unreadable",[6]="empty"}},
		gear={status="ok",slots={[5]={scoreStatus="empty",gapPct=100,best={name="Test chest"}},[6]={scoreStatus="empty"}}}`)
	s := gearTestSlot(t, c, "Chest")
	if s.Status != "unreadable" || s.GapPct != -1 || c.GearEmpty != 0 {
		t.Fatalf("unreadable slot was classified as empty or scored: slot=%+v empty=%d", s, c.GearEmpty)
	}
	var html strings.Builder
	if err := reportTemplate.ExecuteTemplate(&html, "slot", s); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html.String(), ">Empty<") || !strings.Contains(html.String(), "Not read") {
		t.Fatalf("unreadable slot render is misleading: %s", html.String())
	}
	var emptyHTML strings.Builder
	if err := reportTemplate.ExecuteTemplate(&emptyHTML, "slot", gearTestSlot(t, c, "Waist")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(emptyHTML.String(), ">Empty<") {
		t.Fatal("confirmed empty slot no longer shows Empty")
	}
}

func TestGearViewLegacyUncapturedSlotsSuppressFalseAdvice(t *testing.T) {
	c := gearTestChar(t, `reason="logout",snapshot={name="Probe",level=17,class="WARRIOR",xpMax=0,money=0,
		equipped={},bags={},baginfo={slots=0}},
		gear={status="ok",slots={[5]={scoreStatus="empty",gapPct=100,best={name="Test chest"}}}},
		findings={{area="Gear",text="Empty Chest slot"},{area="Build",text="Keep valid build finding"}}`)
	if c.GearStatus != "unavailable" || c.GearEmpty != 0 || c.GearNote == "" {
		t.Fatalf("old incomplete save was treated as valid empty inventory: %+v", c)
	}
	for _, f := range c.Findings {
		if f.Text == "Empty Chest slot" {
			t.Fatal("old saved empty-slot advice still presented despite unknown equipment")
		}
	}
	if c.Counts["Gear"] != 0 || c.Counts["Build"] != 1 {
		t.Fatalf("finding counts weren't recalculated: %v", c.Counts)
	}
}

func TestGearViewLegacyStatEstimateIsNotComparable(t *testing.T) {
	c := gearTestChar(t, `snapshot={name="Probe",level=20,class="WARRIOR",xpMax=10000,
		equipped={[5]={id=987654},[10]={id=12345}},
		equipmentState={[1]="empty",[2]="empty",[3]="empty",[15]="empty",[5]="equipped",[9]="empty",[10]="equipped",[6]="empty",[7]="empty",[8]="empty",[11]="empty",[12]="empty",[13]="empty",[14]="empty",[16]="empty",[17]="empty",[18]="empty"}},
		gear={status="ok",slots={[5]={scoreStatus="estimated",score=2.15,gapPct=92,best={name="Test chest"}},[10]={scoreStatus="known",score=50,gapPct=50,best={name="Test gloves"}}},
		owned={{inv=5,label="Chest",name="Test bag chest",gain=100},{inv=10,label="Hands",name="Test bag gloves",gain=50}}},
		findings={{area="Gear",text="Chest: Test chest is 92% better"},{area="Gear",text="Upgrade in your bags: Test bag chest for Chest"},
		{area="Gear",text="Hands: Test gloves is 50% better"},{area="Build",text="Keep valid build finding"}}`)
	s := gearTestSlot(t, c, "Chest")
	if s.Status != "unknown" || s.GapPct != -1 || !s.Equipped || c.GearUpgrades != 1 {
		t.Fatalf("legacy stat units used for pipeline percentage: %+v upgrades=%d", s, c.GearUpgrades)
	}
	if c.Counts["Gear"] != 1 || c.Counts["Build"] != 1 || len(c.Owned) != 1 || c.Owned[0].Slot != "Hands" {
		t.Fatalf("incomparable saved advice survived or valid advice lost: findings=%+v owned=%+v", c.Findings, c.Owned)
	}
}

func TestGearViewLayoutStatusSaysFormatChanged(t *testing.T) {
	c := gearTestChar(t, `snapshot={name="Probe",level=51,class="WARRIOR",xpMax=10000, equipped={}},
		gear={status="layout",slots={}}`)
	if !strings.Contains(c.GearNote, "GearQuest changed its data format") || strings.Contains(c.GearNote, "enable") {
		t.Fatalf("layout status note = %q", c.GearNote)
	}
}

func TestGearViewHiddenPercentStillCountsUpgrade(t *testing.T) {
	c := gearTestChar(t, `snapshot={name="Probe",level=20,class="WARRIOR",xpMax=10000,
		equipped={[5]={id=1001},[7]={id=1002}}, equipmentState={[5]="equipped",[7]="equipped"}},
		gear={status="ok",slots={[5]={scoreStatus="known",score=10,gapPct=100,pctHidden=true,best={name="Test chest"}},
			[7]={scoreStatus="known",score=10,gapPct=40,best={name="Test legs"}}}}`)
	chest, legs := gearTestSlot(t, c, "Chest"), gearTestSlot(t, c, "Legs")
	if chest.GapPct != -1 || legs.GapPct != 40 || c.GearUpgrades != 2 {
		t.Fatalf("hidden percentage shown or upgrade lost: chest=%d legs=%d upgrades=%d", chest.GapPct, legs.GapPct, c.GearUpgrades)
	}
}

// One clamp rule with the addon (G.PctText): a gain above 100 reads ">100%"; a bag upgrade's percentage is
// hidden when too few slots are scored.
func TestGearViewPercentClampAndHiddenBagPercent(t *testing.T) {
	c := gearTestChar(t, `snapshot={name="Probe",level=51,class="WARRIOR",xpMax=10000,
		equipped={[18]={id=1008},[5]={id=1004}}, equipmentState={[18]="equipped",[5]="equipped",[11]="empty",[2]="empty"}},
		gear={status="ok",slots={[18]={id=1008,scoreStatus="known",score=100,gapPct=300,best={id=9001,name="Big Gun"}},
			[5]={id=1004,scoreStatus="known",score=100,gapPct=45,best={id=9002,name="Chest"}}},
		owned={{id=9003,name="Bag Ring",label="Ring 1",inv=11,gain=250},{id=9004,name="Bag Neck",label="Neck",inv=2,gain=20,pctHidden=true}}}`)
	if s := gearTestSlot(t, c, "Ranged"); s.GapText != ">100%" || s.GapPct != 100 {
		t.Fatalf("300%% gain: want >100%% text and colour 100, got %+v", s)
	}
	if s := gearTestSlot(t, c, "Chest"); s.GapText != "45%" {
		t.Fatalf("45%% gain text: %+v", s)
	}
	if len(c.Owned) != 2 || c.Owned[0].GainText != "+>100%" || c.Owned[1].GainText != "" {
		t.Fatalf("owned gain text: %+v", c.Owned)
	}
	html, err := renderReportBody(View{Chars: []CharView{c}})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.NewReplacer("&#43;", "+", "&gt;", ">").Replace(html) // the template escapes + and >
	if !strings.Contains(text, "about +>100%") || !strings.Contains(text, "+>100%</div>") || strings.Contains(text, "300%") ||
		strings.Contains(text, "about +20%") {
		t.Fatal("report shows an unclamped or hidden percentage")
	}
}

// While several talent guides fit, the addon saves the source "unclear": the report must not show the spec as certain.
func TestReportSaysSpecNotSureYet(t *testing.T) {
	for source, want := range map[string]string{"unclear": " · not sure yet</span>", "default": " · default</span>", "talents": "</span>", "manual": "</span>"} {
		c := gearTestChar(t, `snapshot={name="Probe",level=22,class="PALADIN",xpMax=10000}, gear={status="ok",spec="holy",specSource="`+source+`",slots={}}`)
		html, err := renderReportBody(View{Chars: []CharView{c}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(html, `Where the spec came from: `+source+`">Spec <b>Holy</b>`+want) {
			t.Errorf("%s: spec chip should end in %q", source, want)
		}
	}
}

// bagCard renders the report and returns the "Already in your bags" card.
func bagCard(t *testing.T, c CharView) string {
	t.Helper()
	html, err := renderReportBody(View{Chars: []CharView{c}})
	if err != nil {
		t.Fatal(err)
	}
	_, card, found := strings.Cut(html, "<h3>Already in your bags</h3>")
	card, _, closed := strings.Cut(card, "</div>")
	if !found || !closed {
		t.Fatal("no bags card in the report")
	}
	return strings.TrimSpace(card)
}

func bagChar(t *testing.T, owned string) CharView {
	t.Helper()
	return gearTestChar(t, `snapshot={name="Probe",level=60,class="WARRIOR",
		equipped={[1]={id=1001},[2]={id=1002},[5]={id=1003}}, equipmentState={[1]="equipped",[2]="equipped",[5]="equipped"}},
		gear={status="ok",slots={[1]={scoreStatus="known"},[2]={scoreStatus="known"},[5]={scoreStatus="known"}},owned={`+owned+`}}`)
}

// test/gear_owned_save.lua is what the addon's Gear.lua really saves: test/gear_test.py runs it and compares.
func TestGearViewBagNoteFromAddonSave(t *testing.T) {
	data, err := os.ReadFile("../test/gear_owned_save.lua")
	if err != nil {
		t.Fatal(err)
	}
	vars, err := ParseSavedVariables(string(data))
	if err != nil {
		t.Fatal(err)
	}
	chars := buildChars(M(vars["ForeverCoachDB"]))
	if len(chars) != 1 {
		t.Fatalf("character count = %d", len(chars))
	}
	want := `<ul class="owned"><li><b>Plain Neck</b> → Neck <span class="gscore">about &#43;50%</span></li>` +
		`<li><b>Bag Helm</b> → Head <span class="gscore">about &#43;67%</span> <span class="gscore">(needs Blacksmithing 225 to wear it; check your rank)</span></li></ul>`
	if got := bagCard(t, chars[0]); got != want {
		t.Fatalf("bags card:\n got %s\nwant %s", got, want)
	}
}

func TestGearViewBagItemsWithNoteComeLast(t *testing.T) {
	c := bagChar(t, `{name="A",label="Head",gain=90,note="first note"},{name="B",label="Neck",gain=40},
		{name="C",label="Chest",gain=30,note="second note"},{name="D",label="Chest",gain=20}`)
	var got string
	for _, o := range c.Owned {
		got += o.Name
	}
	if got != "BDAC" {
		t.Fatalf("bag items in order %s, want BDAC: those with a note last, otherwise as saved", got)
	}
}

func TestGearViewBagNoteIsText(t *testing.T) {
	card := bagCard(t, bagChar(t, `{name="A",label="Head",gain=90,pctHidden=true,note="needs <b>Smithing</b> 225"}`))
	if !strings.Contains(card, `<span class="gscore">(needs &lt;b&gt;Smithing&lt;/b&gt; 225)</span>`) || strings.Contains(card, "<b>Smithing") {
		t.Fatalf("note is not shown as plain text: %s", card)
	}
}

const betterLine = "Honored Rifle scores higher: asks for Thorium Brotherhood Honored; check your standing"

// test/gear_better_save.lua is what the addon really saves for a known gun and a better reward whose standing can't be read.
func TestGearViewBetterRewardFromAddonSave(t *testing.T) {
	data, err := os.ReadFile("../test/gear_better_save.lua")
	if err != nil {
		t.Fatal(err)
	}
	vars, err := ParseSavedVariables(string(data))
	if err != nil {
		t.Fatal(err)
	}
	chars := buildChars(M(vars["ForeverCoachDB"]))
	if len(chars) != 1 {
		t.Fatalf("character count = %d", len(chars))
	}
	html, err := renderReportBody(View{Chars: chars})
	if err != nil {
		t.Fatal(err)
	}
	for place, want := range map[string]string{
		"slot": `Upgrade: <b>Plain Rifle</b><br>here (Un&#39;Goro Crater)<br>Bought from Synthetic Smith.<br><span class="gscore">` + betterLine + `</span></div>`,
		"tip":  `<div class="h">Plain Rifle — Bought from Synthetic Smith.</div><div class="gscore">` + betterLine + `</div>`,
	} {
		if strings.Count(html, want) != 1 {
			t.Errorf("%s: the reward is not below the known gun; want %s", place, want)
		}
	}
	if n := strings.Count(html, betterLine); n != 2 {
		t.Errorf("line shown %d times, want once at the slot and once at the tip", n)
	}
}

func betterReport(t *testing.T, line string, tips int) string {
	t.Helper()
	slot, finding := "", ""
	if line != "" {
		slot, finding = `,better={id=9,text="`+line+`"}`, `,better="`+line+`"`
	}
	findings := strings.Repeat(`{impact=60,area="Gear",text="Ranged: A is 20% better",fix="A"`+finding+`},`, tips)
	c := gearTestChar(t, `snapshot={name="Probe",level=60,class="WARRIOR",equipped={[18]={id=1}},equipmentState={[18]="equipped"}},
		findings={`+findings+`},gear={status="ok",slots={[18]={scoreStatus="known",gapPct=20,best={name="A",how="B"}`+slot+`}}}`)
	html, err := renderReportBody(View{Chars: []CharView{c}})
	if err != nil {
		t.Fatal(err)
	}
	return html
}

// Four tips: three in "Do these next", one in "Everything else".
func TestGearViewBetterRewardIsTextInBothLists(t *testing.T) {
	html := betterReport(t, "<b>Rifle</b> scores higher", 4)
	if n := strings.Count(html, "&lt;b&gt;Rifle&lt;/b&gt; scores higher"); n != 5 || strings.Contains(html, "<b>Rifle</b>") {
		t.Fatalf("line shown as text %d times, want 5 (four tips and the slot)", n)
	}
}

// The expected texts are what 2.0.0 writes.
func TestGearViewWithoutBetterRewardUnchanged(t *testing.T) {
	html := betterReport(t, "", 4)
	if !strings.Contains(html, `Upgrade: <b>A</b><br>B</div>`) || strings.Count(html, `<div class="h">A</div>`) != 4 || strings.Contains(html, `<div class="gscore">`) {
		t.Fatal("a save without the line gives another page")
	}
}

// slotTip renders the report and returns the tooltip of the one slot that has a pick.
func slotTip(t *testing.T, c CharView) string {
	t.Helper()
	html, err := renderReportBody(View{Chars: []CharView{c}})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(html, `<div class="tip">Upgrade: `); n != 1 {
		t.Fatalf("%d slots with a pick, want 1", n)
	}
	_, tip, _ := strings.Cut(html, `<div class="tip">Upgrade: `)
	tip, _, _ = strings.Cut(tip, "</div>")
	return tip
}

func noteTip(t *testing.T, notes string) string {
	t.Helper()
	return slotTip(t, gearTestChar(t, `snapshot={name="Probe",level=60,class="WARRIOR",equipped={[1]={id=1}},equipmentState={[1]="equipped"}},
		gear={status="ok",slots={[1]={scoreStatus="known",gapPct=20,best={name="A",how="B",where="C"`+notes+`}}}}`))
}

// test/gear_slot_note_save.lua is what the addon really saves for a pick in the bags whose profession rank can't be read.
func TestGearViewSlotNoteFromAddonSave(t *testing.T) {
	data, err := os.ReadFile("../test/gear_slot_note_save.lua")
	if err != nil {
		t.Fatal(err)
	}
	vars, err := ParseSavedVariables(string(data))
	if err != nil {
		t.Fatal(err)
	}
	chars := buildChars(M(vars["ForeverCoachDB"]))
	if len(chars) != 1 {
		t.Fatalf("character count = %d", len(chars))
	}
	const note = ` <span class="gscore">(needs Blacksmithing 225 to wear it; check your rank)</span>`
	if tip := slotTip(t, chars[0]); !strings.HasPrefix(tip, "<b>Bag Helm</b>"+note+"<br>") {
		t.Errorf("the slot's tooltip has no note behind the name: %s", tip)
	}
	if card := bagCard(t, chars[0]); !strings.Contains(card, note) {
		t.Errorf("the bags card has another note: %s", card)
	}
}

// Several notes are joined as in the game window (Audit.lua), and shown as text.
func TestGearViewSlotNotesJoinedAsText(t *testing.T) {
	want := `<b>A</b> <span class="gscore">(asks for &lt;b&gt;X&lt;/b&gt;; needs Y)</span><br>C<br>B`
	if got := noteTip(t, `,notes={"asks for <b>X</b>","needs Y"}`); got != want {
		t.Fatalf("tooltip:\n got %s\nwant %s", got, want)
	}
}

// The expected text is what 2.0.0 writes.
func TestGearViewSlotWithoutNotesUnchanged(t *testing.T) {
	for _, notes := range []string{"", ",notes={}"} {
		if got := noteTip(t, notes); got != "<b>A</b><br>C<br>B" {
			t.Errorf("tooltip without a note (%q): %s", notes, got)
		}
	}
}

// The expected text is the card as 2.0.0 writes it.
func TestGearViewBagCardWithoutNoteUnchanged(t *testing.T) {
	want := `<ul class="owned"><li><b>A</b> → Head <span class="gscore">about &#43;&gt;100%</span></li><li><b>B</b> → Neck </li></ul>`
	for _, note := range []string{"", `,note=""`} {
		got := bagCard(t, bagChar(t, `{name="A",label="Head",gain=250`+note+`},{name="B",label="Neck",gain=40,pctHidden=true`+note+`}`))
		if got != want {
			t.Errorf("bags card without a note (%q):\n got %s\nwant %s", note, got, want)
		}
	}
}
