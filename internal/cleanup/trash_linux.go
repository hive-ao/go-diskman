// @author Seok Kyun. Choi.
// @since 2026-12-03

package cleanup

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// xdgTrasher moves items into the home trash of the freedesktop.org Trash
// specification: the item goes to Dir/files and a matching Dir/info/<name>.trashinfo
// records where it came from, which is what file managers read to restore it.
// Only the home trash is used; an item on another device is refused rather
// than copied or put in a per-volume .Trash-<uid>.
type xdgTrasher struct {
	// Dir is the trash directory, e.g. ~/.local/share/Trash.
	Dir string
}

// defaultTrasher returns the home trash: $XDG_DATA_HOME/Trash, or
// ~/.local/share/Trash when the variable is unset or not absolute.
func defaultTrasher(env Env) Trasher {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		data = filepath.Join(env.Home, ".local", "share")
	}
	return xdgTrasher{Dir: filepath.Join(data, "Trash")}
}

// Trash implements Trasher.
func (t xdgTrasher) Trash(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if !sameDevice(abs, t.Dir) {
		return ErrTrashOtherDevice
	}
	files, info := filepath.Join(t.Dir, "files"), filepath.Join(t.Dir, "info")
	for _, dir := range []string{files, info} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}

	record := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: abs}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
	base := filepath.Base(abs)
	for n := 1; ; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s.%d", base, n)
		}
		infoFile := filepath.Join(info, name+".trashinfo")
		// Creating the info file exclusively is what reserves the name.
		f, err := os.OpenFile(infoFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, werr := f.WriteString(record)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		target := filepath.Join(files, name)
		if _, err := os.Lstat(target); err == nil {
			// A leftover without an info file holds the name; try the next.
			os.Remove(infoFile)
			if werr != nil {
				return werr
			}
			continue
		}
		if werr == nil {
			werr = os.Rename(abs, target)
		}
		if werr != nil {
			os.Remove(infoFile)
			if errors.Is(werr, syscall.EXDEV) {
				return ErrTrashOtherDevice
			}
			return werr
		}
		return nil
	}
}

// sameDevice reports whether path and the nearest existing ancestor of dir
// are on one device, so that a rename between them can work.
func sameDevice(path, dir string) bool {
	for deviceOf(dir) == 0 && dir != filepath.Dir(dir) {
		dir = filepath.Dir(dir)
	}
	dev := deviceOf(path)
	return dev != 0 && dev == deviceOf(dir)
}
