// @author Seok Kyun. Choi.
// @since 2026-09-07

// Package output renders scan results as either a colorized tree for
// terminals or JSON for other programs (e.g. a future GUI) to consume.
package output

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// Format identifies how scan results should be rendered.
type Format string

const (
	FormatHuman Format = "human"
	FormatJSON  Format = "json"
)

// Result is the top-level payload rendered to the user.
type Result struct {
	Volumes []diskusage.VolumeInfo `json:"volumes"`
	Trees   []*diskusage.Node      `json:"trees"`
}

// Write renders result to w according to format.
func Write(w io.Writer, format Format, result Result) error {
	switch format {
	case FormatJSON:
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(result)
	case FormatHuman, "":
		WriteHuman(w, result.Volumes, result.Trees)
		return nil
	default:
		return fmt.Errorf("알 수 없는 출력 형식: %s", format)
	}
}
