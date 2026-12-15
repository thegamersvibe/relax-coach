package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/raidrules"
)

const (
	officerReaderSiteEnv = "RELAX_TEST_OFFICER_READER_SITE"
	officerReaderHomeEnv = "RELAX_TEST_OFFICER_READER_HOME"
)

var officerReaderLine = regexp.MustCompile(`officer-reader: (\S+) water=(\S+) "([^"]*)" spit=(\S+) "([^"]*)"`)

// The app is the reader of the officer avoidable section: a document carrying
// it is downloaded, cached and loaded at start by the same path scoring uses
// (refreshHostedRules -> raidConfig), and its switch reaches the scorer. A
// document without the section keeps the built-in policy. raidConfig loads
// once per process, so each step starts the app afresh.
func TestRaidOfficerAvoidableHostedReaderPath(t *testing.T) {
	if site := os.Getenv(officerReaderSiteEnv); site != "" {
		for _, name := range []string{"XDG_CONFIG_HOME", "APPDATA", "HOME"} {
			t.Setenv(name, os.Getenv(officerReaderHomeEnv))
		}
		dir, err := raidrules.HostedRulesDir()
		if err != nil {
			t.Fatal(err)
		}
		if status := refreshHostedRules(context.Background(), hostedClient(t, site, true), dir, time.Second); status != "" {
			t.Fatalf("refresh status %q", status)
		}
		c, err := raidConfig()
		if err != nil {
			t.Fatal(err)
		}
		w, n := c.AvoidableAdjustment(3345, 1328846)
		sw, sn := c.AvoidableAdjustment(3345, 1263738)
		fmt.Printf("officer-reader: %s water=%v %q spit=%v %q\n", c.ConfigVersion(), w, n, sw, sn)
		return
	}
	home := t.TempDir()
	legacy := rulesRevision(t, "4")
	plain := string(rulesRevision(t, "5"))
	extended := strings.Replace(plain, `"revision": 5,`, `"revision": 5,
  "avoidable": {"enabled": true, "abilities": [{"encounterId": 3345, "spellId": 1328846, "enabled": false}], "progressBosses": []},`, 1)
	if extended == plain {
		t.Fatal("fixture anchor changed")
	}
	base := raidPrepConfig(t)
	shipped := base.ConfigVersion()
	for _, step := range []struct {
		name, version, water, note string
		body                       []byte
	}{
		{"legacy document", shipped + "+rules.4", "1", "", legacy},
		{"officer section", shipped + "+rules.5", "0", "turned off by officers", []byte(extended)},
	} {
		site := newHostedSite(t, serveSnapshot(step.body, hostedTag(step.body)))
		cmd := exec.Command(os.Args[0], "-test.run=^TestRaidOfficerAvoidableHostedReaderPath$", "-test.count=1")
		cmd.Env = append(os.Environ(), officerReaderSiteEnv+"="+site.URL, officerReaderHomeEnv+"="+home)
		out, err := cmd.CombinedOutput()
		m := officerReaderLine.FindSubmatch(out)
		if err != nil || m == nil {
			t.Fatalf("%s: start failed: %v\n%s", step.name, err, out)
		}
		if got := []string{string(m[1]), string(m[2]), string(m[3])}; got[0] != step.version || got[1] != step.water || got[2] != step.note {
			t.Fatalf("%s: scores %s with Boiling Water (%s, %q), want %s (%s, %q)", step.name, got[0], got[1], got[2], step.version, step.water, step.note)
		}
		if string(m[4]) != "1" || string(m[5]) != "" {
			t.Fatalf("%s: Rotting Spit changed (%s, %q)", step.name, m[4], m[5])
		}
	}
}
