package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// #163 (d): with consecutive nights from two loggers, upload-only queues the
// main logger's nights and says which night it left out, also when some
// nights were queued (a partial success). The answer the UI test shows on the
// Settings result line is written here.
func TestUploadOnlyPartialSuccessReportsOmittedNights(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, first := raidAutoLog(t, game)
	raidLoggerNightsLog(t, path, first, []string{"Alia-PvP-EU", "Balia-PvP-EU", "Alia-PvP-EU"})
	m, f, dir := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	_, notices, err := b.uploadOnlyInput(path)
	if err != nil || len(notices) != 1 || !strings.Contains(notices[0], "logged by a different character") {
		t.Fatalf("control: find pass notices %q %v", notices, err)
	}
	s, err := raidUploadOnlyCall(b, path)
	if out := os.Getenv("NATIVE_HTML_OUT"); out != "" {
		data, e := json.Marshal(s)
		if e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(out+".upload-only-partial.json", data, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if err != nil || s.Pending != 1 {
		t.Fatalf("partial upload-only not queued: %+v %v", s, err)
	}
	_, in := raidAutoQueued(t, dir)
	if in.Found == nil || len(in.Found.NightIDs) != 2 || in.Found.Logger != "Alia-PvP-EU" {
		t.Fatalf("queued %+v", in.Found)
	}
	data, _ := json.Marshal(s)
	var answer map[string]any
	_ = json.Unmarshal(data, &answer)
	result, _ := answer["Result"].(string)
	if !strings.Contains(result, notices[0]) || !strings.Contains(result, "2 raid nights") {
		t.Fatalf("partial success hides the omitted night: result %q", result)
	}
}

// A full success carries no result line of its own: the status line reports
// the queued upload.
func TestUploadOnlyFullSuccessHasNoOmissionLine(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	path, _ := raidAutoLog(t, game)
	m, f, _ := raidAutoUploads(t, b, true, true)
	m.SetServerScoring(true)
	raidUploadOnlyRole(f, "officer")
	s, err := raidUploadOnlyCall(b, path)
	if err != nil || s.Pending != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	data, _ := json.Marshal(s)
	if strings.Contains(string(data), "not queued") {
		t.Fatalf("full success reports an omission: %s", data)
	}
}
