// @author Seok Kyun. Choi.
// @since 2026-11-03

// Package progress draws a single self-updating status line (spinner or
// bar) on a terminal while diskman scans or deletes. It only draws; callers
// keep the counters and hand them over through a render function.
package progress

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/mattn/go-runewidth"
	"github.com/syakuis/go-diskman/internal/output"
	"golang.org/x/sys/unix"
)

// interval is how often the line is redrawn.
const interval = 100 * time.Millisecond

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Frame is what a render function gets on every redraw.
type Frame struct {
	Spinner string        // current spinner glyph
	Elapsed time.Duration // time since Start
	Width   int           // columns the returned line may use
}

// Render builds the status line for one redraw. It runs on the drawing
// goroutine, so whatever it reads must be safe for concurrent use.
type Render func(Frame) string

// Line is a status line being redrawn in the background. A nil *Line is
// valid and does nothing, which is what Start returns when drawing is off.
type Line struct {
	w      io.Writer
	width  func() int
	render Render
	stop   chan struct{}
	done   chan struct{}
	once   sync.Once
}

// Enabled reports whether a status line may be drawn on f: it must be a
// terminal, and agent mode never draws one (docs/design-agent.md).
func Enabled(f *os.File, agent bool) bool {
	return !agent && isatty.IsTerminal(f.Fd())
}

// Start begins redrawing render's line on f until Stop. When on is false it
// returns nil and writes nothing. Call Stop before writing anything else to
// the same terminal, or the two outputs mix on one line.
func Start(f *os.File, on bool, render Render) *Line {
	if !on {
		return nil
	}
	return start(f, func() int { return termWidth(f) }, interval, render)
}

func start(w io.Writer, width func() int, every time.Duration, render Render) *Line {
	l := &Line{w: w, width: width, render: render, stop: make(chan struct{}), done: make(chan struct{})}
	go l.loop(every)
	return l
}

func (l *Line) loop(every time.Duration) {
	defer close(l.done)
	begin := time.Now()
	tick := time.NewTicker(every)
	defer tick.Stop()
	for frame := 0; ; frame++ {
		l.draw(frame, time.Since(begin))
		select {
		case <-l.stop:
			fmt.Fprint(l.w, "\r\x1b[K")
			return
		case <-tick.C:
		}
	}
}

func (l *Line) draw(frame int, elapsed time.Duration) {
	// One column short of the edge: writing the last column makes some
	// terminals wrap, and "\r" can then only rewrite the second row.
	width := max(l.width()-1, 10)
	s := l.render(Frame{Spinner: spinnerFrames[frame%len(spinnerFrames)], Elapsed: elapsed, Width: width})
	fmt.Fprint(l.w, "\r\x1b[K"+runewidth.Truncate(output.Printable(s), width, ""))
}

// Stop stops redrawing and erases the line. It is safe to call more than
// once and on a nil *Line.
func (l *Line) Stop() {
	if l == nil {
		return
	}
	l.once.Do(func() {
		close(l.stop)
		<-l.done
	})
}

func termWidth(f *os.File) int {
	ws, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 {
		return 80
	}
	return int(ws.Col)
}

// WithPath appends path to prefix, cutting path from the left ("..." plus
// its tail) so the whole line fits in width. The tail is kept because the
// deepest directory names say the most about where the scan is.
func WithPath(prefix, path string, width int) string {
	room := width - runewidth.StringWidth(prefix)
	if path == "" || room < 4 {
		return prefix
	}
	path = output.Printable(path)
	if runewidth.StringWidth(path) <= room {
		return prefix + path
	}
	r := []rune(path)
	// ASCII on purpose: "…" is East Asian ambiguous width, counted as 2
	// columns under a Korean locale but drawn as 1 by most terminals.
	for len(r) > 0 && runewidth.StringWidth(string(r))+3 > room {
		r = r[1:]
	}
	return prefix + "..." + string(r)
}

// Bar renders done out of total as "[████░░░░] 50%" with cells cells. A
// total of zero or less shows an empty bar at 0%; done is clamped to total.
func Bar(done, total int64, cells int) string {
	pct := 0
	if total > 0 {
		pct = int(min(max(done, 0), total) * 100 / total)
	}
	filled := pct * cells / 100
	return "[" + strings.Repeat("█", filled) + strings.Repeat("░", cells-filled) + fmt.Sprintf("] %3d%%", pct)
}

// Count renders n with thousands separators, e.g. 128402 -> "128,402".
func Count(n int64) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return s
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Elapsed renders d as whole seconds, or minutes and seconds past a minute.
func Elapsed(d time.Duration) string {
	s := int(d.Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm%02ds", s/60, s%60)
}
