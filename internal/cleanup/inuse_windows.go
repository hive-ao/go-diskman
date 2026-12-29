// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// NtQuerySystemInformation and NtQueryInformationProcess classes the
// x/sys/windows package has no name for.
const (
	systemExtendedHandleInformation = 64
	processCommandLineInformation   = 60
)

// maxHandleTable bounds the memory taken to read the system handle table.
const maxHandleTable = 512 << 20

// handleEntry is SYSTEM_HANDLE_TABLE_ENTRY_INFO_EX.
type handleEntry struct {
	Object                uintptr
	UniqueProcessID       uintptr
	HandleValue           uintptr
	GrantedAccess         uint32
	CreatorBackTraceIndex uint16
	ObjectTypeIndex       uint16
	HandleAttributes      uint32
	Reserved              uint32
}

// OpenFiles returns the paths a process of this machine has in use, the
// Windows counterpart of lsof and /proc/<pid>/fd:
//
//   - every file or folder a process has open, including the folder it runs in
//     (its handle table, read with NtQuerySystemInformation);
//   - every path written in the command line of a running process, which is how
//     an npx-started server or a Gradle daemon points at its cache without
//     keeping a file open;
//   - the image file of every running process.
//
// A process it cannot open (another user, an elevated one) is skipped: what it
// holds open is not seen here. A file held without FILE_SHARE_DELETE cannot be
// deleted anyway, but one held with it (node, java, the browsers) can, so on
// Windows a lookup that fails holds every path item back (holdAllWhenLookupFails).
// A handle whose path cannot be read in time — a folder watched with a
// synchronous ReadDirectoryChangesW blocks the call for good — is skipped and
// the rest is still read. A timeout of zero or less means DefaultCommandTimeout;
// reading longer is reported as an error, which MarkInUse treats like any other
// lookup failure.
func OpenFiles(timeout time.Duration) ([]string, error) {
	deadline := time.Now().Add(timeoutOrDefault(timeout))
	type result struct {
		paths []string
		err   error
	}
	done := make(chan result, 1)
	// A call into the system can block on an odd handle and cannot be
	// cancelled: the read runs on its own goroutine and is abandoned at the
	// deadline instead of holding the listing.
	go func() {
		paths, err := readInUse(deadline)
		done <- result{paths, err}
	}()
	select {
	case r := <-done:
		return r.paths, r.err
	case <-time.After(time.Until(deadline)):
		return nil, errCommandTimeout
	}
}

func readInUse(deadline time.Time) ([]string, error) {
	set := map[string]struct{}{}
	if err := openHandlePaths(deadline, set); err != nil {
		return nil, err
	}
	if err := processPaths(deadline, set); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	return out, nil
}

// openHandlePaths adds the path behind every open file or folder handle of
// every process it can reach.
func openHandlePaths(deadline time.Time, set map[string]struct{}) error {
	// A handle of our own tells which object type index is "File"; it must be
	// open before the table is read.
	marker, err := os.Open(os.Args[0])
	if err != nil {
		if exe, e2 := os.Executable(); e2 == nil {
			marker, err = os.Open(exe)
		}
		if err != nil {
			return err
		}
	}
	defer marker.Close()

	table, err := readHandleTable(deadline)
	if err != nil {
		return err
	}
	entries, err := handleEntries(table)
	if err != nil {
		return err
	}
	self := uintptr(windows.GetCurrentProcessId())
	fileType, ok := fileTypeIndex(entries, self, marker.Fd())
	if !ok {
		return errors.New("핸들 표에서 파일 형식을 찾지 못함")
	}

	procs := map[uintptr]windows.Handle{}
	defer func() {
		for _, h := range procs {
			if h != 0 {
				_ = windows.CloseHandle(h)
			}
		}
	}()
	me := windows.CurrentProcess()
	names := newNamer()
	defer names.close()
	stuck := 0
	// File objects a path read blocked on in this lookup: the other handles to
	// them (a pipe inherited by a process tree) would block the same way.
	blocked := map[uintptr]struct{}{}
	for _, e := range entries {
		if e.ObjectTypeIndex != fileType {
			continue
		}
		// Counted after the filter: only a few thousand of the millions of
		// handles in the table are files, so a check on every 1024th entry
		// would hardly ever run.
		if time.Now().After(deadline) {
			return errCommandTimeout
		}
		if _, bad := blocked[e.Object]; bad {
			continue
		}
		if e.UniqueProcessID == self && isNaming(windows.Handle(e.HandleValue)) {
			continue // a duplicate an earlier lookup of this process is still stuck on
		}
		h, seen := procs[e.UniqueProcessID]
		if !seen {
			var err error
			if h, err = windows.OpenProcess(windows.PROCESS_DUP_HANDLE, false, uint32(e.UniqueProcessID)); err != nil {
				h = 0
			}
			procs[e.UniqueProcessID] = h
		}
		if h == 0 {
			continue
		}
		var dup windows.Handle
		if windows.DuplicateHandle(h, windows.Handle(e.HandleValue), me, &dup, 0, false, windows.DUPLICATE_SAME_ACCESS) != nil {
			continue
		}
		// names owns dup from here on: its worker closes it, whether the path
		// comes back at once or the call blocks and returns much later.
		p, answered := names.name(dup, handleNameWait)
		if !answered {
			// The call is blocked on this handle and keeps the duplicate open
			// (see naming); go on with the next handle.
			if e.Object != 0 { // newer Windows shows a normal user no kernel addresses
				blocked[e.Object] = struct{}{}
			}
			if stuck++; stuck > maxStuckHandles {
				return errTooManyStuckHandles
			}
			continue
		}
		if p != "" {
			set[p] = struct{}{}
		}
	}
	return nil
}

