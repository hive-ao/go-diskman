// @author Seok Kyun. Choi.
// @since 2026-11-08
package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in        string
		wsl, wsl2 bool
	}{
		{"5.15.153.1-microsoft-standard-WSL2\n", true, true},
		{"6.6.36.3-MICROSOFT-STANDARD-wsl2", true, true},
		{"4.4.0-19041-Microsoft", true, false},
		{"6.8.0-45-generic", false, false},
		{"", false, false},
	}
	for _, c := range cases {
		wsl, wsl2 := Parse(c.in)
		if wsl != c.wsl || wsl2 != c.wsl2 {
			t.Errorf("Parse(%q) = %v,%v, want %v,%v", c.in, wsl, wsl2, c.wsl, c.wsl2)
		}
	}
}

func TestDistroName(t *testing.T) {
	if got := DistroName(func(string) string { return "Ubuntu-24.04" }); got != "Ubuntu-24.04" {
		t.Errorf("got %q", got)
	}
	if got := DistroName(func(string) string { return " " }); got != DistroPlaceholder {
		t.Errorf("got %q", got)
	}
}

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "osrelease")
	if err := os.WriteFile(p, []byte("5.15-microsoft-standard-WSL2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := detect(p, func(string) string { return "Debian" })
	if !got.WSL || !got.WSL2 || got.Distro != "Debian" {
		t.Errorf("got %+v", got)
	}
	got = detect(filepath.Join(dir, "missing"), func(string) string { return "" })
	if got.WSL || got.WSL2 || got.Distro != DistroPlaceholder {
		t.Errorf("missing file: got %+v", got)
	}
}
