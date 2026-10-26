// @author Seok Kyun. Choi.
// @since 2026-10-26

//go:build darwin

package memusage

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// rusageV0 mirrors struct rusage_info_v0 from <sys/resource.h>.
type rusageV0 struct {
	UUID          [16]byte
	UserTime      uint64
	SystemTime    uint64
	PkgIdle       uint64
	IntWakeups    uint64
	Pageins       uint64
	WiredSize     uint64
	ResidentSize  uint64
	PhysFootprint uint64
	StartAbs      uint64
	ExitAbs       uint64
}

// bsdInfo mirrors struct proc_bsdinfo from <sys/proc_info.h>.
type bsdInfo struct {
	Flags, Status, XStatus, PID, PPID  uint32
	UID, GID, RUID, RGID, SVUID, SVGID uint32
	RFU1                               uint32
	Comm                               [16]byte
	Name                               [32]byte
	NFiles, PGID, PJobC, ETDev, ETPGID uint32
	Nice                               int32
	StartSec, StartUsec                uint64
}

// vmStat64 mirrors struct vm_statistics64 from <mach/vm_statistics.h>.
type vmStat64 struct {
	Free, Active, Inactive, Wire                    uint32
	ZeroFill, Reactivations, Pageins, Pageouts      uint64
	Faults, CowFaults, Lookups, Hits, Purges        uint64
	PurgeableCount, SpeculativeCount                uint32
	Decompressions, Compressions, Swapins, Swapouts uint64
	CompressorPageCount, ThrottledCount             uint32
	ExternalPageCount, InternalPageCount            uint32
	TotalUncompressedPagesInCompressor              uint64
}

// vnodePathInfo mirrors struct proc_vnodepathinfo: the current and root
// directory, each a vnode_info (152 bytes) followed by a MAXPATHLEN path.
type vnodePathInfo struct {
	CdirInfo [152]byte
	CdirPath [1024]byte
	RdirInfo [152]byte
	RdirPath [1024]byte
}

const (
	procPidTBSDInfo      = 3 // PROC_PIDTBSDINFO
	procPidVnodePathInfo = 9 // PROC_PIDVNODEPATHINFO
	hostVMInfo64         = 4 // HOST_VM_INFO64
	szomb                = 5 // process status: zombie
)

type darwinSystem struct {
	listAllPIDs func(buf unsafe.Pointer, size int32) int32
	pidInfo     func(pid int32, flavor int32, arg uint64, buf unsafe.Pointer, size int32) int32
	pidRusage   func(pid int32, flavor int32, buf unsafe.Pointer) int32
	pidPath     func(pid int32, buf unsafe.Pointer, size uint32) int32
	hostSelf    func() uint32
	hostStats   func(host uint32, flavor int32, out unsafe.Pointer, count *uint32) int32
	// timebase converts mach absolute time (what rusage reports CPU time in)
	// to nanoseconds: ns = ticks * numer / denom.
	timebaseNumer, timebaseDenom uint64
}

var (
	sysOnce sync.Once
	sysInst *darwinSystem
	sysErr  error
)

// NewSystem returns the macOS implementation, which calls libSystem
// through purego (no cgo).
func NewSystem() (System, error) {
	sysOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			sysErr = fmt.Errorf("libSystem을 열 수 없습니다: %w", err)
			return
		}
		s := &darwinSystem{}
		purego.RegisterLibFunc(&s.listAllPIDs, lib, "proc_listallpids")
		purego.RegisterLibFunc(&s.pidInfo, lib, "proc_pidinfo")
		purego.RegisterLibFunc(&s.pidRusage, lib, "proc_pid_rusage")
		purego.RegisterLibFunc(&s.pidPath, lib, "proc_pidpath")
		purego.RegisterLibFunc(&s.hostSelf, lib, "mach_host_self")
		purego.RegisterLibFunc(&s.hostStats, lib, "host_statistics64")
		var timebase func(info *[2]uint32) int32
		purego.RegisterLibFunc(&timebase, lib, "mach_timebase_info")
		var info [2]uint32
		if timebase(&info) != 0 || info[1] == 0 {
			info = [2]uint32{1, 1}
		}
		s.timebaseNumer, s.timebaseDenom = uint64(info[0]), uint64(info[1])
		sysInst = s
	})
	return sysInst, sysErr
}

