// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package progress

import (
	"os"

	"golang.org/x/sys/windows"
)

// termWidth is the number of columns of the console f is, or 80 when it
// cannot be read. It is the width of the visible window, not of the screen
// buffer, which can be much wider.
func termWidth(f *os.File) int {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(f.Fd()), &info); err != nil {
		return 80
	}
	if w := int(info.Window.Right-info.Window.Left) + 1; w > 0 {
		return w
	}
	return 80
}
