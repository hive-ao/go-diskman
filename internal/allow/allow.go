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
// that opens a command — only the file, which a person edits.
package allow

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// EnvFile overrides the allow file's path (only the path, never its content).
const EnvFile = "HIVE_CLI_ALLOW_FILE"

// Bin is diskman's key in the allow file.
const Bin = "diskman"

// Path returns the allow file's path.
func Path() string {
	if p := os.Getenv(EnvFile); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "hive-cli", "allow.yaml")
	}
	return filepath.Join(home, ".config", "hive-cli", "allow.yaml")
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
