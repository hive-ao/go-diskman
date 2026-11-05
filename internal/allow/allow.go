// @author Seok Kyun. Choi.
// @since 2026-11-05

// Package allow reads the shared hive CLI allow list
// (~/.config/hive-cli/allow.yaml) that opens irreversible commands for AI
// callers. It mirrors go-platform-cli's pkg/guard file format so one file
// governs every CLI and MCP server; diskman reads it itself rather than
// depending on that private module.
//
//	diskman:
//	  - mem kill
//
// A missing file opens nothing. A file that can't be read or parsed is an
// error and also opens nothing. There is no environment variable or flag
// that opens a command or moves the file — only the file, which a person
// edits. The home directory comes from the user database (passwd) for this
// uid, not from $HOME, and tests redirect with SetPathForTest, which panics
// outside a test binary. (HIVE_CLI_ALLOW_FILE used to move the path; with it
// an agent could swap the list in one command line.)
package allow

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// DisplayPath is the allow file location as shown to people.
const DisplayPath = "~/.config/hive-cli/allow.yaml"

// testPath replaces the allow file path; only SetPathForTest sets it.
var testPath string

// SetPathForTest points the check at path until the returned func runs.
func SetPathForTest(path string) (restore func()) {
	if !testing.Testing() {
		panic("allow.SetPathForTest called outside a test binary")
	}
	prev := testPath
	testPath = path
	return func() { testPath = prev }
}

// Bin is diskman's key in the allow file.
const Bin = "diskman"

// Path returns the allow file's path, or "" when the account's home can't be
// looked up (the check then stays closed).
func Path() string {
	if testPath != "" {
		return testPath
	}
	u, err := user.LookupId(strconv.Itoa(os.Getuid()))
	if err != nil || u.HomeDir == "" {
		return ""
	}
	return filepath.Join(u.HomeDir, ".config", "hive-cli", "allow.yaml")
}

// NotAllowedError is a command the allow file does not open.
type NotAllowedError struct {
	Op     string
	Reason string
	Path   string
}

func (e *NotAllowedError) Error() string {
	return fmt.Sprintf("diskman %s는 되돌릴 수 없는 작업이라 에이전트 모드에서 기본으로 막혀 있습니다 — %s. 허용하려면 사람이 %s의 %q 목록에 %q를 넣으세요",
		e.Op, e.Reason, e.Path, Bin, e.Op)
}

// Check returns nil when op (a command path without the root, e.g.
// "mem kill") is listed under diskman, a *NotAllowedError when it isn't,
// and a plain error when the file is unreadable.
func Check(op, reason string) error {
	path := Path()
	if path == "" {
		return &NotAllowedError{Op: op, Reason: reason, Path: DisplayPath}
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &NotAllowedError{Op: op, Reason: reason, Path: path}
	}
	if err != nil {
		return fmt.Errorf("허용 목록 %s를 읽지 못했습니다: %w", path, err)
	}
	m := map[string][]string{}
	if err := yaml.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("허용 목록 %s가 올바른 YAML(바이너리 이름 → 명령 경로 목록)이 아닙니다 — 아무것도 열지 않습니다: %w", path, err)
	}
	for _, a := range m[Bin] {
		if strings.TrimSpace(a) == op {
			return nil
		}
	}
	return &NotAllowedError{Op: op, Reason: reason, Path: path}
}
