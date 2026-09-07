// @author Seok Kyun. Choi.
// @since 2026-09-07
package output

import "fmt"

// FormatSize renders bytes as a human-readable size using binary (1024)
// units, matching `du -h` / `df -h` conventions (e.g. 1536 -> "1.5KB").
func FormatSize(bytes int64) string {
	const unit = 1024.0
	if bytes < 0 {
		return "0B"
	}
	size := float64(bytes)
	if size < unit {
		return fmt.Sprintf("%dB", bytes)
	}
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	div := unit
	i := 0
	for size/div >= unit && i < len(units)-1 {
		div *= unit
		i++
	}
	return fmt.Sprintf("%.1f%s", size/div, units[i])
}
