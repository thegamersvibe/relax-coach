package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The version the app warns against is the Relax Raid this repo ships.
func TestRaidPageAddonVersionIsTheShippedTOC(t *testing.T) {
	toc, err := os.ReadFile(filepath.Join("..", "addon", "RelaxRaid", "RelaxRaid.toc"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := addonExactTOCVersion(toc)
	if err != nil {
		t.Fatal(err)
	}
	if v.text != raidAddonVersion {
		t.Fatalf("raidAddonVersion=%q, addon/RelaxRaid/RelaxRaid.toc=%q", raidAddonVersion, v.text)
	}
}

// 0.2.0 is the first Relax Raid with SendAddonMessage (Wire.lua, commit
// fbcccc3e, shipped in v1.8.1); 0.1.0, shipped in v1.8.0, has none.
func TestRaidPrepSenderVersion(t *testing.T) {
	if raidPrepSenderVersion != "0.2.0" {
		t.Fatalf("raidPrepSenderVersion=%q, want 0.2.0", raidPrepSenderVersion)
	}
}

func writeRaidTOC(t *testing.T, game, title, version string) {
	t.Helper()
	dir := filepath.Join(game, "Interface", "AddOns", "RelaxRaid")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	toc := "## Interface: 16001\r\n## Title: " + title + "\r\n## Version: " + version + "\r\n## SavedVariables: RelaxRaidDB\r\n\r\nCore.lua\r\n"
	if err := os.WriteFile(filepath.Join(dir, "RelaxRaid.toc"), []byte(toc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An installed Relax Raid older than the app's shows a warning on the Raids
// page; the same or a newer build, a foreign or unreadable folder and a missing
// one show nothing, and the page is then byte-identical to a page without the
// warning that has the same line about the newest log. The folder is only read.
func TestRaidPageAddonWarning(t *testing.T) {
	bundled, err := parseAddonVersion(raidAddonVersion)
	if err != nil {
		t.Fatal(err)
	}
	// One patch above the bundled build, so the case stays newer after a bump.
	newer := fmt.Sprintf("%d.%d.%d", bundled.nums[0], bundled.nums[1], bundled.nums[2]+1)
	statusLine := "the /relaxraid status line with its version and today's prep counts"
	for _, tc := range []struct {
		name, title, version string
		warn                 bool
		lacks                string
	}{
		{"no_prep_sender", "Relax Raid", "0.1.0", true, ""},
		{"no_prep_sender_late_patch", "Relax Raid", "0.1.9", true, ""},
		{"first_prep_sender", "Relax Raid", raidPrepSenderVersion, true, statusLine},
		{"older_patch", "Relax Raid", "0.3.1", true, statusLine},
		{"older_minor", "Relax Raid", "0.2.9", true, statusLine},
		{"older_prep_sender", "Relax Raid", "0.3.2", true, statusLine},
		{"status_line_build", "Relax Raid", raidStatusLineVersion, raidStatusLineVersion != raidAddonVersion, "the fixes in " + raidAddonVersion},
		{"same", "Relax Raid", raidAddonVersion, false, ""},
		{"newer", "Relax Raid", newer, false, ""},
		{"newer_major", "Relax Raid", "1.0.0", false, ""},
		{"foreign_title", "Other Raid", "0.0.1", false, ""},
		{"unparsable_version", "Relax Raid", "0.3", false, ""},
		{"missing", "", "", false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.HasPrefix(tc.name, "newer") {
				v, err := parseAddonVersion(tc.version)
				if err != nil || !v.newerThan(bundled) {
					t.Fatalf("case %q is not newer than the bundled %s", tc.version, raidAddonVersion)
				}
			}
			game := t.TempDir()
			if tc.title != "" {
				writeRaidTOC(t, game, tc.title, tc.version)
			}
			before := snapshotTree(t, game)
			got := raidAddonWarning(game)
			if (got != "") != tc.warn {
				t.Fatalf("warning=%q, want warning=%t", got, tc.warn)
			}
			html, err := renderRaidScreenFor(game, raidScreen{})
			if err != nil {
				t.Fatal(err)
			}
			if tc.warn {
				for _, want := range []string{"Relax Raid " + tc.version + " is installed", "this app ships " + raidAddonVersion, "Updates page", `id="raid-addon-warning"`} {
					if !strings.Contains(html, want) {
						t.Fatalf("page lacks %q:\n%s", want, html)
					}
				}
				// A build from raidPrepSenderVersion on still sends prep reports: name
				// what it lacks. One before it (0.1.x, shipped in v1.8.0) has no
				// SendAddonMessage at all: say its prep does not reach the raid page.
				// Either way, name the zip to download when the Updates page offers
				// nothing: a player on the updater may never have had it.
				zip := "RelaxCoach-RaidBundle-" + Version + ".zip"
				if zip != addonAssetName(Version) {
					t.Fatalf("app %s ships %q, not %q", Version, addonAssetName(Version), zip)
				}
				fallback := "If the Updates page shows no update, reinstall the bundled addon: download " + zip +
					" from the GitHub Releases page and copy the RelaxRaid folder into Interface\\AddOns."
				wants := []string{fallback}
				if tc.lacks == "" {
					wants = append(wants, tc.version+" does not send raid prep reports, so prep from this player won't reach the raid page until Relax Raid is updated.")
					if strings.Contains(got, "still sends") {
						t.Fatalf("warning says %s sends prep reports:\n%s", tc.version, got)
					}
				} else {
					wants = append(wants, tc.version+" still sends raid prep reports but lacks "+tc.lacks+".")
					if strings.Contains(got, "does not send") {
						t.Fatalf("warning says %s cannot send:\n%s", tc.version, got)
					}
				}
				for _, want := range wants {
					if !strings.Contains(got, want) {
						t.Fatalf("warning lacks %q:\n%s", want, got)
					}
				}
				if strings.Contains(got, "need") || strings.Contains(got, "this release's bundle zip") {
					t.Fatalf("warning keeps old wording:\n%s", got)
				}
			} else if plain, err := renderRaidScreen(raidScreen{Found: raidLogFound(game)}); err != nil || html != plain {
				t.Fatalf("page changed without a warning:\n%s", html)
			}
			if after := snapshotTree(t, game); after != before {
				t.Fatalf("game folder changed:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
	for _, game := range []string{"", "relative/game"} {
		if got := raidAddonWarning(game); got != "" {
			t.Fatalf("game %q: warning %q", game, got)
		}
	}
}

// Every Raids screen of the selected game folder carries the warning: the
// shell in the report, the page, an opened night and a picker refusal.
func TestRaidPageAddonWarningOnEveryRaidsScreen(t *testing.T) {
	game, _, b := raidOpeningFixture(t)
	log := filepath.Join(game, "Logs", "WoWCombatLog-fixture.txt")
	raidOpeningLog(t, log, 99)
	warn := `id="raid-addon-warning"`
	if html := raidCallHTML(t, b, "raidPage"); strings.Contains(html, warn) {
		t.Fatal("warning without an installed Relax Raid")
	}
	writeRaidTOC(t, game, "Relax Raid", "0.3.1")
	report, err := b.report()
	if err != nil || !report.HasRaids || !strings.Contains(report.RaidHTML, warn) {
		t.Fatalf("report shell lacks the warning (HasRaids=%t, err=%v)", report.HasRaids, err)
	}
	b.services.chooseFile = nil
	for _, call := range [][]string{{"raidPage"}, {"raidOpen", ""}, {"raidNight", "0"}, {"raidChooseLog"}} {
		if html := raidCallHTML(t, b, call[0], call[1:]...); !strings.Contains(html, warn) || !strings.Contains(html, "Relax Raid 0.3.1 is installed") {
			t.Fatalf("%v lacks the warning:\n%s", call, html)
		}
	}
	writeRaidTOC(t, game, "Relax Raid", raidAddonVersion)
	if html := raidCallHTML(t, b, "raidPage"); strings.Contains(html, warn) {
		t.Fatal("warning after the update")
	}
}

// A linked RelaxRaid folder is not read.
func TestRaidPageAddonWarningRefusesLinks(t *testing.T) {
	real := t.TempDir()
	writeRaidTOC(t, real, "Relax Raid", "0.0.1")
	game := t.TempDir()
	addons := filepath.Join(game, "Interface", "AddOns")
	if err := os.MkdirAll(addons, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(real, "Interface", "AddOns", "RelaxRaid"), filepath.Join(addons, "RelaxRaid")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	if got := raidAddonWarning(game); got != "" {
		t.Fatalf("linked folder read: %q", got)
	}
}

func snapshotTree(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		b.WriteString(rel + " " + info.Mode().String() + " " + info.ModTime().String())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			b.WriteString(" " + string(data))
		}
		b.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}