func (s *darwinSystem) Stats() (Stats, error) {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return Stats{}, fmt.Errorf("메모리 총량을 읽을 수 없습니다: %w", err)
	}
	pageSize, err := unix.SysctlUint32("vm.pagesize")
	if err != nil {
		return Stats{}, fmt.Errorf("페이지 크기를 읽을 수 없습니다: %w", err)
	}
	var v vmStat64
	count := uint32(unsafe.Sizeof(v) / 4)
	if rc := s.hostStats(s.hostSelf(), hostVMInfo64, unsafe.Pointer(&v), &count); rc != 0 {
		return Stats{}, fmt.Errorf("host_statistics64 실패 (rc=%d)", rc)
	}

	pages := func(n uint32) uint64 { return uint64(n) * uint64(pageSize) }
	app := pages(v.InternalPageCount) - min(pages(v.InternalPageCount), pages(v.PurgeableCount))
	st := Stats{
		Total:      total,
		App:        app,
		Wired:      pages(v.Wire),
		Compressed: pages(v.CompressorPageCount),
		Cached:     pages(v.ExternalPageCount) + pages(v.PurgeableCount),
		Free:       pages(v.Free),
	}
	st.Used = st.App + st.Wired + st.Compressed

	// struct xsw_usage: total, avail, used (uint64 each), then page size and flag.
	if raw, err := unix.SysctlRaw("vm.swapusage"); err == nil && len(raw) >= 24 {
		st.SwapTotal = *(*uint64)(unsafe.Pointer(&raw[0]))
		st.SwapUsed = *(*uint64)(unsafe.Pointer(&raw[16]))
	}
	return st, nil
}

func (s *darwinSystem) Processes() ([]Process, error) {
	n := s.listAllPIDs(nil, 0)
	if n <= 0 {
		return nil, fmt.Errorf("프로세스 목록을 읽을 수 없습니다")
	}
	pids := make([]int32, int(n)+64)
	n = s.listAllPIDs(unsafe.Pointer(&pids[0]), int32(len(pids)*4))
	if n <= 0 {
		return nil, fmt.Errorf("프로세스 목록을 읽을 수 없습니다")
	}
	pids = pids[:min(int(n), len(pids))]

	out := make([]Process, 0, len(pids))
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		if p, err := s.Process(int(pid)); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s *darwinSystem) Process(pid int) (Process, error) {
	var info bsdInfo
	if s.pidInfo(int32(pid), procPidTBSDInfo, 0, unsafe.Pointer(&info), int32(unsafe.Sizeof(info))) <= 0 {
		return Process{}, ErrNotFound
	}
	p := Process{
		PID:       pid,
		PPID:      int(info.PPID),
		UID:       info.UID,
		Name:      cString(info.Name[:]),
		StartTime: time.Unix(int64(info.StartSec), int64(info.StartUsec)*1000),
		Zombie:    info.Status == szomb,
	}
	if p.Name == "" {
		p.Name = cString(info.Comm[:])
	}

	var ru rusageV0
	if s.pidRusage(int32(pid), 0, unsafe.Pointer(&ru)) == 0 {
		fp := ru.PhysFootprint
		p.Footprint = &fp
		ticks := ru.UserTime + ru.SystemTime
		cpu := float64(ticks*s.timebaseNumer/s.timebaseDenom) / 1e9
		p.CPUSeconds = &cpu
	}
	buf := make([]byte, 4096)
	if l := s.pidPath(int32(pid), unsafe.Pointer(&buf[0]), uint32(len(buf))); l > 0 {
		p.Path = string(buf[:l])
	}
	p.Name = displayName(p, pid)

	var vp vnodePathInfo
	if s.pidInfo(int32(pid), procPidVnodePathInfo, 0, unsafe.Pointer(&vp), int32(unsafe.Sizeof(vp))) > 0 {
		p.Cwd = cString(vp.CdirPath[:])
	}
	return p, nil
}

// bsdNameLimit is the length at which the kernel's process name is cut.
const bsdNameLimit = 31

// displayName picks the name a person recognises. The kernel name comes
// from the executable's file name, which for a CLI installed under a version
// directory is the version ("2.1.310"); argv[0] is what the program calls
// itself. Bundled apps are named by their bundle (see AppName) and skip the
// lookup.
func displayName(p Process, pid int) string {
	if strings.Contains(p.Path, ".app/") {
		return p.Name
	}
	if name := argv0Name(pid); name != "" {
		return name
	}
	if len(p.Name) >= bsdNameLimit && p.Path != "" {
		return filepath.Base(p.Path)
	}
	return p.Name
}

// argv0Name reads the base name of a process's argv[0] from KERN_PROCARGS2:
// argc (int32), the executable path, NUL padding, then argv. Other users'
// processes are not readable and yield "".
func argv0Name(pid int) string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(raw) <= 4 {
		return ""
	}
	rest := raw[4:]
	i := 0
	for i < len(rest) && rest[i] != 0 {
		i++
	}
	for i < len(rest) && rest[i] == 0 {
		i++
	}
	argv0 := cString(rest[i:])
	return strings.TrimPrefix(filepath.Base(argv0), "-")
}

func (s *darwinSystem) Signal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}

func cString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}
