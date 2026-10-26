// @author Seok Kyun. Choi.
// @since 2026-10-26
package memusage

import "time"

// Sample reads every process in first again after interval and fills
// CPUDeltaSeconds with the CPU time each used meanwhile. A process that
// exited or was replaced by one reusing its PID keeps no delta. Memory use
// cannot say whether memory is in use; a process that stayed idle while
// holding memory is the closest observable sign of "held but unused".
// sleep is time.Sleep outside tests.
func Sample(sys System, first []Process, interval time.Duration, sleep func(time.Duration)) []Process {
	sleep(interval)
	out := make([]Process, len(first))
	copy(out, first)
	for i, p := range out {
		cur, err := sys.Process(p.PID)
		if err != nil || !cur.StartTime.Equal(p.StartTime) || cur.CPUSeconds == nil || p.CPUSeconds == nil {
			continue
		}
		d := *cur.CPUSeconds - *p.CPUSeconds
		if d < 0 {
			d = 0
		}
		out[i].CPUDeltaSeconds = &d
	}
	return out
}
