// @author Seok Kyun. Choi.
// @since 2026-12-02

//go:build !darwin

package diskusage

// listDir lists dir for the walk. Outside macOS there are no clone
// attributes to read, so it is plain readdir and lstat.
func listDir(dir string) ([]entryInfo, error) { return listDirStat(dir) }
