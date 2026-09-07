// @author Seok Kyun. Choi.
// @since 2026-09-07

//go:build !darwin

package diskusage

// mountPoints returns nil on non-Darwin platforms. Linux does not alias a
// volume's device ID across mount points the way macOS APFS volume groups
// do, so the plain device() comparison in buildSubtree is sufficient there.
func mountPoints() map[string]bool {
	return nil
}
