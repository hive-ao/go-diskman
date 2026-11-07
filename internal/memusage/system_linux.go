// @author Seok Kyun. Choi.
// @since 2026-11-08

package memusage

// NewSystem returns the Linux implementation over /proc. Process memory is
// PSS (smaps_rollup), which splits shared pages between their users.
func NewSystem() (System, error) {
	return procSystem{root: "/proc"}, nil
}
