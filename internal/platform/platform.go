// @author Seok Kyun. Choi.
// @since 2026-11-08

// Package platform tells which environment diskman runs in: plain Linux or
// macOS, WSL1 or WSL2. It imports no other diskman package; only cli uses it.
package platform

import (
	"os"
	"strings"
)

// OSReleasePath is the kernel release file WSL is detected from.
const OSReleasePath = "/proc/sys/kernel/osrelease"

// DistroPlaceholder stands in for the distribution name when
// WSL_DISTRO_NAME is not set.
const DistroPlaceholder = "<배포판>"

// Info describes the running environment. WSL2 implies WSL.
type Info struct {
	WSL    bool
	WSL2   bool
	Distro string // WSL_DISTRO_NAME, or DistroPlaceholder when unset
}

// Parse classifies a kernel osrelease string: "microsoft" (any case) means
// WSL, and "WSL2" (any case) in it means WSL2.
func Parse(osrelease string) (wsl, wsl2 bool) {
	s := strings.ToLower(osrelease)
	if !strings.Contains(s, "microsoft") {
		return false, false
	}
	return true, strings.Contains(s, "wsl2")
}

// DistroName returns the WSL distribution name from getenv, or the
// placeholder when it is empty.
func DistroName(getenv func(string) string) string {
	if n := strings.TrimSpace(getenv("WSL_DISTRO_NAME")); n != "" {
		return n
	}
	return DistroPlaceholder
}

// Detect reads the real osrelease file and environment. A file that cannot
// be read (macOS, minimal containers) means not WSL.
func Detect() Info {
	return detect(OSReleasePath, os.Getenv)
}

func detect(path string, getenv func(string) string) Info {
	b, err := os.ReadFile(path)
	if err != nil {
		return Info{Distro: DistroName(getenv)}
	}
	wsl, wsl2 := Parse(string(b))
	return Info{WSL: wsl, WSL2: wsl2, Distro: DistroName(getenv)}
}
