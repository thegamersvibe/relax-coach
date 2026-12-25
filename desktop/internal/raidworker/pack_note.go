package raidworker

import (
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/browse"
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

// packReasons holds the pack writer's fixed texts. Any other text could hold a
// player, boss or realm name and is withheld.
var packReasons = map[string]bool{
	"browse: absorb rows do not match fight players":                          true,
	"browse: activity timing configuration is unavailable":                    true,
	"browse: could not replay scored fight":                                   true,
	"browse: death outside fight slice":                                       true,
	"browse: death owner absent from roster":                                  true,
	"browse: duplicate extra kind":                                            true,
	"browse: events fight without id":                                         true,
	"browse: fight events not retained":                                       true,
	"browse: fight player absent from roster":                                 true,
	"browse: fight span exceeds tail limit":                                   true,
	"browse: gear extra clipped to site limits":                               true,
	"browse: input differs from night file":                                   true,
	"browse: invalid engine or death window":                                  true,
	"browse: invalid event metadata":                                          true,
	"browse: invalid extra descriptor":                                        true,
	"browse: invalid fight identity or metadata":                              true,
	"browse: invalid fight roster":                                            true,
	"browse: invalid gear talent value":                                       true,
	"browse: invalid player name":                                             true,
	"browse: invalid positions clock":                                         true,
	"browse: invalid positions coordinate":                                    true,
	"browse: invalid positions duration":                                      true,
	"browse: invalid positions event clock":                                   true,
	"browse: invalid positions name":                                          true,
	"browse: invalid raid metadata":                                           true,
	"browse: measured event outside usable fight clock":                       true,
	"browse: missing engine or death window":                                  true,
	"browse: nil extra":                                                       true,
	"browse: pack limit exceeded":                                             true,
	"browse: pet owner absent from fight":                                     true,
	"browse: pet owner is not a player":                                       true,
	"browse: positions span exceeds tail limit":                               true,
	"browse: segments.json needs two or more bosses per encounter, once each": true,
	"browse: site schema violation":                                           true,
	"browse: tail deaths require site pack format 2":                          true,
	"browse: unknown extra kind":                                              true,
	"browse: unknown unranked reason":                                         true,
	"browse: unranked reason on a ranked row":                                 true,
	"browse: unsupported pack format":                                         true,
}

func packRefusal(text string) string {
	text = strings.TrimSuffix(strings.TrimPrefix(text, "Browse pack not built: "), ". Night and raw uploads are kept.")
	// A schema violation goes on with a field path; only its fixed part is kept.
	if fixed := browse.ErrSchema.Error(); strings.HasPrefix(text, fixed+": ") {
		text = fixed
	}
	if !packReasons[text] {
		return packTextWithheld
	}
	return text
}
