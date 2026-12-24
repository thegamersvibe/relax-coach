package main

import (
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestReleaseExeRaidPage is scripts/release.sh's last look at a build with the
// shared client ID: it reads the ID out of the finished Windows exe, which does
// not run here, and renders the Raids page with it. Failures never show the ID.
func TestReleaseExeRaidPage(t *testing.T) {
	path := os.Getenv("RELAX_RELEASE_EXE")
	if path == "" {
		t.Skip("RELAX_RELEASE_EXE names no built app")
	}
	id, err := exeString(path, "main.warcraftLogsClientID")
	if err != nil {
		t.Fatal(err)
	}
	warcraftLogsClientID = id
	t.Cleanup(func() { warcraftLogsClientID = "" })
	_, _, b := raidOpeningFixture(t)
	page := raidCallHTML(t, b, "raidPage")
	shell, err := renderRaidShell() // the page before its first reply
	if err != nil {
		t.Fatal(err)
	}
	control := regexp.MustCompile(`<(?:input|button|select|textarea)\b[^>]*>`)
	name := regexp.MustCompile(` id="([^"]*)"`)
	for where, html := range map[string]string{"page": page, "shell": shell} {
		_, part, _ := strings.Cut(html, `<details id="raid-report">`)
		part, _, _ = strings.Cut(part, "</details>")
		var ids []string
		for _, tag := range control.FindAllString(part, -1) {
			id := ""
			if m := name.FindStringSubmatch(tag); m != nil {
				id = m[1]
			}
			ids = append(ids, id)
		}
		if !slices.Equal(ids, []string{"raid-report-link", "raid-import"}) {
			t.Errorf("the import section of the %s has the controls %q, want only the report link and the button", where, ids)
		}
		if id != "" && strings.Contains(html, id) {
			t.Errorf("the %s shows the client ID", where)
		}
	}
}

// exeString reads the initial value of a string variable from a 64-bit Windows exe.
func exeString(path, variable string) (string, error) {
	f, err := pe.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	header, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok {
		return "", errors.New("not a 64-bit exe")
	}
	for _, s := range f.Symbols {
		if s.Name != variable || s.SectionNumber < 1 || int(s.SectionNumber) > len(f.Sections) {
			continue
		}
		var v [16]byte // address and length
		if _, err := f.Sections[s.SectionNumber-1].ReadAt(v[:], int64(s.Value)); err != nil {
			return "", fmt.Errorf("%s has no initial value: %w", variable, err)
		}
		at, size := binary.LittleEndian.Uint64(v[:8])-header.ImageBase, binary.LittleEndian.Uint64(v[8:])
		for _, sec := range f.Sections {
			start := uint64(sec.VirtualAddress)
			if at < start || at-start >= uint64(sec.Size) || size > uint64(sec.Size)-(at-start) {
				continue
			}
			value := make([]byte, size)
			_, err := sec.ReadAt(value, int64(at-start))
			return string(value), err
		}
		return "", fmt.Errorf("%s has no initial value", variable)
	}
	return "", fmt.Errorf("the exe has no variable %s", variable)
}
