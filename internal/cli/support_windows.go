// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cli

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// scanSupported refuses the folder scan and -i on Windows: only `diskman
// clean` is written for it, and the scan's sizes (hard links, allocated
// space) would not be right.
func scanSupported() error {
	return errors.New("Windows에서는 지금 `diskman clean`만 쓸 수 있습니다 — 폴더 스캔·-i·mem은 아직 지원하지 않습니다")
}

// enableConsoleColors turns on ANSI sequence handling for stdout and stderr
// when they are a console, so the colors and the self-updating progress line
// do not print as raw escape codes. Windows Terminal has it on already; the
// older console host does not.
func enableConsoleColors() {
	for _, f := range []*os.File{os.Stdout, os.Stderr} {
		h := windows.Handle(f.Fd())
		var mode uint32
		if windows.GetConsoleMode(h, &mode) != nil {
			continue // redirected to a file or a pipe
		}
		_ = windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
}
