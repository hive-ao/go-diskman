// @author Seok Kyun. Choi.
// @since 2026-11-08

//go:build !windows

package cleanup

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// openFilesFromProc lists the absolute paths behind the fd links of every
// process under procRoot owned by uid. Processes that vanish or cannot be
// read are skipped; failing to read procRoot itself, or passing deadline,
// is an error. Sockets, pipes and other non-path links are ignored.
func openFilesFromProc(procRoot string, uid int, deadline time.Time) ([]string, error) {
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		if time.Now().After(deadline) {
			return nil, errCommandTimeout
		}
		dir := filepath.Join(procRoot, e.Name())
		info, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != uid {
			continue
		}
		fds, err := os.ReadDir(filepath.Join(dir, "fd"))
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(dir, "fd", fd.Name()))
			if err != nil || !strings.HasPrefix(target, "/") {
				continue
			}
			names = append(names, strings.TrimSuffix(target, " (deleted)"))
		}
	}
	if names == nil && len(entries) == 0 {
		return nil, errors.New("/proc에 프로세스가 없음")
	}
	return names, nil
}
