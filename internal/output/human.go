// @author Seok Kyun. Choi.
// @since 2026-09-07
package output

import (
	"fmt"
	"io"
	"os"

	"github.com/mattn/go-isatty"
	"github.com/syakuis/go-diskman/internal/diskusage"
)

const (
	colorReset  = "\x1b[0m"
	colorRed    = "\x1b[31m"
	colorYellow = "\x1b[33m"
	colorBold   = "\x1b[1m"
)

// WriteHuman renders a volume summary followed by one usage tree per scanned
// path, largest entries first, colorizing entries that dominate their parent.
func WriteHuman(w io.Writer, volumes []diskusage.VolumeInfo, trees []*diskusage.Node) {
	color := isatty.IsTerminal(os.Stdout.Fd())

	for _, v := range volumes {
		fmt.Fprintf(w, "📊 %s\n", v.Path)
		frac := v.UsedFraction()
		warn := ""
		if frac >= 0.85 {
			warn = "  ⚠️  공간 부족"
		}
		fmt.Fprintf(w, "   총 %s · 사용 %s (%.0f%%) · 가용 %s%s\n\n",
			FormatSize(v.Total), FormatSize(v.Used), frac*100, FormatSize(v.Avail), warn)
	}

	for _, tree := range trees {
		fmt.Fprintf(w, "%s  %s\n", tree.Path, FormatSize(tree.Size))
		renderChildren(w, tree, "", color)
		fmt.Fprintln(w)
	}
}

func renderChildren(w io.Writer, node *diskusage.Node, prefix string, color bool) {
	total := len(node.Children)
	if node.TruncatedN > 0 {
		total++
	}
	i := 0

	for _, child := range node.Children {
		i++
		last := i == total
		branch, nextPrefix := "├── ", prefix+"│   "
		if last {
			branch, nextPrefix = "└── ", prefix+"    "
		}

		frac := 0.0
		if node.Size > 0 {
			frac = float64(child.Size) / float64(node.Size)
		}
		line := fmt.Sprintf("%s (%.0f%%)", FormatSize(child.Size), frac*100)
		if color {
			line = colorize(line, frac)
		}
		fmt.Fprintf(w, "%s%s%s  %s\n", prefix, branch, child.Name, line)

		renderChildren(w, child, nextPrefix, color)
	}

	if node.TruncatedN > 0 {
		fmt.Fprintf(w, "%s└── … 외 %d개  %s\n", prefix, node.TruncatedN, FormatSize(node.TruncatedSize))
	}
}

func colorize(s string, frac float64) string {
	switch {
	case frac >= 0.5:
		return colorBold + colorRed + s + colorReset
	case frac >= 0.2:
		return colorYellow + s + colorReset
	default:
		return s
	}
}
