// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// hasPath reports whether paths holds p, comparing the way Windows does.
func hasPath(paths []string, p string) bool {
	for _, q := range paths {
		if samePath(q, p) || samePath(q, realPath(p)) {
			return true
		}
	}
	return false
}

// waitFor calls OpenFiles until paths holds want, as a child process needs a
// moment to start; it returns the last answer.
func waitFor(t *testing.T, want string) []string {
	t.Helper()
	var paths []string
	for range 50 {
		var err error
		if paths, err = OpenFiles(15 * time.Second); err != nil {
			t.Fatalf("OpenFiles: %v", err)
		}
		if hasPath(paths, want) {
			return paths
		}
		time.Sleep(100 * time.Millisecond)
	}
	return paths
}

// startHanging starts a single process that does nothing for 30 seconds, in
// dir, with command as its PowerShell command (a "#" comment in it shows up in
// the command line and does nothing), and stops it when the test ends. One
// process only: a grandchild would outlive the kill and keep dir busy.
func startHanging(t *testing.T, dir, command string) {
	t.Helper()
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", command)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}

func TestOpenFilesSeesAFileThisProcessHolds(t *testing.T) {
	p := filepath.Join(t.TempDir(), "held.bin")
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	start := time.Now()
	paths, err := OpenFiles(15 * time.Second)
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("OpenFiles: %d paths in %v", len(paths), took.Round(time.Millisecond))
	if !hasPath(paths, p) {
		t.Errorf("the file this process holds is not in the %d paths returned", len(paths))
	}
	if took > 10*time.Second {
		t.Errorf("OpenFiles took %v, want well under the 10s default", took)
	}
}

// The handle of another process has to be duplicated into this one: a folder
// a child runs in is held by the child alone.
func TestOpenFilesSeesAFolderAnotherProcessRunsIn(t *testing.T) {
	dir := t.TempDir()
	startHanging(t, dir, "Start-Sleep -Seconds 30")

	if paths := waitFor(t, dir); !hasPath(paths, dir) {
		t.Errorf("the folder a child process runs in is not in the %d paths returned", len(paths))
	}
}

// A process that points at a path without keeping a file open there (an npx
// server, a Gradle daemon) is seen through its command line.
func TestOpenFilesSeesAPathInAnotherProcessesCommandLine(t *testing.T) {
	watched := filepath.Join(t.TempDir(), "npm-cache", "_npx", "abc123")
	if err := os.MkdirAll(watched, 0o755); err != nil {
		t.Fatal(err)
	}
	startHanging(t, os.TempDir(), "Start-Sleep -Seconds 30 # "+watched)

	if paths := waitFor(t, watched); !hasPath(paths, watched) {
		t.Errorf("the path in the child's command line is not in the %d paths returned", len(paths))
	}
}

func TestMarkInUseSeesAHeldFileThroughOpenFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	held := filepath.Join(dir, "sub", "held.bin")
	mkfile(t, held, 100)
	f, err := os.Open(held)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	idle := filepath.Join(t.TempDir(), "idle")
	mkfile(t, filepath.Join(idle, "f"), 100)

	open, err := OpenFiles(15 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	items := []Item{
		{Rule: &Rule{ID: "busy", Action: ActionContents}, Paths: []string{dir}, Size: 1, Status: StatusReady},
		{Rule: &Rule{ID: "idle", Action: ActionContents}, Paths: []string{idle}, Size: 1, Status: StatusReady},
	}
	MarkInUse(items, open, nil)

	if items[0].Status != StatusInUse {
		t.Errorf("the cache with a held file is %q, want in use", items[0].Status)
	}
	if items[1].Status != StatusReady {
		t.Errorf("the idle cache is %q, want ready", items[1].Status)
	}
}

// blockedDirHandle returns a handle on dir with a synchronous
// ReadDirectoryChangesW waiting on it. That locks the handle's file object, so
// asking for the path of a duplicate of it blocks until something in dir
// changes: the kind of handle a file watcher leaves in a process.
func blockedDirHandle(t *testing.T, dir string) windows.Handle {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		var n uint32
		_ = windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), false, windows.FILE_NOTIFY_CHANGE_FILE_NAME, &n, nil, 0)
	}()
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(dir, "release"), []byte("x"), 0o644) // a change ends the waiting call
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		_ = windows.CloseHandle(h)
	})
	time.Sleep(300 * time.Millisecond) // let the call start waiting
	return h
}

