// @author Seok Kyun. Choi.
// @since 2026-11-06
package cleanup

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// DefaultCommandTimeout bounds each external command run while listing
// candidates (`docker system df`, `lsof`) when Env.CommandTimeout is unset.
const DefaultCommandTimeout = 10 * time.Second

// dockerProbeTimeout bounds the one-time `docker version` daemon check.
const dockerProbeTimeout = 2 * time.Second

// errCommandTimeout reports that a command was killed for running too long.
var errCommandTimeout = errors.New("시간 초과")

// timeoutOrDefault returns d, or DefaultCommandTimeout when d is not positive.
func timeoutOrDefault(d time.Duration) time.Duration {
	if d <= 0 {
		return DefaultCommandTimeout
	}
	return d
}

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

// dockerProbe checks the Docker daemon once per run; both docker providers
// share it.
type dockerProbe struct {
	once sync.Once
	err  error
}

// check runs `docker version` at most once and returns its outcome.
func (p *dockerProbe) check() error {
	p.once.Do(func() {
		_, p.err = runLimited(dockerProbeTimeout, "docker", "version", "--format", "{{.Server.Version}}")
	})
	return p.err
}
