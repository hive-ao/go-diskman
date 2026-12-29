// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package memusage

import "syscall"

// Signal sends sig to the process pid.
func (s procSystem) Signal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}
