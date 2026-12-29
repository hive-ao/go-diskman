// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

// fileID identifies one file on disk regardless of how many paths name it.
type fileID struct{ dev, ino uint64 }
