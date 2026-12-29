// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import "testing"

// needSymlinks does nothing: Unix lets everyone make symlinks.
func needSymlinks(*testing.T) {}

// forbiddenSampleRel is a folder under Home that no rule may take whole.
const forbiddenSampleRel = "Library/Caches"
