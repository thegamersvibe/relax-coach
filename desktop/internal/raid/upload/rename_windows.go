//go:build windows

package upload

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

// About half a second in total: long enough for a scanner to let go of a small
// file, short enough that a real permission problem still fails quickly.
const renameRetryBudget = 500 * time.Millisecond

// transientRename reports the errors Windows returns while another process
// briefly holds the file. Go's own toolchain retries renames on the same two.
func transientRename(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}
