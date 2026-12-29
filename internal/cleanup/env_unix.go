// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import "os"

// platformEnv fills the Env fields that depend on the operating system: the
// system temp root and, on macOS, the per-user "X" folder next to it.
func platformEnv(env *Env) {
	tmp := "/private/tmp"
	if _, err := os.Stat(tmp); err != nil {
		tmp = "/tmp"
	}
	env.TmpDir = tmp
	env.UserXDir = userXDir()
}
