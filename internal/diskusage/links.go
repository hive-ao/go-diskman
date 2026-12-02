// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import (
	"os"
	"slices"
	"strings"
	"sync"
)

// linkRec is one path under which a hard-linked file was met.
type linkRec struct {
	id   fileID
	size int64
	path string
}

// Links records the hard-linked files met while scanning. The walk only
// appends to it; nothing is worked out until Resolve, so recording does not
// add a second pass over the filesystem. Safe for concurrent use.
type Links struct {
	mu   sync.Mutex
	recs []linkRec
}

// NewLinks returns an empty recorder to pass as TreeOptions.Links.
func NewLinks() *Links { return &Links{} }

func (l *Links) add(recs []linkRec) {
	if len(recs) == 0 {
		return
	}
	l.mu.Lock()
	l.recs = append(l.recs, recs...)
	l.mu.Unlock()
}

// Totals is what a whole run adds up to once every file is counted once.
type Totals struct {
	// Total is the disk usage of all scanned paths together. It is smaller
	// than the sum of the trees' sizes when hard links (or overlapping
	// paths) made the same file count under more than one of them.
	Total int64
	// Unique holds, per tree and in the same order, that tree's size with
	// each hard-linked file counted once.
	Unique []int64
}

// Resolve fills in Node.Shared across trees and returns the run's totals.
// Call it once, after every BuildTree that was given links has returned.
//
// A node shares a file when the scan found a link to it inside the node and
// another one outside it — in a sibling, another tree, anywhere. Two links
// inside the same node are not shared. Links the scan never reached are
// unknown, so Shared is a lower bound.
//
// Membership is decided from the recorded file paths rather than from the
// nodes the walk built, because applyLimits has already dropped some of
// those. The result depends only on which links exist, not on the order the
// parallel walk met them in.
func Resolve(trees []*Node, links *Links) Totals {
	totals := Totals{Unique: make([]int64, len(trees))}

	index := map[string][]*Node{}
	rootOf := map[*Node]int{}
	for i, t := range trees {
		rootOf[t] = i
		totals.Unique[i] = t.Size
		indexNodes(index, t)
	}

	kept := independentRoots(trees)
	for i, t := range trees {
		if kept[i] {
			totals.Total += t.Size
		}
	}

	counts := map[*Node]int{}
	for _, g := range groupLinks(links) {
		k := len(g.paths)
		// Every recorded path lies under exactly one independent root, so
		// the sum of their sizes holds this file k times.
		totals.Total -= int64(k-1) * g.size

		clear(counts)
		for _, p := range g.paths {
			for anc, ok := p, true; ok; anc, ok = parentPath(anc) {
				for _, n := range index[anc] {
					counts[n]++
				}
			}
		}
		for n, c := range counts {
			if c < k {
				n.Shared += g.size
			}
			if i, isRoot := rootOf[n]; isRoot {
				totals.Unique[i] -= int64(c-1) * g.size
			}
		}
	}
	return totals
}

// linkGroup is one hard-linked file and the distinct paths found for it.
type linkGroup struct {
	size  int64
	paths []string
}

// groupLinks gathers the records per file. Paths are de-duplicated because
// overlapping scan paths record the same path twice.
func groupLinks(links *Links) []*linkGroup {
	if links == nil {
		return nil
	}
	links.mu.Lock()
	defer links.mu.Unlock()

	byID := map[fileID]*linkGroup{}
	var groups []*linkGroup
	for _, r := range links.recs {
		g := byID[r.id]
		if g == nil {
			g = &linkGroup{size: r.size}
			byID[r.id] = g
			groups = append(groups, g)
		}
		g.paths = append(g.paths, r.path)
	}
	for _, g := range groups {
		if len(g.paths) > 1 {
			slices.Sort(g.paths)
			g.paths = slices.Compact(g.paths)
		}
	}
	return groups
}

func indexNodes(index map[string][]*Node, n *Node) {
	index[n.Path] = append(index[n.Path], n)
	for _, c := range n.Children {
		indexNodes(index, c)
	}
}

// parentPath returns the directory holding p, or false once p is the
// filesystem root (or has no parent to speak of).
func parentPath(p string) (string, bool) {
	i := strings.LastIndexByte(p, os.PathSeparator)
	switch {
	case i < 0, p == string(os.PathSeparator):
		return "", false
	case i == 0:
		return string(os.PathSeparator), true
	default:
		return p[:i], true
	}
}

// independentRoots reports, per tree, whether its files are counted by no
// other tree. A tree is dropped when an earlier identical path or an
// enclosing path's walk already covers it, so that asking for both a
// directory and something inside it does not double the total.
func independentRoots(trees []*Node) []bool {
	kept := make([]bool, len(trees))
	mounts := mountPoints()
	for i, t := range trees {
		kept[i] = true
		for j, o := range trees {
			if i == j {
				continue
			}
			if o.Path == t.Path {
				if j < i {
					kept[i] = false
				}
			} else if walkReaches(o.Path, t.Path, mounts) {
				kept[i] = false
			}
			if !kept[i] {
				break
			}
		}
	}
	return kept
}

// walkReaches reports whether BuildTree(from) descends into the directory
// to. It applies the walk's own stopping rules: symlinks are never followed,
// and below from's direct children a mount point or a change of device ends
// the descent (a direct child is walked even when it is a mount).
func walkReaches(from, to string, mounts map[string]bool) bool {
	sep := string(os.PathSeparator)
	prefix := from
	if !strings.HasSuffix(prefix, sep) {
		prefix += sep
	}
	if !strings.HasPrefix(to, prefix) {
		return false
	}

	var childDev uint64
	p := strings.TrimSuffix(prefix, sep)
	for depth, name := range strings.Split(to[len(prefix):], sep) {
		p += sep + name
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		dev, _ := device(info)
		if depth == 0 {
			childDev = dev
			continue
		}
		if mounts[p] || dev != childDev {
			return false
		}
	}
	return true
}
