package main

import (
	"path/filepath"
)

// raidAddonVersion is the Relax Raid version this app release ships in its
// bundle (addon/RelaxRaid/RelaxRaid.toc; a test keeps the two equal). A raid
// run on an older installed build sends and keeps prep reports the old way,
// and nothing in game says so.
const raidAddonVersion = "0.3.3"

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
	return "Relax Raid " + installed.text + " is installed; this app ships " + want.text +
		". Raid prep reports need " + want.text + ": update the addons on the Updates page, then restart WoW before the raid."
}
