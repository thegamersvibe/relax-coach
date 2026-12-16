//go:build !race

package cfg_test

// raceAllocFactor scales allocation ceilings under the race detector.
const raceAllocFactor = 1
