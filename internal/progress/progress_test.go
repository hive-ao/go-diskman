// @author Seok Kyun. Choi.
// @since 2026-11-03
package progress

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mattn/go-runewidth"
)

func TestDisabledWritesNothing(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()

	if Enabled(w, false) {
		t.Error("a pipe is not a terminal; Enabled must be false")
	}
	line := Start(w, Enabled(w, false), func(Frame) string { return "x" })
	if line != nil {
		t.Error("Start must return nil when drawing is off")
	}
	line.Stop() // must not panic on nil
}

func TestAgentNeverDraws(t *testing.T) {
	if Enabled(os.Stderr, true) {
		t.Error("agent mode must never draw, terminal or not")
	}
}

func TestStopErasesLineAndStopsDrawing(t *testing.T) {
	var buf bytes.Buffer
	line := start(&buf, func() int { return 80 }, time.Millisecond, func(f Frame) string { return "scanning" })
	time.Sleep(10 * time.Millisecond)
	line.Stop()
	line.Stop() // second call is a no-op

	out := buf.String()
	if !strings.Contains(out, "scanning") {
		t.Errorf("output %q never drew the line", out)
	}
	if !strings.HasSuffix(out, "\r\x1b[K") {
		t.Errorf("output %q must end by erasing the line", out)
	}
	n := buf.Len()
	time.Sleep(10 * time.Millisecond)
	if buf.Len() != n {
		t.Error("the line was redrawn after Stop")
	}
}

func TestDrawFitsWidthAndStripsControl(t *testing.T) {
	var buf bytes.Buffer
	line := start(&buf, func() int { return 20 }, time.Hour, func(f Frame) string {
		return "\x1b]0;evil\x07" + strings.Repeat("가", 30)
	})
	line.Stop()

	drawn := strings.TrimSuffix(strings.TrimPrefix(buf.String(), "\r\x1b[K"), "\r\x1b[K")
	if strings.ContainsAny(drawn, "\x1b\x07") {
		t.Errorf("control characters reached the terminal: %q", drawn)
	}
	if w := runewidth.StringWidth(drawn); w > 19 {
		t.Errorf("drawn width = %d, want <= 19 (one short of the terminal)", w)
	}
}

func TestBar(t *testing.T) {
	tests := []struct {
		done, total int64
		want        string
	}{
		{0, 100, "[░░░░░░░░░░]   0%"},
		{70, 100, "[███████░░░]  70%"},
		{100, 100, "[██████████] 100%"},
		{150, 100, "[██████████] 100%"},
		{5, 0, "[░░░░░░░░░░]   0%"},
		{-5, 100, "[░░░░░░░░░░]   0%"},
	}
	for _, tt := range tests {
		if got := Bar(tt.done, tt.total, 10); got != tt.want {
			t.Errorf("Bar(%d, %d) = %q, want %q", tt.done, tt.total, got, tt.want)
		}
	}
}

func TestWithPath(t *testing.T) {
	tests := []struct {
		name, prefix, path string
		width              int
		want               string
	}{
		{"fits", "> ", "/a/b", 20, "> /a/b"},
		{"keeps the tail", "> ", "/Users/me/Library/Caches/go-build", 16, "> ...es/go-build"},
		{"wide runes", "> ", "/사용자/문서/캐시", 10, "> .../캐시"},
		{"no room", "0123456789", "/a/b", 12, "0123456789"},
		{"empty path", "> ", "", 20, "> "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := WithPath(tt.prefix, tt.path, tt.width)
			if got != tt.want {
				t.Errorf("WithPath = %q, want %q", got, tt.want)
			}
			if w := runewidth.StringWidth(got); w > tt.width {
				t.Errorf("width = %d, want <= %d", w, tt.width)
			}
		})
	}
}

func TestCountAndElapsed(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 999: "999", 1000: "1,000", 128402: "128,402", 1234567: "1,234,567"} {
		if got := Count(n); got != want {
			t.Errorf("Count(%d) = %q, want %q", n, got, want)
		}
	}
	for d, want := range map[time.Duration]string{12 * time.Second: "12s", 83 * time.Second: "1m23s"} {
		if got := Elapsed(d); got != want {
			t.Errorf("Elapsed(%v) = %q, want %q", d, got, want)
		}
	}
}
