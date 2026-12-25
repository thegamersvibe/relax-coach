package result

import (
	"unicode/utf16"
	"unicode/utf8"
)

// The site reader's caps on a stored explanation (site #82). A night that
// breaks them is refused whole, so the writer trims to them.
const (
	// ExplainMaxLines is the most lines either array may carry.
	ExplainMaxLines = 8
	// ExplainMaxLineUnits is the longest line, counted as the site counts:
	// JavaScript string length, in UTF-16 code units.
	ExplainMaxLineUnits = 240
)

// explainEllipsis marks a cut line; one UTF-16 unit.
const explainEllipsis = "…"

// capExplainLines drops empty lines, keeps the first ExplainMaxLines in their
// order and cuts a line longer than ExplainMaxLineUnits on a rune boundary,
// ending it with an ellipsis that still fits. Lines within the caps are
// returned unchanged.
func capExplainLines(lines []string) []string {
	out := make([]string, 0, min(len(lines), ExplainMaxLines))
	for _, l := range lines {
		if l == "" {
			continue
		}
		if len(out) == ExplainMaxLines {
			break
		}
		out = append(out, capExplainLine(l))
	}
	return out
}

func capExplainLine(l string) string { return CutUnits(l, ExplainMaxLineUnits) }

// LineUnits is the length of s as the site counts it.
func LineUnits(s string) int {
	units := 0
	for _, r := range s {
		units += utf16.RuneLen(r)
	}
	return units
}

// CutUnits is l when it fits in limit units (at least one), else its start on
// a rune boundary with an ellipsis that still fits.
func CutUnits(l string, limit int) string {
	if LineUnits(l) <= limit {
		return l
	}
	budget := limit - utf16.RuneLen([]rune(explainEllipsis)[0])
	units, end := 0, 0
	for end < len(l) {
		r, size := utf8.DecodeRuneInString(l[end:])
		n := utf16.RuneLen(r) // an invalid byte decodes as U+FFFD: one unit
		if units+n > budget {
			break
		}
		units += n
		end += size
	}
	return l[:end] + explainEllipsis
}
