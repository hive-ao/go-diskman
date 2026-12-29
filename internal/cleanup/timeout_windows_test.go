// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"strings"
	"testing"
	"time"
)

func TestRunLimitedKillsAHungWindowsCommand(t *testing.T) {
	start := time.Now()
	_, err := runLimited(300*time.Millisecond, "cmd", "/c", "ping -n 6 127.0.0.1 >nul")
	if err != errCommandTimeout {
		t.Fatalf("err = %v, want errCommandTimeout", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("returned after %v", d)
	}
}

func TestRunLimitedReturnsTheOutputOfAFastCommand(t *testing.T) {
	out, err := runLimited(10*time.Second, "cmd", "/c", "echo hello")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != "hello" {
		t.Errorf("output = %q, want hello", got)
	}
}
