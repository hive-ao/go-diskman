// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package diskusage

import (
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// setTimes makes path look last changed at when: the write time and, because
// timeOf takes the later of write and creation time, the creation time too.
func setTimes(path string, when time.Time) error {
	if err := os.Chtimes(path, when, when); err != nil {
		return err
	}
	p, err := windows.UTF16PtrFromString(path)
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
	created := windows.NsecToFiletime(when.UnixNano())
	return windows.SetFileTime(h, &created, nil, nil)
}
