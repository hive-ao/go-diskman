// @author Seok Kyun. Choi.
// @since 2026-11-08
package memusage

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// clockTicks is the USER_HZ /proc/<pid>/stat times are counted in; it is 100
// on every Linux architecture Go supports.
const clockTicks = 100

// parseMeminfo reads /proc/meminfo. Used = MemTotal − MemAvailable, Cached =
// Cached + Buffers, App = AnonPages. Wired and Compressed have no Linux
// counterpart and stay 0.
func parseMeminfo(data string) (Stats, error) {
	kb := map[string]uint64{}
	for _, line := range strings.Split(data, "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		if n, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			kb[key] = n
		}
	}
	total, ok := kb["MemTotal"]
	if !ok {
		return Stats{}, fmt.Errorf("meminfo에 MemTotal이 없습니다")
	}
	avail, ok := kb["MemAvailable"]
	if !ok {
		avail = kb["MemFree"] + kb["Cached"] + kb["Buffers"]
	}
	const k = 1024
	st := Stats{
		Total:     total * k,
		Used:      (total - min(total, avail)) * k,
		App:       kb["AnonPages"] * k,
		Cached:    (kb["Cached"] + kb["Buffers"]) * k,
		Free:      kb["MemFree"] * k,
		SwapTotal: kb["SwapTotal"] * k,
		SwapUsed:  (kb["SwapTotal"] - min(kb["SwapTotal"], kb["SwapFree"])) * k,
	}
	return st, nil
}

// procStat is the part of /proc/<pid>/stat diskman uses.
type procStat struct {
	Comm       string
	State      byte
	PPID       int
	CPUTicks   uint64 // utime + stime
	StartTicks uint64 // since boot
}

// parseProcStat reads /proc/<pid>/stat. The name is in parentheses and may
// itself contain spaces and parentheses, so fields are split after the last ")".
func parseProcStat(data string) (procStat, error) {
	open := strings.IndexByte(data, '(')
	end := strings.LastIndexByte(data, ')')
	if open < 0 || end < open {
		return procStat{}, fmt.Errorf("stat 형식이 올바르지 않습니다")
	}
	f := strings.Fields(data[end+1:])
	// f[0]=state(3) f[1]=ppid(4) ... f[11]=utime(14) f[12]=stime(15) ... f[19]=starttime(22)
	if len(f) < 20 || f[0] == "" {
		return procStat{}, fmt.Errorf("stat 필드가 부족합니다")
	}
	num := func(i int) (uint64, error) { return strconv.ParseUint(f[i], 10, 64) }
	ppid, err := num(1)
	if err != nil {
		return procStat{}, err
	}
	ut, err := num(11)
	if err != nil {
		return procStat{}, err
	}
	st, err := num(12)
	if err != nil {
		return procStat{}, err
	}
	start, err := num(19)
	if err != nil {
		return procStat{}, err
	}
	return procStat{
		Comm:       data[open+1 : end],
		State:      f[0][0],
		PPID:       int(ppid),
		CPUTicks:   ut + st,
		StartTicks: start,
	}, nil
}

// parseStatusUID reads the real UID from /proc/<pid>/status.
func parseStatusUID(data string) (uint32, error) {
	for _, line := range strings.Split(data, "\n") {
		if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
			f := strings.Fields(rest)
			if len(f) > 0 {
				n, err := strconv.ParseUint(f[0], 10, 32)
				return uint32(n), err
			}
		}
	}
	return 0, fmt.Errorf("status에 Uid가 없습니다")
}

// parsePss reads the Pss line of /proc/<pid>/smaps_rollup, in bytes.
func parsePss(data string) (uint64, bool) {
	for _, line := range strings.Split(data, "\n") {
		if rest, ok := strings.CutPrefix(line, "Pss:"); ok {
			f := strings.Fields(rest)
			if len(f) > 0 {
				if n, err := strconv.ParseUint(f[0], 10, 64); err == nil {
					return n * 1024, true
				}
			}
		}
	}
	return 0, false
}

// parseBtime reads the boot time (Unix seconds) from /proc/stat.
func parseBtime(data string) (int64, bool) {
	for _, line := range strings.Split(data, "\n") {
		if rest, ok := strings.CutPrefix(line, "btime "); ok {
			n, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// cmdlineName returns the base name of argv[0] from /proc/<pid>/cmdline
// (NUL separated), or "" when empty (kernel threads).
func cmdlineName(data string) string {
	argv0, _, _ := strings.Cut(data, "\x00")
	argv0 = strings.TrimSpace(argv0)
	if argv0 == "" {
		return ""
	}
	return strings.TrimPrefix(filepath.Base(argv0), "-")
}

// procSystem is the System over a /proc tree. root is "/proc" in production
// and a fixture directory in tests.
type procSystem struct {
	root string
}

func (s procSystem) read(parts ...string) (string, error) {
	b, err := os.ReadFile(filepath.Join(append([]string{s.root}, parts...)...))
	return string(b), err
}

func (s procSystem) Stats() (Stats, error) {
	data, err := s.read("meminfo")
	if err != nil {
		return Stats{}, fmt.Errorf("메모리 현황을 읽을 수 없습니다: %w", err)
	}
	return parseMeminfo(data)
}

func (s procSystem) Processes() ([]Process, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return nil, fmt.Errorf("프로세스 목록을 읽을 수 없습니다: %w", err)
	}
	var out []Process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if p, err := s.Process(pid); err == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

func (s procSystem) Process(pid int) (Process, error) {
	pdir := strconv.Itoa(pid)
	statData, err := s.read(pdir, "stat")
	if err != nil {
		return Process{}, ErrNotFound
	}
	ps, err := parseProcStat(statData)
	if err != nil {
		return Process{}, ErrNotFound
	}
	p := Process{PID: pid, PPID: ps.PPID, Name: ps.Comm, Zombie: ps.State == 'Z'}
	if data, err := s.read(pdir, "status"); err == nil {
		if uid, err := parseStatusUID(data); err == nil {
			p.UID = uid
		}
	}
	if data, err := s.read(pdir, "cmdline"); err == nil {
		if name := cmdlineName(data); name != "" {
			p.Name = name
		}
	}
	if link, err := os.Readlink(filepath.Join(s.root, pdir, "exe")); err == nil {
		p.Path = strings.TrimSuffix(link, " (deleted)")
	}
	if link, err := os.Readlink(filepath.Join(s.root, pdir, "cwd")); err == nil {
		p.Cwd = link
	}
	if data, err := s.read(pdir, "smaps_rollup"); err == nil {
		if pss, ok := parsePss(data); ok {
			p.Footprint = &pss
		}
	}
	cpu := float64(ps.CPUTicks) / clockTicks
	p.CPUSeconds = &cpu
	if data, err := s.read("stat"); err == nil {
		if btime, ok := parseBtime(data); ok {
			p.StartTime = time.Unix(btime, 0).Add(time.Duration(ps.StartTicks) * time.Second / clockTicks)
		}
	}
	return p, nil
}

func (s procSystem) Signal(pid int, sig syscall.Signal) error {
	return syscall.Kill(pid, sig)
}
