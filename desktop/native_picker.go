package main

// nativePickerSpec is the caption, dialog flags and file-type filter of each
// native picker. The folder picker keeps SHBrowseForFolderW (BROWSEINFOW flags,
// shlobj_core.h). File picks use IFileOpenDialog (FILEOPENDIALOGOPTIONS,
// shobjidl_core.h), which can start in a folder with a file already named; the
// old folder tree could do neither.
func nativePickerSpec(kind string) (title string, flags uint32, filter []string) {
	// Real files only, existing path and file, keep the working directory, not
	// added to recent documents.
	const open = 0x40 | 0x0800 | 0x1000 | 0x0008 | 0x02000000
	switch kind {
	case "folder":
		return "Choose the WoW Forever game folder", 0x0041, nil
	case "officer":
		return "Choose the officer ranking JSON file", open, []string{"Officer ranking (*.json)", "*.json", "All files", "*.*"}
	}
	return "Choose a combat log file", open, []string{"Combat logs (*WoWCombatLog*.txt)", "*WoWCombatLog*.txt", "All files", "*.*"}
}
