package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func raidOpeningFixture(t *testing.T) (string, *App, *nativeBridge) {
	t.Helper()
	accountConfigEnv(t)
	game := filepath.Join(t.TempDir(), "_forever_")
	accountSave(t, game, "A#1", "Alpha")
	raidRankSave(t, game, "A#1", officerSave())
	a, b := raidLockApp(t, game, raidTestClock)
	return game, a, b
}

// An unmeasured group member keeps publication fixtures about publication,
// rather than accidentally modelling a fight with no participants or logger.
func raidFixtureMemberCast() []fixture.Field {
	member := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x514}
	fields := append(fixture.Actor(member), fixture.Actor(model.Actor{})...)
	return append(fields, "123", fixture.Text("Invented Group Cast"), "0x1")
}

func raidOpeningLog(t *testing.T, path string, instances ...int64) {
	t.Helper()
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 20, 0, 0, 0, time.UTC)
	for _, instance := range instances {
		fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(instance), fixture.Text(fmt.Sprintf("Training Instance %d", instance)), fixture.Number(1))
		fixture.Write(&raw, at, 3, "ENCOUNTER_START", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(instance))
		fixture.Write(&raw, at.Add(time.Second), 3, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
		at = at.Add(time.Minute)
		fixture.Write(&raw, at, 3, "ENCOUNTER_END", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(1), fixture.Number(60000))
		at = at.Add(time.Minute)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func raidCallHTML(t *testing.T, b *nativeBridge, method string, args ...string) string {
	t.Helper()
	var result any
	var err error
	if len(args) == 0 {
		result, err = b.Call(method, nil)
	} else {
		result, err = b.Call(method, nativeArgs(args[0]))
	}
	if err != nil {
		t.Fatal(err)
	}
	text, ok := result.(string)
	if !ok {
		t.Fatalf("not rendered HTML: %T", result)
	}
	return text
}

func TestRaidPageOpenEmbedded(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	log := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
	raidOpeningLog(t, log, 99, 88)
	before, _ := os.ReadFile(log)
	html := raidCallHTML(t, b, "raidOpen", "")
	c, err := raidConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Training Instance 99", "Scoring " + c.Scoring.Version, `id="raid-night-select"`, `data-raid-officer`} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		if err := os.WriteFile(out+".raid-opened", []byte(html), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(html, "not available yet") {
		t.Fatal("unavailable notice remains")
	}
	html = raidCallHTML(t, b, "raidNight", "1")
	if !strings.Contains(html, "Raids &gt; <bdi>Training Instance 88") {
		t.Fatal("night selection lost")
	}
	html = raidCallHTML(t, b, "raidNight", "-1")
	if !strings.Contains(html, "invalid night selection") {
		t.Fatal("invalid index accepted")
	}
	// Manual path bypasses discovery and opening is read-only.
	manual := filepath.Join(t.TempDir(), "selected.txt")
	raidOpeningLog(t, manual, 77)
	if !strings.Contains(raidCallHTML(t, b, "raidOpen", manual), "Training Instance 77") {
		t.Fatal("manual path ignored")
	}
	after, _ := os.ReadFile(log)
	if !bytes.Equal(before, after) {
		t.Fatal("log changed")
	}
}

// A log often starts with a short visit without a boss. Opening it shows the
// first night that has a night file, and the visit stays selectable.
func TestRaidPageOpensOnFirstNightWithABoss(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
	raidOpeningLog(t, path, 99)
	night, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	at := time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC)
	fixture.Write(&raw, at, 3, "ZONE_CHANGE", fixture.Number(88), fixture.Text("Training Instance 88"), fixture.Number(1))
	member := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x514}
	mob := model.Actor{ID: "Creature-0-1-88-1-7-0000000001", Name: "Training Straggler", Flags: 0xa48}
	for i := range 3 {
		hit := append(append(fixture.Actor(member), fixture.Actor(mob)...), "123", fixture.Text("Invented Hit"), "0x1")
		fixture.Write(&raw, at.Add(time.Duration(i+1)*time.Second), 3, "SPELL_DAMAGE", append(hit, "50", "50", "-1", "1", "0", "0", "0", fixture.Nil, fixture.Nil, fixture.Nil, "ST")...)
	}
	if err := os.WriteFile(path, append(raw.Bytes(), night...), 0600); err != nil {
		t.Fatal(err)
	}
	html := raidCallHTML(t, b, "raidOpen", path)
	if !strings.Contains(html, "Raids &gt; <bdi>Training Instance 99") || !strings.Contains(html, `<option value="1" selected>`) {
		t.Fatal("the log opened on the visit without a boss")
	}
	if html = raidCallHTML(t, b, "raidNight", "0"); !strings.Contains(html, `<option value="0" selected>`) || !strings.Contains(html, "0 boss pulls") {
		t.Fatal("the visit can no longer be selected")
	}
}

