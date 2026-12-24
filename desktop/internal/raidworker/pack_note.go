package raidworker

import (
	"regexp"
	"strings"
)

// PackNote says why a night's pack was refused (beside pack_build_failed). It
// is written to the run summary only, never to a state file or the site.
type PackNote struct {
	NightID string `json:"nightId"`
	Refused string `json:"refused"`
}

func (s *Summary) notePack(id string, p Pack, e error) {
	if e != ErrPackBuild {
		return
	}
	n := PackNote{NightID: id, Refused: p.refused}
	if n.Refused == "" {
		n.Refused = "worker: no usable format-2 pack"
	}
	s.PackNotes = append(s.PackNotes, n)
}

const packTextWithheld = "text withheld"

// packText is the pack writer's own wording: every word starts with a
// lower-case letter or a digit. A player, boss or realm name starts with a
// capital or holds other letters, so a text with one never matches.
var packText = regexp.MustCompile(`^browse:( [a-z0-9][A-Za-z0-9.-]*[:,]?)+$`)

func packRefusal(text string) string {
	text = strings.TrimSuffix(strings.TrimPrefix(text, "Browse pack not built: "), ". Night and raw uploads are kept.")
	if len(text) > 160 || !packText.MatchString(text) {
		return packTextWithheld
	}
	return text
}
