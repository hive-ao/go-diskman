// @author Seok Kyun. Choi.
// @since 2026-11-08
package memusage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestParseMeminfo(t *testing.T) {
	st, err := parseMeminfo(fixture(t, "meminfo"))
	if err != nil {
		t.Fatal(err)
	}
	const k = 1024
	want := Stats{
		Total: 16384000 * k, Used: (16384000 - 8192000) * k, App: 6144000 * k,
		Cached: (4096000 + 512000) * k, Free: 2048000 * k,
		SwapTotal: 4194304 * k, SwapUsed: (4194304 - 3145728) * k,
	}
	if st != want {
		t.Errorf("stats = %+v, want %+v", st, want)
	}
	if _, err := parseMeminfo("Foo: 1 kB\n"); err == nil {
		t.Error("meminfo without MemTotal must fail")
	}
}

func TestParseProcStat(t *testing.T) {
	ps, err := parseProcStat(fixture(t, "stat"))
	if err != nil {
		t.Fatal(err)
	}
	want := procStat{Comm: "my (weird) app", State: 'S', PPID: 1, CPUTicks: 200, StartTicks: 12345}
	if ps != want {
		t.Errorf("stat = %+v, want %+v", ps, want)
	}
	if _, err := parseProcStat("garbage"); err == nil {
		t.Error("malformed stat must fail")
	}
}

func TestParseStatusPssBtime(t *testing.T) {
	if uid, err := parseStatusUID(fixture(t, "status")); err != nil || uid != 1000 {
		t.Errorf("uid = %d, %v", uid, err)
	}
	if pss, ok := parsePss(fixture(t, "smaps_rollup")); !ok || pss != 10240*1024 {
		t.Errorf("pss = %d, %v", pss, ok)
	}
	if _, ok := parsePss("Rss: 1 kB\n"); ok {
		t.Error("missing Pss must report not ok")
	}
	if b, ok := parseBtime(fixture(t, "procstat")); !ok || b != 1700000000 {
		t.Errorf("btime = %d, %v", b, ok)
	}
	if got := cmdlineName("/opt/claude/2.1.0/bin/claude\x00--flag\x00"); got != "claude" {
		t.Errorf("cmdline name = %q", got)
	}
	if got := cmdlineName(""); got != "" {
		t.Errorf("empty cmdline name = %q", got)
	}
}

func TestProcSystem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/proc는 Linux에만 있고, 가짜 /proc는 심볼릭 링크를 만들어야 한다")
	}
	root := t.TempDir()
	write := func(rel, data string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("meminfo", fixture(t, "meminfo"))
	write("stat", fixture(t, "procstat"))
	write("4242/stat", fixture(t, "stat"))
	write("4242/status", fixture(t, "status"))
	write("4242/smaps_rollup", fixture(t, "smaps_rollup"))
	write("4242/cmdline", "/usr/bin/myapp\x00-x\x00")
	if err := os.Symlink("/usr/bin/myapp", filepath.Join(root, "4242", "exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/work/dir", filepath.Join(root, "4242", "cwd")); err != nil {
		t.Fatal(err)
	}
	// An unreadable process: no smaps_rollup, no links.
	write("77/stat", "77 (kworker) Z 2 0 0 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 5 0 0 0\n")
	write("notapid/stat", "x")

	sys := procSystem{root: root}
	procs, err := sys.Processes()
	if err != nil {
		t.Fatal(err)
	}
	if len(procs) != 2 {
		t.Fatalf("processes = %d, want 2", len(procs))
	}
	p, err := sys.Process(4242)
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "myapp" || p.PPID != 1 || p.UID != 1000 || p.Path != "/usr/bin/myapp" || p.Cwd != "/work/dir" ||
		p.Footprint == nil || *p.Footprint != 10240*1024 || p.Zombie || *p.CPUSeconds != 2 {
		t.Errorf("process = %+v", p)
	}
	if want := time.Unix(1700000000, 0).Add(12345 * 10 * time.Millisecond); !p.StartTime.Equal(want) {
		t.Errorf("start = %v, want %v", p.StartTime, want)
	}
	z, err := sys.Process(77)
	if err != nil || z.Footprint != nil || !z.Zombie || z.Name != "kworker" {
		t.Errorf("unreadable process = %+v, %v", z, err)
	}
	if _, err := sys.Process(9999); err != ErrNotFound {
		t.Errorf("missing pid error = %v, want ErrNotFound", err)
	}
	if st, err := sys.Stats(); err != nil || st.Total == 0 {
		t.Errorf("stats = %+v, %v", st, err)
	}
}
