package model

import (
	"strings"
	"time"
)

// IsForeverBaseline accepts exactly the dated, attributed external identifier.
func IsForeverBaseline(value string) bool {
	const prefix = "external:forever-logs:"
	if !strings.HasPrefix(value, prefix) {
		return false
	}
	_, err := time.Parse(time.DateOnly, strings.TrimPrefix(value, prefix))
	return err == nil
}
