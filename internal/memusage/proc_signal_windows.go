// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package memusage

import (
	"errors"
	"syscall"
)

// Signal is never reached on Windows: NewSystem reports that mem is not
// supported there, so no procSystem is built. It exists because the /proc
// reader is compiled on every system.
func (s procSystem) Signal(pid int, sig syscall.Signal) error {
	return errors.New("mem은 macOS와 Linux에서만 지원합니다")
}
