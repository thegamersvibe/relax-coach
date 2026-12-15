package upload

import "errors"

// Red-commit placeholder so the r2 tests compile on the base; the fix commit
// removes this file and declares ErrPrepVanished in prep.go.
var ErrPrepVanished = errors.New("placeholder")
