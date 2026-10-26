// @author Seok Kyun. Choi.
// @since 2026-10-26

// Package memusage reads system memory and per-process memory, groups
// processes into apps and terminates processes.
package memusage

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Stats is system memory in bytes, classified like Activity Monitor:
// Used = App + Wired + Compressed. Cached file pages are reclaimable on
// demand and are not part of Used. The split is an approximation.
type Stats struct {
	Total      uint64 `json:"total"`
	Used       uint64 `json:"used"`
	App        uint64 `json:"app"`
	Wired      uint64 `json:"wired"`
	Compressed uint64 `json:"compressed"`
	Cached     uint64 `json:"cached"`
	Free       uint64 `json:"free"`
	SwapTotal  uint64 `json:"swap_total"`
	SwapUsed   uint64 `json:"swap_used"`
}

// Process is one running process. Footprint is the physical memory the
// process accounts for (macOS phys_footprint, which does not count shared
// memory twice); it is nil when the process is not readable by this user.
type Process struct {
	PID  int    `json:"pid"`
	PPID int    `json:"ppid"`
	UID  uint32 `json:"uid"`
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
	// Cwd is the working directory, which tells apart sessions of the same
	// program. Empty when it cannot be read (other users' processes).
	Cwd       string    `json:"cwd,omitempty"`
	Footprint *uint64   `json:"footprint"`
	StartTime time.Time `json:"start_time"`
	// CPUSeconds is the CPU time (user + system) the process has used since
	// it started; nil when unreadable.
	CPUSeconds *float64 `json:"cpu_seconds,omitempty"`
	// CPUDeltaSeconds is the CPU time used during a sampling interval; set
	// only by Sample. Near zero means the process was idle meanwhile.
	CPUDeltaSeconds *float64 `json:"cpu_delta_seconds,omitempty"`
	Zombie          bool     `json:"-"`
}

// InvalidError is a request that can never work, as opposed to a target that
// happens not to exist right now.
type InvalidError string

// Error returns the message.
func (e InvalidError) Error() string { return string(e) }

// ErrNotFound is returned by System.Process for a PID that does not exist.
var ErrNotFound = errors.New("프로세스를 찾을 수 없습니다")

// System is the operating system access memusage needs. Tests replace it
// so no real process is touched.
type System interface {
	Stats() (Stats, error)
	// Processes lists every readable process.
	Processes() ([]Process, error)
	// Process reads one process, or ErrNotFound.
	Process(pid int) (Process, error)
	Signal(pid int, sig syscall.Signal) error
}

// App is the processes of one application, summed.
type App struct {
	Name string `json:"name"`
	// Footprint sums the readable processes.
	Footprint  uint64 `json:"footprint"`
	Count      int    `json:"count"`
	Unreadable int    `json:"unreadable"`
	// CPUDeltaSeconds sums the processes' sampled CPU time; nil when not sampled.
	CPUDeltaSeconds *float64  `json:"cpu_delta_seconds,omitempty"`
	Processes       []Process `json:"processes,omitempty"`
}

// AppName names the app a process belongs to: the outermost .app bundle in
// its path, else the process name. A path's last element is not used — a
// CLI installed under a version directory would be named after the version.
func AppName(p Process) string {
	if i := strings.Index(p.Path, ".app/"); i >= 0 {
		return p.Path[strings.LastIndex(p.Path[:i], "/")+1 : i]
	}
	if p.Name != "" {
		return p.Name
	}
	return fmt.Sprintf("pid %d", p.PID)
}

// GroupApps groups processes by AppName, largest first.
func GroupApps(procs []Process) []App {
	byName := map[string]*App{}
	var order []string
	for _, p := range procs {
		name := AppName(p)
		a, ok := byName[name]
		if !ok {
			a = &App{Name: name}
			byName[name] = a
			order = append(order, name)
		}
		a.Count++
		if p.Footprint == nil {
			a.Unreadable++
		} else {
			a.Footprint += *p.Footprint
		}
		if p.CPUDeltaSeconds != nil {
			sum := *p.CPUDeltaSeconds
			if a.CPUDeltaSeconds != nil {
				sum += *a.CPUDeltaSeconds
			}
			a.CPUDeltaSeconds = &sum
		}
		a.Processes = append(a.Processes, p)
	}
	apps := make([]App, 0, len(order))
	for _, name := range order {
		a := byName[name]
		sort.Slice(a.Processes, func(i, j int) bool { return footprintOf(a.Processes[i]) > footprintOf(a.Processes[j]) })
		apps = append(apps, *a)
	}
	sort.SliceStable(apps, func(i, j int) bool { return apps[i].Footprint > apps[j].Footprint })
	return apps
}

func footprintOf(p Process) uint64 {
	if p.Footprint == nil {
		return 0
	}
	return *p.Footprint
}

// Ancestors returns the PIDs of self's parent chain.
func Ancestors(procs []Process, self int) map[int]bool {
	parent := map[int]int{}
	for _, p := range procs {
		parent[p.PID] = p.PPID
	}
	out := map[int]bool{}
	for pid := parent[self]; pid > 1 && !out[pid]; pid = parent[pid] {
		out[pid] = true
	}
	return out
}

// ResolveTargets turns the user's request — PIDs or one app name — into the
// processes to terminate. PIDs 0, negative and 1 are rejected because
// kill(2) would signal a process group or everything; self (this program)
// is never a target. An app name matches an app exactly, ignoring case.
func ResolveTargets(procs []Process, pids []int, app string, self int) ([]Process, error) {
	if app != "" && len(pids) > 0 {
		return nil, InvalidError("PID와 --app은 함께 쓸 수 없습니다")
	}
	if app == "" && len(pids) == 0 {
		return nil, InvalidError("종료할 PID 또는 --app이 필요합니다")
	}
	if app != "" {
		var out []Process
		var names []string
		for _, a := range GroupApps(procs) {
			names = append(names, a.Name)
			if strings.EqualFold(a.Name, app) {
				for _, p := range a.Processes {
					if p.PID != self {
						out = append(out, p)
					}
				}
			}
		}
		if len(out) == 0 {
			return nil, fmt.Errorf("%q와 일치하는 앱이 없습니다%s", app, similar(names, app))
		}
		return out, nil
	}

	byPID := map[int]Process{}
	for _, p := range procs {
		byPID[p.PID] = p
	}
	seen := map[int]bool{}
	var out []Process
	for _, pid := range pids {
		if pid <= 1 {
			return nil, InvalidError(fmt.Sprintf("PID %d는 종료할 수 없습니다 (0·음수·1은 시스템 전체에 신호가 갈 수 있음)", pid))
		}
		if pid == self {
			return nil, InvalidError(fmt.Sprintf("PID %d는 diskman 자신입니다", pid))
		}
		p, ok := byPID[pid]
		if !ok {
			return nil, fmt.Errorf("PID %d 프로세스가 없습니다", pid)
		}
		if !seen[pid] {
			seen[pid] = true
			out = append(out, p)
		}
	}
	return out, nil
}

func similar(names []string, want string) string {
	var near []string
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), strings.ToLower(want)) {
			near = append(near, n)
		}
	}
	if len(near) == 0 {
		return ""
	}
	sort.Strings(near)
	if len(near) > 5 {
		near = near[:5]
	}
	return " (비슷한 이름: " + strings.Join(near, ", ") + ")"
}
