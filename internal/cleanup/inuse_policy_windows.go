// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

// holdAllWhenLookupFails says what a failed open-file lookup does to items that
// are not tied to an app: on Windows every path item is held back. A process
// can keep a file open with FILE_SHARE_DELETE (node, java and the browsers do),
// and then the file can still be deleted from under it, so a failed lookup
// must not leave a cache that a running tool may use free to go.
const holdAllWhenLookupFails = true
