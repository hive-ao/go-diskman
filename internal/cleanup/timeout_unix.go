// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

// runLimited runs name with args and returns its stdout. When the command
// outlives timeout, its whole process group is killed and the error wraps
// errCommandTimeout. Only use it for listing steps: deleting commands may
// legitimately run for minutes.
func runLimited(timeout time.Duration, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	// A child that ignores the signal, or a grandchild holding the stdout
	// pipe, must not keep Output waiting: kill the group, then stop waiting.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if ctx.Err() == context.DeadlineExceeded {
		return out, errCommandTimeout
	}
	return out, err
}
