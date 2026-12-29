// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package progress

import (
	"os"

	"golang.org/x/sys/unix"
)

// termWidth is the number of columns of the terminal f is, or 80 when it
// cannot be read.
func termWidth(f *os.File) int {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 {
		return 80
	}
	return int(ws.Col)
}
