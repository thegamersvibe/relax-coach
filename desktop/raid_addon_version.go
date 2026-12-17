package main

import (
	"path/filepath"
)

// raidAddonVersion is the Relax Raid version this app release ships in its
// bundle (addon/RelaxRaid/RelaxRaid.toc; a test keeps the two equal). An
// older installed build still sends and keeps prep reports, but lacks the
// later status line and fixes, and nothing in game says so.
const raidAddonVersion = "0.3.4"

// raidStatusLineVersion is the first Relax Raid whose /relaxraid status shows
// its version and today's prep counts.
const raidStatusLineVersion = "0.3.3"

// raidAddonWarning reads <game>/Interface/AddOns/RelaxRaid/RelaxRaid.toc
// (read-only, no links, a small regular file) and returns a Raids page warning
// when that installed Relax Raid is older than raidAddonVersion. A missing,
// unreadable or foreign folder, or a same or newer build, returns "": the
// Updates page already reports those, and this never installs anything.
func raidAddonWarning(game string) string {
	if game == "" || !filepath.IsAbs(game) {
		return ""
	}
	dir := filepath.Join(filepath.Clean(game), "Interface", "AddOns", "RelaxRaid")
	if addonPlainDirectory(dir) != nil {
		return ""
	}
	toc, err := addonReadSmallFile(filepath.Join(dir, "RelaxRaid.toc"))
	if err != nil {
		return ""
	}
	if meta, _, err := addonTOCMetadata(toc); err != nil || meta["title"] != "Relax Raid" {
		return ""
	}
	installed, err := addonExactTOCVersion(toc)
	if err != nil {
		return ""
	}
	want, err := parseAddonVersion(raidAddonVersion)
	if err != nil || !want.newerThan(installed) {
		return ""
	}
	// An older build still sends and keeps prep reports; say what it lacks.
	lacks := "the fixes in " + want.text
	if since, err := parseAddonVersion(raidStatusLineVersion); err == nil && since.newerThan(installed) {
		lacks = "the /relaxraid status line with its version and today's prep counts"
	}
	return "Relax Raid " + installed.text + " is installed; this app ships " + want.text + ". " + installed.text +
		" still sends raid prep reports but lacks " + lacks + ". Update the addons on the Updates page, then restart WoW before the raid." +
		" If the Updates page shows no update, reinstall the bundled addon: copy the RelaxRaid folder from this release's bundle zip into Interface\\AddOns."
}
