// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// chtimes makes name look last changed at mtime: the access and write times
// and, because the age judgement takes the later of write and creation time on
// Windows, the creation time too.
func chtimes(name string, atime, mtime time.Time) error {
	if err := os.Chtimes(name, atime, mtime); err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	created := windows.NsecToFiletime(mtime.UnixNano())
	return windows.SetFileTime(h, &created, nil, nil)
}
