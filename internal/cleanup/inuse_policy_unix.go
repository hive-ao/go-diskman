// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

// holdAllWhenLookupFails says what a failed open-file lookup does to items that
// are not tied to an app: on Unix nothing (they stay as they were — a Unix
// process that has a file open does not stop its deletion, and the lookup
// failing was never taken to mean more).
const holdAllWhenLookupFails = false
