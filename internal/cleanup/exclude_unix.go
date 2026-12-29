// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import "strings"

// checkPattern refuses a pattern that could never match and would exclude
// nothing without saying so. Unix accepts what it always accepted.
func checkPattern(raw, canon string) error { return nil }

// tildeSlash reads a leading "~" followed by the system's own separator as the
// home directory. Unix has only "~/", which needs nothing.
func tildeSlash(p string) string { return p }

// patternPath puts an exclude pattern into the form NewExcluder reads: "/"
// separated and, when absolute, starting with "/". Unix patterns already are.
func patternPath(p string) string { return p }

// canonPath puts a path into the same form before it is split into
// components. Unix paths already are, and are case sensitive.
func canonPath(p string) string { return p }

// fsPrefix turns the leading glob-free components of a pattern back into a
// path on disk.
func fsPrefix(segs []string) string { return "/" + strings.Join(segs, "/") }
