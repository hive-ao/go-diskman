// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"os"
	"path/filepath"
)

// platformEnv fills the Env fields that depend on the operating system.
//
// TmpDir is always the standard per-user folder %LOCALAPPDATA%\Temp, never
// %TEMP%: a PC whose TEMP points at C:\ or another broad folder would
// otherwise let a temp-folder rule walk that whole folder. The standard folder
// lies below Home, so it adds no new root to what a rule may delete.
func platformEnv(env *Env) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" && env.Home != "" {
		local = filepath.Join(env.Home, "AppData", "Local")
	}
	env.LocalAppData = local
	if local != "" {
		env.TmpDir = filepath.Join(local, "Temp")
	}

	root := os.Getenv("SystemRoot")
	if root == "" {
		root = os.Getenv("windir")
	}
	env.SystemRoot = root
}
