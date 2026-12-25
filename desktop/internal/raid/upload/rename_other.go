//go:build !windows

package upload

import "time"

const renameRetryBudget time.Duration = 0

// Outside Windows a rename is not blocked by other readers: never retry.
func transientRename(error) bool { return false }