// dupHandle returns a duplicate of h in this process. The namer takes the handle
// it is given and closes it, so a test hands it a copy and keeps its own.
func dupHandle(t *testing.T, h windows.Handle) windows.Handle {
	t.Helper()
	me := windows.CurrentProcess()
	var dup windows.Handle
	if err := windows.DuplicateHandle(me, h, me, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		t.Fatal(err)
	}
	return dup
}

// The worker that reads a path may block for good on one handle. The namer
// leaves that handle behind and works again for the next one.
func TestNamerLeavesABlockedHandleBehind(t *testing.T) {
	h := blockedDirHandle(t, t.TempDir())
	names := newNamer()
	defer names.close()

	if _, answered := names.name(dupHandle(t, h), 300*time.Millisecond); answered {
		t.Skip("this Windows answers the path of a watched folder: there is no blocked call to leave behind")
	}

	file := filepath.Join(t.TempDir(), "ordinary.bin")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, answered := names.name(dupHandle(t, windows.Handle(f.Fd())), 5*time.Second)
	if !answered || !samePath(got, realPath(file)) {
		t.Errorf("after a blocked handle the next one gave %q (answered=%v), want %q", got, answered, realPath(file))
	}
}

// One such handle anywhere on the machine must not fail the whole lookup:
// the rest is still read, and in a time that does not eat the 10 seconds.
func TestOpenFilesGoesOnPastAHandleThatBlocks(t *testing.T) {
	blockedDirHandle(t, t.TempDir())
	held := filepath.Join(t.TempDir(), "held.bin")
	if err := os.WriteFile(held, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(held)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	start := time.Now()
	paths, err := OpenFiles(20 * time.Second)
	took := time.Since(start)
	if err != nil {
		t.Fatalf("a blocked handle failed the whole lookup: %v", err)
	}
	t.Logf("OpenFiles past a blocked handle: %d paths in %v", len(paths), took.Round(time.Millisecond))
	if !hasPath(paths, held) {
		t.Error("the other handles were not read after the blocked one")
	}
	if took > 10*time.Second {
		t.Errorf("took %v, want well under 10s", took)
	}
}

func namingCount() int {
	n := 0
	naming.Range(func(_, _ any) bool { n++; return true })
	return n
}

// A duplicate left open on a blocked object is itself a blocked handle for the
// next lookup, and diskman looks twice in a run: without the naming list each
// lookup would block on the duplicates of all the lookups before it and leave
// one more for each, 1, 2, 3 ... of them, until the limit gave up. Each lookup
// must leave the same number behind.
func TestRepeatedLookupsDoNotPileUpBlockedHandles(t *testing.T) {
	blockedDirHandle(t, t.TempDir())

	var added []int
	for i := range 8 {
		before := namingCount()
		if _, err := OpenFiles(20 * time.Second); err != nil {
			t.Fatalf("lookup %d failed: %v", i+1, err)
		}
		added = append(added, namingCount()-before)
	}
	t.Logf("duplicates each lookup left behind: %v", added)
	if added[0] == 0 {
		t.Skip("this Windows answers the path of a watched folder: nothing blocks, nothing is left behind")
	}
	if added[7] > added[0]+2 {
		t.Errorf("lookups left %v behind: the blocked handles are piling up", added)
	}
}

// A path read that was given up on keeps its duplicate on the naming list while
// the call is blocked, and when the call finally returns its worker takes the
// handle off the list and closes it. It must come off the list: the system hands
// the value out again, and the lookup must not mistake the next handle that gets
// it for one it is still stuck on.
func TestBlockedHandleIsListedUntilItsWorkerClosesIt(t *testing.T) {
	dir := t.TempDir()
	h := blockedDirHandle(t, dir)
	dup := dupHandle(t, h)
	names := newNamer()
	defer names.close()
	if _, answered := names.name(dup, 200*time.Millisecond); answered {
		t.Skip("this Windows answers the path of a watched folder: there is no blocked call to give up on")
	}
	if !isNaming(dup) {
		t.Fatal("the duplicate a lookup gave up on is not on the naming list")
	}

	// A change in the folder ends the watch call and frees the file object.
	if err := os.WriteFile(filepath.Join(dir, "wake"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(5 * time.Second); isNaming(dup) && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	if isNaming(dup) {
		t.Error("the worker did not take the handle off the list after its blocked call returned")
	}
}

var procGetProcessHandleCount = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")

// handleCount is how many handles this process has open.
func handleCount(t *testing.T) uint32 {
	t.Helper()
	var n uint32
	if r, _, err := procGetProcessHandleCount.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&n))); r == 0 {
		t.Fatalf("GetProcessHandleCount: %v", err)
	}
	return n
}

