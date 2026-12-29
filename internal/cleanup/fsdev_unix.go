// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import (
	"io/fs"
	"syscall"
)

// statDev returns the id of the filesystem device info lives on, and false
// when the platform does not report one.
func statDev(info fs.FileInfo) (uint64, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(st.Dev), true
}
