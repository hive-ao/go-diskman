// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import (
	"io/fs"
	"os"
	"syscall"
)

// cloneAttr is what APFS says about how a file's blocks are shared with
// other files (copy-on-write clones). ok is false when the filesystem did
// not report it, in which case the file is counted by its allocation alone.
type cloneAttr struct {
	ok      bool
	id      uint64 // CLONEID: files cloned from one another share it
	private int64  // bytes only this file holds
}

// entryInfo is what the walk needs to know about one directory entry. It is
// filled by a single bulk call per directory on macOS and by lstat elsewhere,
// so the walk visits each file once either way.
type entryInfo struct {
	name  string
	mode  fs.FileMode // type bits only: 0 regular, ModeDir, ModeSymlink, ModeIrregular
	size  int64       // actual disk usage (blocks * 512)
	dev   uint64
	ino   uint64
	multi bool // regular file with more than one link
	clone cloneAttr
	err   error // the entry could not be examined (vanished, permission)
}

func (e *entryInfo) isDir() bool     { return e.mode&fs.ModeDir != 0 }
func (e *entryInfo) isSymlink() bool { return e.mode&fs.ModeSymlink != 0 }
func (e *entryInfo) isRegular() bool { return e.mode&fs.ModeType == 0 }

// hardLinkID is the identity of a regular file that has several links, the
// only files whose size can be counted under more than one path.
func (e *entryInfo) hardLinkID() (fileID, bool) {
	if !e.isRegular() || !e.multi {
		return fileID{}, false
	}
	return fileID{dev: e.dev, ino: e.ino}, true
}

// cloneShared is how many of the file's bytes it shares with other files,
// or false when it shares nothing or the filesystem did not say.
func (e *entryInfo) cloneShared() (cloneKey, int64, bool) {
	if !e.clone.ok || e.clone.id == 0 || !e.isRegular() {
		return cloneKey{}, 0, false
	}
	if s := e.size - e.clone.private; s > 0 {
		return cloneKey{dev: e.dev, id: e.clone.id}, s, true
	}
	return cloneKey{}, 0, false
}

// listDirStat lists dir with readdir and lstat each entry. It is the whole
// implementation off macOS and the fallback where a bulk call is refused.
func listDirStat(dir string) ([]entryInfo, error) {
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]entryInfo, 0, len(items))
	for _, item := range items {
		e := entryInfo{name: item.Name()}
		info, err := item.Info()
		if err != nil {
			e.err = err
			e.mode = item.Type() & fs.ModeType
			out = append(out, e)
			continue
		}
		e.mode = info.Mode() & fs.ModeType
		e.size = diskUsage(info)
		if st, ok := info.Sys().(*syscall.Stat_t); ok {
			e.dev, e.ino = uint64(st.Dev), uint64(st.Ino)
			e.multi = uint64(st.Nlink) > 1
		}
		out = append(out, e)
	}
	return out, nil
}