// A first boss night whose file was refused is not a bossless visit: the log
// opens on it, so its reason is on screen.
func TestRaidPageOpensOnRefusedBossNight(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
	raidOpeningLog(t, path, 99, 88)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = withDuplicateName(t, raw)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
	if err != nil || len(pages) != 2 || pages[0].NightFileError == "" || pages[1].NightFile.Name == "" {
		t.Fatalf("control: want a refused night, then a saved one: %d pages, %v", len(pages), err)
	}
	html := raidCallHTML(t, b, "raidOpen", path)
	if !strings.Contains(html, `<option value="0" selected>`) || !strings.Contains(html, "Night file not saved: ") {
		t.Fatal("the log opened past the refused boss night")
	}
}

// A visit without a complete boss pull can have its file refused too. It is
// still passed over for the first good night.
func TestRaidPageOpensPastRefusedVisitWithoutABoss(t *testing.T) {
	member := model.Actor{ID: "Player-999-FA001ABC", Name: "Alia-PvP-EU", Flags: 0x514}
	at := time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC)
	visits := map[string]func(*bytes.Buffer){
		"dungeon trash": func(raw *bytes.Buffer) {
			fixture.Write(raw, at, 3, "ZONE_CHANGE", fixture.Number(329), fixture.Text("Training Dungeon"), fixture.Number(1))
			mob := model.Actor{ID: "Creature-0-1-329-1-7-0000000001", Name: "Training Straggler", Flags: 0xa48}
			for i := range 3 {
				hit := append(append(fixture.Actor(member), fixture.Actor(mob)...), "123", fixture.Text("Invented Hit"), "0x1")
				fixture.Write(raw, at.Add(time.Duration(i+1)*time.Second), 3, "SPELL_DAMAGE", append(hit, "50", "50", "-1", "1", "0", "0", "0", fixture.Nil, fixture.Nil, fixture.Nil, "ST")...)
			}
			fixture.Write(raw, at.Add(4*time.Second), 3, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
		},
		"boss pull without an end": func(raw *bytes.Buffer) {
			fixture.Write(raw, at, 3, "ZONE_CHANGE", fixture.Number(88), fixture.Text("Training Instance 88"), fixture.Number(1))
			fixture.Write(raw, at, 3, "ENCOUNTER_START", fixture.Number(42), fixture.Text("Training Colossus"), fixture.Number(1), fixture.Number(10), fixture.Number(88))
			fixture.Write(raw, at.Add(time.Second), 3, "SPELL_CAST_SUCCESS", raidFixtureMemberCast()...)
		},
	}
	for name, write := range visits {
		t.Run(name, func(t *testing.T) {
			game, _, b := raidOpeningFixture(t)
			path := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
			raidOpeningLog(t, path, 99)
			night, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var visit bytes.Buffer
			write(&visit)
			raw := append(withDuplicateName(t, visit.Bytes()), night...)
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			pages, err := readRaidPages(bytes.NewReader(raw), nil, b.raidRules)
			if err != nil || len(pages) != 2 || pages[0].NightFileError == "" || pages[1].NightFile.Name == "" {
				t.Fatalf("control: want a refused visit, then a saved night: %d pages, %v", len(pages), err)
			}
			if html := raidCallHTML(t, b, "raidOpen", path); !strings.Contains(html, `<option value="1" selected>`) {
				t.Fatal("the log opened on the refused visit without a boss")
			}
		})
	}
}

