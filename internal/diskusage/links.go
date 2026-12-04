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

// cloneKey names one set of APFS clones: files that were cloned from one
// another share the id on one volume.
type cloneKey struct{ dev, id uint64 }

// cloneRec is one path whose file shares blocks with its clones.
type cloneRec struct {
	key    cloneKey
	shared int64 // allocation minus the bytes only this file holds
	path   string
}

// scanRecs is what one subtree's walk hands to Links.
type scanRecs struct {
	links  []linkRec
	clones []cloneRec
}

// Links records the hard-linked files and APFS clones met while scanning.
// The walk only appends to it; nothing is worked out until Resolve, so
// recording does not add a second pass over the filesystem. Safe for
// concurrent use.
type Links struct {
	mu     sync.Mutex
	recs   []linkRec
	clones []cloneRec
}

// NewLinks returns an empty recorder to pass as TreeOptions.Links.
func NewLinks() *Links { return &Links{} }

func (l *Links) add(r scanRecs) {
	if len(r.links) == 0 && len(r.clones) == 0 {
		return
	}
	l.mu.Lock()
	l.recs = append(l.recs, r.links...)
	l.clones = append(l.clones, r.clones...)
	l.mu.Unlock()
}

// Totals is what a whole run adds up to once every file is counted once.
type Totals struct {
	// Total is the disk usage of all scanned paths together. It is smaller
	// than the sum of the trees' sizes when hard links, clones (or
	// overlapping paths) made the same blocks count under more than one file.
	Total int64
	// Unique holds, per tree and in the same order, that tree's size with
	// each hard-linked file and each set of clones counted once.
	Unique []int64
}

// Resolve fills in Node.Shared, SharedHardlink and SharedClone across trees and returns the run's totals.
// Call it once, after every BuildTree that was given links has returned.
//
// A node shares a file when the scan found a link to it inside the node and
// another one outside it — in a sibling, another tree, anywhere. Two links
// inside the same node are not shared. Links the scan never reached are
// unknown, so Shared is a lower bound. Clones follow the same rule, with the
// blocks the clones share counted once per set (see resolveClones).
//
// Membership is decided from the recorded file paths rather than from the
// nodes the walk built, because applyLimits has already dropped some of
// those. The result depends only on which links exist, not on the order the
// parallel walk met them in.
func Resolve(trees []*Node, links *Links) Totals {
	totals := Totals{Unique: make([]int64, len(trees))}

	// Sized up front: a browse tree has a node per directory, and growing
	// the map to that size step by step leaves as much garbage again.
	nodes := 0
	for _, t := range trees {
		nodes += countNodes(t)
	}
	index := make(map[string][]*Node, nodes)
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
				n.SharedHardlink += g.size
			}
			if i, isRoot := rootOf[n]; isRoot {
				totals.Unique[i] -= int64(c-1) * g.size
			}
		}
	}
	resolveClones(links, index, rootOf, &totals)

	for _, t := range trees {
		sumShared(t)
	}
	return totals
}

// sumShared sets Shared, the one figure shown, to the hard-linked and cloned
// parts together.
func sumShared(n *Node) {
	n.Shared = n.SharedHardlink + n.SharedClone
	for _, c := range n.Children {
		sumShared(c)
	}
}

// cloneGroup is one set of clones and the distinct paths found for it.
type cloneGroup struct {
	paths  []string
	shared map[string]int64
}

// resolveClones counts each set of clones' shared blocks once.
//
// A file in a set holds shared bytes it has in common with the others and
// private bytes only it holds. Counting every file's full allocation counts
// the shared blocks once per file, so the total drops by the shared bytes of
// all the files but one. Node.SharedClone is, like the hard-link case, the
// shared bytes of the files inside a node whenever the set has a file
// outside it.
//
// A file edited after it was cloned gets a new set id and is no longer tied
// to its source, so the blocks it still shares are counted twice: the total
// is an upper bound.
func resolveClones(links *Links, index map[string][]*Node, rootOf map[*Node]int, totals *Totals) {
	groups := groupClones(links)
	type acc struct {
		count int
		sum   int64
		max   int64
	}
	accs := map[*Node]*acc{}
	for _, g := range groups {
		k := len(g.paths)
		var sum, max int64
		for _, p := range g.paths {
			s := g.shared[p]
			sum += s
			max = maxInt64(max, s)
		}
		totals.Total -= sum - max

		clear(accs)
		for _, p := range g.paths {
			s := g.shared[p]
			for anc, ok := p, true; ok; anc, ok = parentPath(anc) {
				for _, n := range index[anc] {
					a := accs[n]
					if a == nil {
						a = &acc{}
						accs[n] = a
					}
					a.count++
					a.sum += s
					a.max = maxInt64(a.max, s)
				}
			}
		}
		for n, a := range accs {
			if a.count < k {
				n.SharedClone += a.sum
			}
			if i, isRoot := rootOf[n]; isRoot {
				totals.Unique[i] -= a.sum - a.max
			}
		}
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// groupClones gathers the clone records per set. A set that ends up with one
// path shares nothing the scan can see and is dropped. Paths are
// de-duplicated because overlapping scan paths record the same path twice.
func groupClones(links *Links) []*cloneGroup {
	if links == nil {
		return nil
	}
	links.mu.Lock()
	defer links.mu.Unlock()

	byKey := map[cloneKey]*cloneGroup{}
	var groups []*cloneGroup
	for _, r := range links.clones {
		g := byKey[r.key]
		if g == nil {
			g = &cloneGroup{shared: map[string]int64{}}
			byKey[r.key] = g
			groups = append(groups, g)
		}
		if _, dup := g.shared[r.path]; !dup {
			g.paths = append(g.paths, r.path)
		}
		g.shared[r.path] = r.shared
	}
	kept := groups[:0]
	for _, g := range groups {
		if len(g.paths) > 1 {
			slices.Sort(g.paths)
			kept = append(kept, g)
		}
	}
	return kept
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

func countNodes(n *Node) int {
	total := 1
	for _, c := range n.Children {
		total += countNodes(c)
	}
	return total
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
