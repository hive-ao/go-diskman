// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

func TestParseLsof(t *testing.T) {
	out := []byte("p123\nfcwd\nn/Users/me\nf4\nn/Users/me/Library/Caches/x/data\np456\nf3\nn/dev/null\n")
	got := parseLsof(out)
	want := []string{"/Users/me", "/Users/me/Library/Caches/x/data", "/dev/null"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("parseLsof = %v, want %v", got, want)
	}
}

func TestMarkInUsePrefix(t *testing.T) {
	items := []Item{
		{Rule: &Rule{}, Paths: []string{"/a/Cache"}, Status: StatusReady},
		{Rule: &Rule{}, Paths: []string{"/a/Cache2"}, Status: StatusReady},
	}
	MarkInUse(items, []string{"/a/Cache/x"}, nil)
	if items[0].Status != StatusInUse {
		t.Error("/a/Cache has an open file under it and must be in use")
	}
	if items[1].Status != StatusReady {
		t.Error("/a/Cache2 must not match /a/Cache/x")
	}
}

func TestMarkInUseLsofFailure(t *testing.T) {
	items := []Item{
		{Rule: &Rule{}, Paths: []string{"/a"}, App: "Chrome", Status: StatusReady},
		{Rule: &Rule{}, Paths: []string{"/b"}, Status: StatusReady},
	}
	MarkInUse(items, nil, errors.New("lsof missing"))
	if items[0].Status != StatusInUse {
		t.Error("app item must be treated as in use when lsof fails")
	}
	if items[1].Status != StatusReady {
		t.Error("non-app item stays ready when lsof fails")
	}
}

func TestMarkInUseSkipsToolManagedItems(t *testing.T) {
	items := []Item{
		{Rule: &Rule{Action: ActionCommand}, Paths: []string{"/c/go-build"}, Status: StatusReady},
		{Rule: &Rule{Provider: "docker-build-cache"}, Status: StatusReady},
		{Rule: &Rule{Action: ActionContents}, Paths: []string{"/c/gradle"}, Status: StatusReady},
	}
	MarkInUse(items, []string{"/c/go-build/x", "/c/gradle/y"}, nil)
	if items[0].Status != StatusReady || items[1].Status != StatusReady {
		t.Error("command and provider items are cleaned by their own tool and must not be blocked by open files")
	}
	if items[2].Status != StatusInUse {
		t.Error("path item with an open file must be in use")
	}
}

func TestMarkInUseChecksProviderItemsWithPaths(t *testing.T) {
	items := []Item{{Rule: &Rule{Provider: "jetbrains-old-versions"}, Paths: []string{"/j/IntelliJIdea2025.3"}, Status: StatusReady}}
	MarkInUse(items, []string{"/j/IntelliJIdea2025.3/x"}, nil)
	if items[0].Status != StatusInUse {
		t.Error("a provider item that deletes paths itself must still be checked for open files")
	}
}

func TestMarkInUseOlderThanDropsOnlyBusyEntries(t *testing.T) {
	env := testEnv(t)
	busy := filepath.Join(env.TmpDir, "busy")
	idle := filepath.Join(env.TmpDir, "idle")
	mkfile(t, filepath.Join(busy, "f"), 4096)
	mkfile(t, filepath.Join(idle, "f"), 4096)
	r := &Rule{Action: ActionRemove, OlderThan: Duration(time.Hour)}
	items := []Item{{Rule: r, Paths: []string{busy, idle}, Size: 1, Status: StatusReady}}

	MarkInUse(items, []string{filepath.Join(busy, "f")}, nil)

	if items[0].Status != StatusReady || len(items[0].Paths) != 1 || items[0].Paths[0] != idle {
		t.Errorf("item = %+v, want only the idle entry left and still ready", items[0])
	}
}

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
