package model

import (
	"strings"
	"time"
)

// IsForeverBaseline accepts exactly the dated, attributed external identifier.
func IsForeverBaseline(value string) bool {
	return datedBaseline(value, "external:forever-logs:")
}

// IsWarcraftLogsBaseline is the same for a cell a merged snapshot attributes
// to warcraftlogs.
func IsWarcraftLogsBaseline(value string) bool {
	return datedBaseline(value, "external:warcraft-logs:")
}

// IsExternalBaseline is either dated external identifier.
func IsExternalBaseline(value string) bool {
	return IsForeverBaseline(value) || IsWarcraftLogsBaseline(value)
}

func datedBaseline(value, prefix string) bool {
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	_, err := time.Parse(time.DateOnly, strings.TrimPrefix(value, prefix))
	return err == nil
}
