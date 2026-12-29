// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"context"
	"os/exec"
	"time"
)

// runLimited runs name with args and returns its stdout. When the command
// outlives timeout it is killed and the error wraps errCommandTimeout. Only
// use it for listing steps: deleting commands may legitimately run for
// minutes.
func runLimited(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// Windows has no process group to signal. Kill the child itself; a
	// grandchild holding the stdout pipe must not keep Output waiting, so stop
	// waiting after WaitDelay.
	cmd.Cancel = func() error { return cmd.Process.Kill() }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return out, errCommandTimeout
	}
	return out, err
}