func TestRaidPageConfigFailure(t *testing.T) {
	_, a, old := raidOpeningFixture(t)
	old.Close()
	loads := 0
	picks := 0
	b := newNativeBridge(a, true, nativeServices{raidConfig: func() (cfg.Config, error) { loads++; return cfg.Config{}, errors.New("scoring.json: <invalid>") }, chooseFile: func(context.Context, string) (string, error) { picks++; return "", nil }})
	t.Cleanup(b.Close)
	if loads != 1 {
		t.Fatal("config not loaded at bridge startup")
	}
	for _, method := range []string{"raidPage", "raidChooseLog", "raidChooseOfficer"} {
		html := raidCallHTML(t, b, method)
		if !strings.Contains(html, "scoring.json: &lt;invalid&gt;") || strings.Contains(html, `id="raid-ranked"`) || strings.Contains(html, `id="raid-open"`) {
			t.Fatal("config error hidden or night/actions rendered")
		}
	}
	if loads != 1 || picks != 0 {
		t.Fatal("config retried or picker opened after failure")
	}
}

func TestRaidPageOfficerPicker(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	log := filepath.Join(t.TempDir(), "selected.txt")
	raidOpeningLog(t, log, 99)
	prediction := filepath.Join(t.TempDir(), "officer.json")
	picks := 0
	b.services.chooseFile = func(_ context.Context, kind string) (string, error) {
		picks++
		if kind == "log" {
			return log, nil
		}
		return prediction, nil
	}
	raidCallHTML(t, b, "raidChooseLog")
	for _, name := range []string{"First Officer", "Second Officer"} {
		body := []byte("\xef\xbb\xbf" + `{"version":1,"officer":"` + name + `","top":[" Alia-PvP-EU "],"bottom":["Bram-PvP-EU"]}`)
		if err := os.WriteFile(prediction, body, 0600); err != nil {
			t.Fatal(err)
		}
		html := raidCallHTML(t, b, "raidChooseOfficer")
		if !strings.Contains(html, name) {
			t.Fatal("chosen file not parsed/rendered anew")
		}
		after, _ := os.ReadFile(prediction)
		if !bytes.Equal(body, after) {
			t.Fatal("prediction changed")
		}
	}
	os.WriteFile(prediction, []byte(`{"version":2}`), 0600)
	html := raidCallHTML(t, b, "raidOfficerFile", prediction)
	if !strings.Contains(html, "Officer file:") || strings.Contains(html, "Second Officer") || !strings.Contains(html, `id="raid-ranked"`) {
		t.Fatal("parser refusal hidden or old comparison retained")
	}
	if strings.Contains(raidCallHTML(t, b, "raidPage"), "Second Officer") {
		t.Fatal("comparison persisted")
	}
	b.services.chooseFile = func(context.Context, string) (string, error) { return "", nil }
	if text, err := b.Call("raidChooseOfficer", nil); err != nil || text != nil {
		t.Fatal("cancel changed the page")
	}
	if picks != 3 {
		t.Fatal("picker path bypassed")
	}
	data, _ := os.ReadFile(filepath.Join(game, "WTF", "Account", "A#1", "SavedVariables", "RelaxRaid.lua"))
	if string(data) != officerSave() {
		t.Fatal("save changed")
	}
}

func TestRaidPageOpeningAdmission(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	picks := 0
	b.services.chooseFile = func(context.Context, string) (string, error) { picks++; return "", nil }
	raidRankSave(t, game, "A#1", strings.Replace(officerSave(), `"officer"`, `"member"`, 1))
	for _, method := range []string{"raidOpen", "raidNight", "raidOfficerFile", "raidChooseLog", "raidChooseOfficer"} {
		args := nativeArgs("missing")
		if strings.Contains(method, "Choose") {
			args = nil
		}
		got, err := b.Call(method, args)
		if err == nil || got != nil || !strings.Contains(err.Error(), "locked") {
			t.Fatalf("%s bypassed admission: %v", method, err)
		}
	}
	if picks != 0 {
		t.Fatal("locked chooser invoked")
	}
}

func TestRaidPagePickerContextChange(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	accountSave(t, game, "B#2", "Beta")
	raidRankSave(t, game, "B#2", officerSave())
	log := filepath.Join(t.TempDir(), "selected.txt")
	raidOpeningLog(t, log, 99)
	started, release := make(chan struct{}), make(chan struct{})
	b.services.chooseFile = func(context.Context, string) (string, error) { close(started); <-release; return log, nil }
	done := make(chan error, 1)
	go func() {
		got, err := b.Call("raidChooseLog", nil)
		if got != nil {
			err = errors.New("stale picker returned content")
		}
		done <- err
	}()
	<-started
	if _, err := b.Call("selectAccount", nativeArgs("B#2")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Call("selectAccount", nativeArgs("A#1")); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "selection changed") {
		t.Fatalf("stale chooser accepted: %v", err)
	}
}
