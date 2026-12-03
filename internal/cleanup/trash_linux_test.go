// @author Seok Kyun. Choi.
// @since 2026-12-03

package cleanup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// xdgTrash points the home trash at a temp XDG_DATA_HOME and returns the
// trasher and its trash directory.
func xdgTrash(t *testing.T) (Trasher, string) {
	t.Helper()
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	return defaultTrasher(Env{Home: t.TempDir()}), filepath.Join(data, "Trash")
}

func TestTrashLinuxWritesInfo(t *testing.T) {
	trasher, trash := xdgTrash(t)
	src := filepath.Join(t.TempDir(), "옛 자료 100%", "big file.bin")
	mkfile(t, src, 4096)
	before := time.Now().Add(-time.Second)

	if err := trasher.Trash(src); err != nil {
		t.Fatal(err)
	}
	if exists(src) {
		t.Error("the item is still at its place")
	}
	if !exists(filepath.Join(trash, "files", "big file.bin")) {
		t.Error("the item is not in Trash/files")
	}
	raw, err := os.ReadFile(filepath.Join(trash, "info", "big file.bin.trashinfo"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 3 || lines[0] != "[Trash Info]" {
		t.Fatalf("trashinfo = %q", raw)
	}
	wantPath := "Path=" + strings.NewReplacer(" ", "%20", "%", "%25", "옛", "%EC%98%9B", "자", "%EC%9E%90", "료", "%EB%A3%8C").Replace(src)
	if lines[1] != wantPath {
		t.Errorf("path line = %q, want %q", lines[1], wantPath)
	}
	stamp, ok := strings.CutPrefix(lines[2], "DeletionDate=")
	when, err := time.ParseInLocation("2006-01-02T15:04:05", stamp, time.Local)
	if !ok || err != nil || when.Before(before.Truncate(time.Second)) || when.After(time.Now().Add(time.Second)) {
		t.Errorf("date line = %q (%v)", lines[2], err)
	}
}

func TestTrashLinuxDefaultDir(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	if got := defaultTrasher(Env{Home: "/h"}).(xdgTrasher).Dir; got != "/h/.local/share/Trash" {
		t.Errorf("trash dir = %q", got)
	}
	t.Setenv("XDG_DATA_HOME", "relative")
	if got := defaultTrasher(Env{Home: "/h"}).(xdgTrasher).Dir; got != "/h/.local/share/Trash" {
		t.Errorf("trash dir with a relative XDG_DATA_HOME = %q", got)
	}
}

func TestTrashLinuxNameCollision(t *testing.T) {
	trasher, trash := xdgTrash(t)
	base := t.TempDir()
	var srcs []string
	for _, dir := range []string{"one", "two", "three"} {
		src := filepath.Join(base, dir, "a.bin")
		mkfile(t, src, 10)
		if err := os.WriteFile(src, []byte(dir), 0o644); err != nil {
			t.Fatal(err)
		}
		srcs = append(srcs, src)
	}
	// A leftover in files/ without an info file also holds its name.
	mkfile(t, filepath.Join(trash, "files", "a.bin.2"), 1)

	for _, src := range srcs {
		if err := trasher.Trash(src); err != nil {
			t.Fatal(err)
		}
	}
	for name, from := range map[string]string{"a.bin": "one", "a.bin.3": "two", "a.bin.4": "three"} {
		body, err := os.ReadFile(filepath.Join(trash, "files", name))
		if err != nil || string(body) != from {
			t.Errorf("files/%s = %q, %v; want the file from %s", name, body, err, from)
		}
		info, err := os.ReadFile(filepath.Join(trash, "info", name+".trashinfo"))
		if err != nil || !strings.Contains(string(info), "Path="+filepath.Join(base, from, "a.bin")+"\n") {
			t.Errorf("info/%s.trashinfo = %q, %v", name, info, err)
		}
	}
	if exists(filepath.Join(trash, "info", "a.bin.2.trashinfo")) {
		t.Error("an info file was left for the name that was taken")
	}
}

func TestTrashLinuxOtherDeviceSkipped(t *testing.T) {
	src := filepath.Join(t.TempDir(), "a.bin")
	mkfile(t, src, 10)
	const other = "/dev/shm"
	if dev := deviceOf(other); dev == 0 || dev == deviceOf(src) {
		t.Skip("no second device to test with")
	}
	// Nothing is created there: the device is judged before any write.
	trash := filepath.Join(other, "diskman-test-does-not-exist", "Trash")
	err := xdgTrasher{Dir: trash}.Trash(src)
	if !errors.Is(err, ErrTrashOtherDevice) {
		t.Errorf("err = %v, want ErrTrashOtherDevice", err)
	}
	if !exists(src) {
		t.Error("the item was moved or removed")
	}
	if exists(filepath.Dir(trash)) {
		t.Error("a trash directory was created on the other device")
	}
}

func TestSameDevice(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	mkfile(t, file, 1)
	if !sameDevice(file, filepath.Join(dir, "not", "yet", "there")) {
		t.Error("a missing trash dir must be judged by its nearest existing parent")
	}
	if sameDevice(filepath.Join(dir, "missing"), dir) {
		t.Error("a missing item is on no device")
	}
}