// handleNameWait is how long one handle's path may take. A normal answer takes
// microseconds.
const handleNameWait = 250 * time.Millisecond

// maxStuckHandles is how many handles may block before the lookup gives up:
// each one leaves a thread and a handle behind. What blocks is nearly always a
// pipe or a watched folder, never a cache file, so the number is generous — the
// deadline is what bounds the time (each one takes handleNameWait of it) — and
// it stops a lookup with a very long timeout from piling up threads.
const maxStuckHandles = 64

var errTooManyStuckHandles = errors.New("경로를 읽다가 멈추는 핸들이 너무 많음")

// naming is the set of duplicate handles (by value) a worker is still reading
// the path of. The worker takes its duplicate off the list and closes it when
// the read returns; a read that blocks leaves it listed, and open, for as long
// as it blocks. The next lookup — diskman looks twice in a run, when it lists
// and right before it deletes — meets that duplicate in the handle table and
// skips it, where it would block on it all over again and leave one more
// duplicate behind each time.
var naming sync.Map // windows.Handle → struct{}

func isNaming(h windows.Handle) bool {
	_, ok := naming.Load(h)
	return ok
}

// namer asks for the path behind a handle on a worker goroutine, so a call
// that never returns costs one handle and not the whole lookup. The worker owns
// every handle it is given and is the only one that closes it: there is no
// moment when two parties both think a handle is theirs to close.
type namer struct {
	jobs    chan windows.Handle
	results chan string
}

func newNamer() *namer {
	n := &namer{}
	n.start()
	return n
}

func (n *namer) start() {
	n.jobs, n.results = make(chan windows.Handle), make(chan string, 1)
	go func(jobs <-chan windows.Handle, results chan<- string) {
		buf := make([]uint16, 1024)
		for h := range jobs {
			p := finalPath(h, &buf)
			// Off the list before the close, so a handle value the system hands
			// out again is never taken for this one.
			naming.Delete(h)
			_ = windows.CloseHandle(h)
			results <- p // a buffer of one: a worker that was given up on does not wait here
		}
	}(n.jobs, n.results)
}

// name returns the path of h, and false when the worker did not answer within
// wait. name takes h: its worker closes it, now or when a blocked call returns.
// A worker that did not answer is blocked inside the system call, so it is left
// behind (closing jobs lets it end) and a new worker takes over.
func (n *namer) name(h windows.Handle, wait time.Duration) (string, bool) {
	naming.Store(h, struct{}{}) // listed before the worker can see it
	n.jobs <- h
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case p := <-n.results:
		return p, true
	case <-t.C:
		select {
		case p := <-n.results: // it answered as the time ran out
			return p, true
		default:
		}
		close(n.jobs)
		n.start()
		return "", false
	}
}

func (n *namer) close() { close(n.jobs) }

// handleTableStart is the size of the first buffer the handle table is read
// into. A variable so a test can start small and make it grow.
var handleTableStart uint32 = 8 << 20

// readHandleTable reads the system handle table, growing the buffer while the
// table is larger than it (it grows between two calls too).
func readHandleTable(deadline time.Time) ([]byte, error) {
	size := handleTableStart
	for {
		if time.Now().After(deadline) {
			return nil, errCommandTimeout
		}
		buf := make([]byte, size)
		var need uint32
		err := windows.NtQuerySystemInformation(systemExtendedHandleInformation, unsafe.Pointer(&buf[0]), size, &need)
		if err == nil {
			return buf, nil
		}
		if st, ok := err.(windows.NTStatus); !ok || st != windows.STATUS_INFO_LENGTH_MISMATCH {
			return nil, err
		}
		next := need + need/8 + (1 << 20)
		if next <= size {
			next = size * 2
		}
		if next > maxHandleTable {
			return nil, errors.New("핸들 표가 너무 커서 읽지 않음")
		}
		size = next
	}
}

