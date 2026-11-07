// @author Seok Kyun. Choi.
// @since 2026-10-26
package output

import (
	"bytes"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/memusage"
)

func TestHumanMemOutputStripsControlCharacters(t *testing.T) {
	evil := "x\x1b]0;pwned\x07\x1b[2J"
	var buf bytes.Buffer
	WriteMem(&buf, FormatHuman, MemData{Apps: []memusage.App{{
		Name: evil, Count: 1,
		Processes: []memusage.Process{{PID: 5, Name: evil, Cwd: "/tmp/" + evil}},
	}}})
	WriteKillTargets(&buf, []memusage.Process{{PID: 5, Name: evil, Cwd: evil}}, nil)
	WriteKillResults(&buf, []memusage.Result{{PID: 5, Name: evil, Result: "terminated"}})
	if strings.ContainsAny(buf.String(), "\x1b\x07") {
		t.Errorf("control characters reached the terminal output: %q", buf.String())
	}
}

func TestWriteMemHidesZeroCompressed(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteMem(&buf, FormatHuman, MemData{Stats: memusage.Stats{Total: 1 << 30}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "압축기") {
		t.Errorf("zero compressed must be hidden: %q", buf.String())
	}
	buf.Reset()
	if err := WriteMem(&buf, FormatHuman, MemData{Stats: memusage.Stats{Total: 1 << 30, Compressed: 1 << 20}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "압축기") {
		t.Errorf("compressed must show when non-zero: %q", buf.String())
	}
}
