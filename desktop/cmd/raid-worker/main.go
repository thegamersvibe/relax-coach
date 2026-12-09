// raid-worker is a Linux one-shot service. Credentials are read only from the
// configured private file; no argument, URL or provider error is ever printed.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raidworker"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	os.Exit(command(ctx, os.Args[1:], os.Getenv, os.Stdout))
}
func command(ctx context.Context, args []string, get func(string) string, out io.Writer) int {
	dry := false
	if len(args) == 1 && args[0] == "--dry-run" {
		dry = true
	} else if len(args) == 2 && args[0] == "run-once" && args[1] == "--dry-run" {
		dry = true
	} else if len(args) != 1 || args[0] != "run-once" {
		fmt.Fprintln(out, "usage: raid-worker run-once [--dry-run]")
		return 2
	}
	c, e := raidworker.FromEnv(get)
	if e != nil {
		fmt.Fprintln(out, "configuration_invalid")
		return 2
	}
	c.DryRun = dry
	_, e = raidworker.Run(ctx, c, out)
	if errors.Is(e, raidworker.ErrTrimDifference) {
		fmt.Fprintln(out, e.Error())
		return 5
	}
	switch e {
	case nil:
		return 0
	case raidworker.ErrConfig:
		fmt.Fprintln(out, "configuration_invalid")
		return 2
	case raidworker.ErrAuth:
		fmt.Fprintln(out, "worker_auth_refused")
		return 3
	case raidworker.ErrNightIdentity, raidworker.ErrMemory, raidworker.ErrIntegrity, raidworker.ErrMismatch, raidworker.ErrMembership, raidworker.ErrProtocol, raidworker.ErrParseBudget, raidworker.ErrPackUnavailable, raidworker.ErrPipelineNight, raidworker.ErrPackBuild, raidworker.ErrPackLimit:
		fmt.Fprintln(out, e.Error())
		return 5
	default:
		fmt.Fprintln(out, "retry_required")
		return 4
	}
}
