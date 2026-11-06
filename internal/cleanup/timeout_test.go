// @author Seok Kyun. Choi.
// @since 2026-11-06
package cleanup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBin puts an executable shell script named name first on PATH.
func fakeBin(t *testing.T, name, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

func TestRunLimitedKillsHungCommand(t *testing.T) {
	fakeBin(t, "hang", "sleep 30\n")
	start := time.Now()
	_, err := runLimited(300*time.Millisecond, "hang")
	if err != errCommandTimeout {
		t.Fatalf("err = %v, want errCommandTimeout", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("returned after %v", d)
	}
}

func TestDockerCollectHungDaemonIsUnavailable(t *testing.T) {
	dir := fakeBin(t, "docker", "echo $@ >> \"$(dirname \"$0\")/calls\"\nsleep 30\n")
	probe := &dockerProbe{}
	rule := &Rule{ID: "r"}
	env := Env{CommandTimeout: 300 * time.Millisecond}
	p := dockerProvider{dfType: "Images", label: "l", probe: probe}

	start := time.Now()
	for i := 0; i < 2; i++ {
		items, err := p.Collect(rule, env)
		if err != nil || len(items) != 1 || items[0].Status != StatusUnavailable || items[0].Note == "" {
			t.Fatalf("items = %+v err = %v", items, err)
		}
	}
	// probe is limited to 2s and shared: one `docker version`, no `system df`.
	if d := time.Since(start); d > 6*time.Second {
		t.Errorf("returned after %v", d)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if got := strings.Count(string(calls), "\n"); got != 1 || !strings.HasPrefix(string(calls), "version") {
		t.Errorf("docker calls = %q, want one version call", calls)
	}
}

func TestDockerCollectDfTimeoutIsUnavailable(t *testing.T) {
	fakeBin(t, "docker", "[ \"$1\" = version ] && exit 0\nsleep 30\n")
	p := dockerProvider{dfType: "Images", label: "l", probe: &dockerProbe{}}
	start := time.Now()
	items, err := p.Collect(&Rule{ID: "r"}, Env{CommandTimeout: 300 * time.Millisecond})
	if err != nil || len(items) != 1 || items[0].Status != StatusUnavailable || !strings.Contains(items[0].Note, "docker system df") {
		t.Fatalf("items = %+v err = %v", items, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("returned after %v", d)
	}
}

func TestDockerCollectHealthy(t *testing.T) {
	fakeBin(t, "docker", "[ \"$1\" = version ] && exit 0\necho '{\"Type\":\"Images\",\"Reclaimable\":\"1.5GB (50%)\"}'\n")
	p := dockerProvider{dfType: "Images", label: "l", probe: &dockerProbe{}}
	items, err := p.Collect(&Rule{ID: "r"}, Env{})
	if err != nil || len(items) != 1 || items[0].Status != StatusReady || items[0].Size != 1_500_000_000 {
		t.Fatalf("items = %+v err = %v", items, err)
	}
}

func TestOpenFilesTimeoutIsError(t *testing.T) {
	fakeBin(t, "lsof", "sleep 30\n")
	if _, err := OpenFiles(300 * time.Millisecond); err == nil {
		t.Fatal("want error on lsof timeout")
	}
}
