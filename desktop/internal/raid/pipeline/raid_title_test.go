package pipeline

import (
	"bytes"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/logfmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The log names the area the raid last stood in (2981: "The Rootspire"), so
// the listing prefers the configured name of the instance id.
func TestPageTitlePrefersConfiguredInstanceName(t *testing.T) {
	for _, tc := range []struct {
		name     string
		instance int64
		logged   string
		want     string
	}{
		{"configured-id-over-log-area", 2981, "The Rootspire", "Hyjal Summit"},
		{"configured-id-without-log-name", 2981, "", "Hyjal Summit"},
		{"unlisted-id-keeps-log-name", 99052, "Synthetic Other Halls", "Synthetic Other Halls"},
		{"unlisted-id-without-log-name", 99052, "", "Unlisted instance 99052"},
		{"no-id-keeps-log-name", 0, "Synthetic Other Halls", "Synthetic Other Halls"},
		{"no-id-without-log-name", 0, "", "Unlisted instance 0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pull := model.Fight{ID: "invented-pull", StartMs: 1000, EndMs: 2000, Events: []model.Event{{}}}
			p, err := BuildPage(fights.Run{InstanceID: tc.instance, InstanceName: tc.logged, StartMs: 1000, EndMs: 2000, Fights: []model.Fight{pull}}, logfmt.ParseReport{}, nil, testConfig(t), Options{Engine: "test", PackFormats: []int{}})
			if err != nil {
				t.Fatal(err)
			}
			if p.Title != tc.want {
				t.Errorf("title=%q want %q", p.Title, tc.want)
			}
		})
	}
}

// The configured name is display only: the night file keeps the log's text,
// and no label changes a byte of it (its hash is the night's revision).
func TestConfiguredInstanceNameStaysOutOfNightFile(t *testing.T) {
	raw := bytes.Replace(hyjalLog(t), []byte(fixture.Text("Synthetic Summit")), []byte(fixture.Text("The Rootspire")), 1)
	read := func(label string) Page {
		t.Helper()
		c := testConfig(t)
		c.Instances.Instances = append([]cfg.Instance(nil), c.Instances.Instances...)
		found := false
		for i := range c.Instances.Instances {
			if c.Instances.Instances[i].ID == 2981 {
				c.Instances.Instances[i].Name, found = label, true
			}
		}
		if !found {
			t.Fatal("2981 is not configured")
		}
		pages, err := ReadPages(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
		if err != nil || len(pages) != 1 {
			t.Fatalf("pages=%d err=%v", len(pages), err)
		}
		return pages[0]
	}
	summit, logged := read("Hyjal Summit"), read("The Rootspire")
	if summit.Title != "Hyjal Summit" {
		t.Errorf("title=%q want %q", summit.Title, "Hyjal Summit")
	}
	if !bytes.Contains(summit.NightFile.Bytes, []byte(`"raid":{"instanceId":2981,"name":"The Rootspire"}`)) {
		t.Error("night file does not carry the log's own name")
	}
	if !bytes.Equal(summit.NightFile.Bytes, logged.NightFile.Bytes) {
		t.Error("the configured name changed the night file")
	}
}
