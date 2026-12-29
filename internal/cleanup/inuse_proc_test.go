// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build !windows

package cleanup

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

func TestOpenFilesFromProc(t *testing.T) {
	root := t.TempDir()
	mine := filepath.Join(root, "123", "fd")
	if err := os.MkdirAll(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"3": "/h/.cache/x/data", "4": "/h/gone (deleted)", "5": "socket:[99]", "6": "anon_inode:[eventpoll]"} {
		if err := os.Symlink(target, filepath.Join(mine, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "self"), 0o755); err != nil {
		t.Fatal(err)
	}

	got, err := openFilesFromProc(root, os.Getuid(), time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{"/h/.cache/x/data", "/h/gone"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("open files = %v, want %v", got, want)
	}

	if got, _ := openFilesFromProc(root, os.Getuid()+1, time.Now().Add(time.Minute)); len(got) != 0 {
		t.Errorf("another uid's process must be skipped, got %v", got)
	}
	if _, err := openFilesFromProc(filepath.Join(root, "missing"), os.Getuid(), time.Now().Add(time.Minute)); err == nil {
		t.Error("unreadable /proc must be an error")
	}
	if _, err := openFilesFromProc(root, os.Getuid(), time.Now().Add(-time.Second)); err == nil {
		t.Error("passed deadline must be an error")
	}
}
