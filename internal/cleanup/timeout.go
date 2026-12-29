// @author Seok Kyun. Choi.
// @since 2026-11-06
package cleanup

import (
	"errors"
	"sync"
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
