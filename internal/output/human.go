// @author Seok Kyun. Choi.
// @since 2026-09-07
package output

import (
	"fmt"
	"io"
	"os"
	"strings"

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
// When the trees share files, a closing line gives the total with each file
// counted once.
func WriteHuman(w io.Writer, result Result) {
	color := isatty.IsTerminal(os.Stdout.Fd())

	for _, v := range result.Volumes {
		fmt.Fprintf(w, "📊 %s\n", v.Path)
		frac := v.UsedFraction()
		warn := ""
		if frac >= 0.85 {
			warn = "  ⚠️  공간 부족"
		}
		if v.VolumeUsed > 0 {
			// APFS: Used is the whole container, so show this volume's own share too.
			fmt.Fprintf(w, "   총 %s · 이 볼륨 %s · 컨테이너 전체 사용 %s (%.0f%%) · 가용 %s%s\n\n",
				FormatSize(v.Total), FormatSize(v.VolumeUsed), FormatSize(v.Used), frac*100, FormatSize(v.Avail), warn)
		} else {
			fmt.Fprintf(w, "   총 %s · 사용 %s (%.0f%%) · 가용 %s%s\n\n",
				FormatSize(v.Total), FormatSize(v.Used), frac*100, FormatSize(v.Avail), warn)
		}
	}

	var sum int64
	for i, tree := range result.Trees {
		sum += tree.Size
		fmt.Fprintf(w, "%s  %s%s\n", tree.Path, FormatSize(tree.Size), sharedNote(tree))
		if tree.PermissionDenied > 0 {
			fmt.Fprintf(w, "   권한 때문에 못 읽음 %d개\n", tree.PermissionDenied)
		}
		if tree.Hidden > 0 {
			fmt.Fprintf(w, "   숨은 공간 %s%s\n", FormatSize(tree.Hidden), hiddenCauses(tree.HiddenCauses))
		} else if i < len(result.Unique) && tree.VolumeUsed > 0 && result.Unique[i] > tree.VolumeUsed {
			// Without this line a scan larger than the disk has no explanation.
			fmt.Fprintf(w, "   볼륨 사용량 %s보다 스캔 합계가 큼 — 블록을 함께 쓰는 복제(clone) 파일이 파일마다 세어짐\n",
				FormatSize(tree.VolumeUsed))
		}
		renderChildren(w, tree, "", color)
		fmt.Fprintln(w)
	}

	if len(result.Trees) > 1 && result.Total != sum {
		fmt.Fprintf(w, "합계  %s (여러 경로에 걸친 같은 파일은 한 번만 셈)\n\n", FormatSize(result.Total))
	}
}

// sharedNote is the suffix telling how much of a node's size is hard-linked
// from outside it; empty when nothing is shared.
func sharedNote(n *diskusage.Node) string {
	if n.Shared <= 0 {
		return ""
	}
	return "  공유 " + FormatSize(n.Shared)
}

// hiddenCauses renders what may hold the hidden space, e.g.
// " — 권한 때문에 못 읽음 3개 · 로컬 스냅샷 2개 · 비우기 가능 3.9GB".
func hiddenCauses(c *diskusage.HiddenCauses) string {
	if c == nil {
		return ""
	}
	var parts []string
	if c.PermissionDenied > 0 {
		parts = append(parts, fmt.Sprintf("권한 때문에 못 읽음 %d개", c.PermissionDenied))
	}
	if c.LocalSnapshots > 0 {
		parts = append(parts, fmt.Sprintf("로컬 스냅샷 %d개", c.LocalSnapshots))
	}
	if c.Purgeable > 0 {
		parts = append(parts, "비우기 가능 "+FormatSize(c.Purgeable))
	}
	if len(parts) == 0 {
		return ""
	}
	return " — " + strings.Join(parts, " · ")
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
		fmt.Fprintf(w, "%s%s%s  %s%s\n", prefix, branch, child.Name, line, sharedNote(child))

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
