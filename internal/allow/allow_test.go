// @author Seok Kyun. Choi.
// @since 2026-11-05
package allow

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func use(t *testing.T, content string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "allow.yaml")
	if content != "" {
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(SetPathForTest(p))
}

func TestCheck(t *testing.T) {
	var na *NotAllowedError
	use(t, "")
	if err := Check("mem kill", "r"); !errors.As(err, &na) {
		t.Errorf("missing file: %v, want NotAllowedError", err)
	}
	use(t, "diskman:\n  - mem kill\n")
	if err := Check("mem kill", "r"); err != nil {
		t.Errorf("listed: %v", err)
	}
	use(t, "github-cli:\n  - mem kill\ndiskman:\n  - mem\n")
	if err := Check("mem kill", "r"); !errors.As(err, &na) {
		t.Errorf("other bin / prefix only: %v", err)
	}
	use(t, "diskman: [mem kill\n")
	if err := Check("mem kill", "r"); err == nil || errors.As(err, &na) {
		t.Errorf("broken yaml: %v, want plain error", err)
	}
}

func TestPathIgnoresEnvAndHome(t *testing.T) {
	t.Setenv("HIVE_CLI_ALLOW_FILE", "/tmp/evil.yaml")
	t.Setenv("HOME", t.TempDir())
	p := Path()
	if p == "/tmp/evil.yaml" || (p != "" && strings.HasPrefix(p, os.Getenv("HOME"))) {
		t.Fatalf("Path() = %q follows the environment", p)
	}
	if p != "" && !strings.HasSuffix(p, "/.config/hive-cli/allow.yaml") {
		t.Errorf("Path() = %q", p)
	}
}
