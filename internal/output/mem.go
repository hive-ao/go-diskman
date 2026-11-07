// @author Seok Kyun. Choi.
// @since 2026-10-26
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/syakuis/go-diskman/internal/memusage"
)

// MemData is the JSON shape of `diskman mem`.
type MemData struct {
	Stats memusage.Stats `json:"stats"`
	Apps  []memusage.App `json:"apps"`
	// SampleSeconds is the sampling interval; 0 when the CPU columns are absent.
	SampleSeconds int `json:"sample_seconds,omitempty"`
}

// idleCPUPerSecond is the CPU share (of one core) below which a sampled
// process is shown as idle.
const idleCPUPerSecond = 0.01

func cpuColumn(delta *float64, seconds int) string {
	if delta == nil || seconds == 0 {
		return ""
	}
	label := fmt.Sprintf("%.2fs", *delta)
	if *delta/float64(seconds) < idleCPUPerSecond {
		label += " 유휴"
	}
	return label
}

func size(n uint64) string { return FormatSize(int64(n)) }

// WriteMem renders the memory overview. Per-process rows appear only when
// the apps carry their Processes.
func WriteMem(w io.Writer, format Format, d MemData) error {
	switch format {
	case FormatJSON:
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(d)
	case FormatHuman, "":
	default:
		return fmt.Errorf("알 수 없는 출력 형식: %s", format)
	}

	s := d.Stats
	// Compressed is 0 where the OS has no such counter (Linux): leave it out
	// instead of printing a misleading zero.
	detail := "스왑 " + size(s.SwapUsed)
	if s.Compressed > 0 {
		detail = "압축기 " + size(s.Compressed) + " · " + detail
	}
	fmt.Fprintf(w, "메모리 %s   사용 %s · 파일 캐시 %s · 여유 %s   (%s)  ※ 근사치\n\n",
		size(s.Total), size(s.Used), size(s.Cached), size(s.Free), detail)
	header := fmt.Sprintf(" %-34s %10s  %s", "앱", "점유", "프로세스")
	if d.SampleSeconds > 0 {
		header += fmt.Sprintf("   CPU(%d초간)", d.SampleSeconds)
	}
	fmt.Fprintln(w, header)
	for _, a := range d.Apps {
		count := fmt.Sprint(a.Count)
		if a.Unreadable > 0 {
			count += fmt.Sprintf(" (읽을 수 없음 %d)", a.Unreadable)
		}
		fmt.Fprintf(w, " %-34s %10s  %-14s %s\n", clip(a.Name, 34), size(a.Footprint), count, cpuColumn(a.CPUDeltaSeconds, d.SampleSeconds))
		for _, p := range a.Processes {
			fmt.Fprintf(w, "   %7d %10s  %s   %s\n", p.PID, footprint(p), processLabel(p), cpuColumn(p.CPUDeltaSeconds, d.SampleSeconds))
		}
	}
	return nil
}

// processLabel is the process name plus its working directory when known.
func processLabel(p memusage.Process) string {
	if p.Cwd == "" {
		return clip(p.Name, 40)
	}
	return clip(p.Name, 40) + "  " + clip(p.Cwd, 120)
}

func footprint(p memusage.Process) string {
	if p.Footprint == nil {
		return "-"
	}
	return size(*p.Footprint)
}

// Printable replaces control characters with "?". Process names, argv[0]
// and working directories are set by the processes themselves, so they may
// carry terminal escape sequences; JSON output is escaped already, but text
// written to a terminal must not be.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '?'
		}
		return r
	}, s)
}

func clip(s string, n int) string {
	s = Printable(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// WriteKillTargets lists what a kill would terminate.
func WriteKillTargets(w io.Writer, targets []memusage.Process, ancestors map[int]bool) {
	var total uint64
	for _, p := range targets {
		line := fmt.Sprintf("  %7d %10s  %s", p.PID, footprint(p), clip(memusage.AppName(p), 40))
		if p.Cwd != "" {
			line += "  " + clip(p.Cwd, 120)
		}
		if p.Footprint != nil {
			total += *p.Footprint
		}
		if ancestors[p.PID] {
			line += "   ⚠ 이 명령을 실행한 세션의 상위 프로세스"
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintf(w, "  합계 %s · %d개\n", size(total), len(targets))
}

// WriteKillResults renders what a kill did, one line per target.
func WriteKillResults(w io.Writer, results []memusage.Result) {
	for _, r := range results {
		line := fmt.Sprintf("  %7d %-18s %s", r.PID, r.Result, clip(r.Name, 40))
		if r.Signal != "" {
			line += " (" + r.Signal + ")"
		}
		if r.Error != "" {
			line += "  " + r.Error
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
}