// A lookup duplicates every file handle on the machine, thousands of them, to
// read their paths: each duplicate must be closed again, by the worker that
// read it. A leak here would grow with the number of handles on the machine.
func TestOpenFilesClosesEveryDuplicateItOpens(t *testing.T) {
	if _, err := OpenFiles(20 * time.Second); err != nil { // the first lookup starts threads and the like
		t.Fatal(err)
	}
	before := handleCount(t)
	paths, err := OpenFiles(20 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	after := handleCount(t)
	t.Logf("handles of this process: %d before a lookup, %d after (%d paths found)", before, after, len(paths))
	if after > before+50 {
		t.Errorf("the lookup left %d handles open: its duplicates are not all closed", after-before)
	}
}

// A PC with more handles than the first buffer holds takes the growing path;
// start the buffer tiny to run it here, where the first 8MB is plenty.
func TestHandleTableGrowsWhenTheFirstBufferIsTooSmall(t *testing.T) {
	old := handleTableStart
	handleTableStart = 4096
	t.Cleanup(func() { handleTableStart = old })

	table, err := readHandleTable(time.Now().Add(15 * time.Second))
	if err != nil {
		t.Fatalf("readHandleTable: %v", err)
	}
	if len(table) <= 4096 {
		t.Errorf("buffer is %d bytes, want it grown past the 4096 it started with", len(table))
	}
	entries, err := handleEntries(table)
	if err != nil || len(entries) == 0 {
		t.Errorf("entries = %d, err = %v, want a table with handles in it", len(entries), err)
	}
}

func TestHandleEntriesRefusesACountThatDoesNotFitTheBuffer(t *testing.T) {
	buf := make([]byte, 64)
	*(*uintptr)(unsafe.Pointer(&buf[0])) = ^uintptr(0) // a count that would overflow count*size
	if _, err := handleEntries(buf); err == nil {
		t.Error("a garbage count must be refused, not trusted")
	}
}

func TestPathsInCommandLine(t *testing.T) {
	for cmdline, want := range map[string][]string{
		`node.exe C:\Users\me\AppData\Local\npm-cache\_npx\ab\node_modules\.bin\mcp.js --stdio`: {`C:\Users\me\AppData\Local\npm-cache\_npx\ab\node_modules\.bin\mcp.js`},
		`java.exe -Dgradle.home=C:/Users/me/.gradle -jar "C:\Program Files\x\a.jar"`:            {`C:\Users\me\.gradle`, `C:\Program Files\x\a.jar`},
		`chrome.exe "--user-data-dir=C:\Users\me\Chrome Profile"`:                               {`C:\Users\me\Chrome Profile`},
		`cmd.exe /c echo hi`: nil,
		`tool.exe x:y a:b`:   nil,
		// several paths in one argument, a network share, and a letter inside a word
		`java.exe -cp C:\a\x.jar;C:\b\y.jar Main`:         {`C:\a\x.jar`, `C:\b\y.jar`},
		`robocopy.exe \\srv\share\dir D:\backup`:          {`\\srv\share\dir`, `D:\backup`},
		`curl.exe https://example.com/x -o C:\tmp\x.html`: {`C:\tmp\x.html`},
	} {
		if got := pathsInCommandLine(cmdline); !reflect.DeepEqual(got, want) {
			t.Errorf("pathsInCommandLine(%q) = %q, want %q", cmdline, got, want)
		}
	}
}

func TestTrimNamespace(t *testing.T) {
	for in, want := range map[string]string{
		`\\?\C:\Users\me`:          `C:\Users\me`,
		`\\?\UNC\srv\share\x`:      `\\srv\share\x`,
		`C:\already\plain`:         `C:\already\plain`,
		`\\server\share\no-prefix`: `\\server\share\no-prefix`,
	} {
		if got := trimNamespace(in); got != want {
			t.Errorf("trimNamespace(%q) = %q, want %q", in, got, want)
		}
	}
}