// handleEntries views the table buffer as SYSTEM_HANDLE_INFORMATION_EX: a
// count and a reserved word, then the entries.
func handleEntries(buf []byte) ([]handleEntry, error) {
	header := 2 * unsafe.Sizeof(uintptr(0))
	if uintptr(len(buf)) < header {
		return nil, errors.New("핸들 표가 비어 있음")
	}
	count := *(*uintptr)(unsafe.Pointer(&buf[0]))
	if count == 0 {
		return nil, nil
	}
	// Divide instead of multiplying: a garbage count must not overflow into
	// a size that fits.
	if count > (uintptr(len(buf))-header)/unsafe.Sizeof(handleEntry{}) {
		return nil, errors.New("핸들 표 크기가 맞지 않음")
	}
	return unsafe.Slice((*handleEntry)(unsafe.Pointer(&buf[header])), count), nil
}

// fileTypeIndex finds the object type index of files: the type of a handle
// this process opened itself on a file.
func fileTypeIndex(entries []handleEntry, pid, handle uintptr) (uint16, bool) {
	for _, e := range entries {
		if e.UniqueProcessID == pid && e.HandleValue == handle {
			return e.ObjectTypeIndex, true
		}
	}
	return 0, false
}

// finalPath is the path a file or folder handle points at, or "" for a handle
// that is not on a disk (a pipe, a device) or whose path cannot be read.
func finalPath(h windows.Handle, buf *[]uint16) string {
	if ft, err := windows.GetFileType(h); err != nil || ft != windows.FILE_TYPE_DISK {
		return ""
	}
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &(*buf)[0], uint32(len(*buf)), 0)
		if err != nil || n == 0 {
			return ""
		}
		if int(n) >= len(*buf) {
			*buf = make([]uint16, n+1)
			continue
		}
		return trimNamespace(windows.UTF16ToString((*buf)[:n]))
	}
}

// trimNamespace turns the \\?\ form GetFinalPathNameByHandle returns into the
// plain path the rules use.
func trimNamespace(p string) string {
	if rest, ok := strings.CutPrefix(p, `\\?\UNC\`); ok {
		return `\\` + rest
	}
	return strings.TrimPrefix(p, `\\?\`)
}

// pathStart finds where a Windows path starts inside a command-line argument:
// a drive letter ("C:\", "C:/") or a network share ("\\server\").
var pathStart = regexp.MustCompile(`[A-Za-z]:[\\/]|\\\\[^\\/\s"']+[\\/]`)

// pathsInCommandLine returns the Windows paths written in a command line:
// "--dir=C:\x\y", "-Dhome=C:/Users/me", a bare "C:\x", a share "\\srv\x\y".
// An argument may hold several (a classpath "C:\a.jar;C:\b.jar"); each runs from
// its start to the next one or the end of the argument. A letter that is part
// of a word ("https://") is not a drive.
func pathsInCommandLine(cmdline string) []string {
	args, err := windows.DecomposeCommandLine(cmdline)
	if err != nil {
		args = strings.Fields(cmdline)
	}
	var out []string
	for _, a := range args {
		var starts []int
		for _, loc := range pathStart.FindAllStringIndex(a, -1) {
			if i := loc[0]; i > 0 && isWordByte(a[i-1]) && a[i] != '\\' {
				continue // "s:/" inside "https://"
			}
			starts = append(starts, loc[0])
		}
		for i, s := range starts {
			end := len(a)
			if i+1 < len(starts) {
				end = starts[i+1]
			}
			if p := strings.TrimRight(a[s:end], `\/"',; `); len(p) > 3 {
				out = append(out, strings.ReplaceAll(p, "/", `\`))
			}
		}
	}
	return out
}

func isWordByte(b byte) bool {
	return b == '_' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// processPaths adds the image file and the command-line paths of every
// process it can query.
func processPaths(deadline time.Time, set map[string]struct{}) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	err = windows.Process32First(snap, &pe)
	for n := 0; err == nil; n++ {
		if n%64 == 0 && time.Now().After(deadline) {
			return errCommandTimeout
		}
		addProcessPaths(pe.ProcessID, set)
		err = windows.Process32Next(snap, &pe)
	}
	return nil
}

func addProcessPaths(pid uint32, set map[string]struct{}) {
	if pid == 0 {
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)

	img := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(img))
	if windows.QueryFullProcessImageName(h, 0, &img[0], &size) == nil && size > 0 {
		set[windows.UTF16ToString(img[:size])] = struct{}{}
	}
	for _, p := range pathsInCommandLine(commandLineOf(h)) {
		set[p] = struct{}{}
	}
}

// commandLineOf reads the command line of the process h, or "" when it cannot.
func commandLineOf(h windows.Handle) string {
	buf := make([]byte, 4096)
	for range 4 {
		var need uint32
		err := windows.NtQueryInformationProcess(h, processCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(len(buf)), &need)
		if err == nil {
			return (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0])).String()
		}
		st, ok := err.(windows.NTStatus)
		if !ok || (st != windows.STATUS_INFO_LENGTH_MISMATCH && st != windows.STATUS_BUFFER_OVERFLOW && st != windows.STATUS_BUFFER_TOO_SMALL) {
			return ""
		}
		buf = make([]byte, max(need, uint32(2*len(buf))))
	}
	return ""
}
