// @author Seok Kyun. Choi.
// @since 2026-10-26

//go:build !darwin && !linux

package memusage

import "errors"

// NewSystem is only implemented for macOS and Linux.
func NewSystem() (System, error) {
	return nil, errors.New("mem은 macOS와 Linux에서만 지원합니다")
}
