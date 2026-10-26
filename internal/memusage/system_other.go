// @author Seok Kyun. Choi.
// @since 2026-10-26

//go:build !darwin

package memusage

import "errors"

// NewSystem is only implemented for macOS.
func NewSystem() (System, error) {
	return nil, errors.New("mem은 macOS에서만 지원합니다")
}
