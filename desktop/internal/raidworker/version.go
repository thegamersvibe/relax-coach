package raidworker

// Version is this worker build's version. It is the engine label of every
// browse pack the worker builds itself (see WORKER.md). Release builds set it
// with -ldflags "-X github.com/thegamersvibe/relax-coach/desktop/internal/raidworker.Version=<version>";
// an unstamped build says so instead of claiming an app release.
var Version = "raid-worker-dev"
