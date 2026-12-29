// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cli

// scanSupported reports whether the folder scan (and -i) works on this system.
// macOS and Linux have it.
func scanSupported() error { return nil }

// enableConsoleColors does nothing: Unix terminals read ANSI sequences.
func enableConsoleColors() {}
