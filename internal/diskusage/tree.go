// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// Node is one directory (or file) in a size-ranked usage tree.
type Node struct {
	Name          string  `json:"name"`
	Path          string  `json:"path"`
	Size          int64   `json:"size"`
	IsDir         bool    `json:"isDir"`
	Children      []*Node `json:"children,omitempty"`
	TruncatedN    int     `json:"truncatedCount,omitempty"` // entries omitted at this level because TopN was exceeded
	TruncatedSize int64   `json:"truncatedSize,omitempty"`  // combined size of the omitted entries
}

// TreeOptions controls how a usage tree is built and displayed.
type TreeOptions struct {
	// MaxDepth caps how many levels below the root are materialized as tree
	// nodes (root's direct children are depth 1). Files deeper than this are
	// still counted into their nearest materialized ancestor's Size.
	MaxDepth int
	// Threshold is the minimum fraction (0-1) of the parent's size a child
	// must occupy to have its own children displayed.
	Threshold float64
	// TopN keeps only the N largest entries per level; the rest are folded
	// into TruncatedN/TruncatedSize. A value <= 0 disables the limit.
	TopN int
	// Concurrency caps how many of root's direct children are scanned in
	// parallel; a value <= 0 defaults to four times the CPU count.
	Concurrency int
	// Progress, when set, is updated as files are counted so a caller can
	// show how far the scan has got. It does not change the result.
	Progress *Progress
}

// DefaultTreeOptions returns the options used when a caller does not
// override them: expand down to 4 levels, following any child that holds
// at least 5% of its parent's size, showing up to 10 entries per level.
func DefaultTreeOptions() TreeOptions {
	return TreeOptions{MaxDepth: 4, Threshold: 0.05, TopN: 10}
}

// BuildTree scans root and returns a usage tree ranked by size. Every
// materialized node's Size is the exact total of everything beneath it —
// each file on disk is visited exactly once, regardless of MaxDepth, by
// walking root's direct children in parallel and accumulating each file's
// size into every ancestor node down to MaxDepth as the walk passes it.
func BuildTree(root string, opts TreeOptions) (*Node, error) {
	if opts.MaxDepth < 0 {
		opts.MaxDepth = 0
	}

	items, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = runtime.NumCPU() * 4
	}

	node := &Node{Name: root, Path: root, IsDir: true}
	mounts := mountPoints()
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range items {
		wg.Add(1)
		go func(item fs.DirEntry) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			child := scanEntry(root, item, opts.MaxDepth-1, mounts, opts.Progress)

			mu.Lock()
			node.Children = append(node.Children, child)
			node.Size += child.Size
			mu.Unlock()
		}(item)
	}

	wg.Wait()
	applyLimits(node, opts)
	return node, nil
}

// scanEntry builds the Node for one direct child of a scanned directory.
// Directories are fully walked (via buildSubtree) so their Size is exact
// regardless of childMaxDepth; childMaxDepth only limits how many further
// levels are materialized as tree nodes.
func scanEntry(parentPath string, item fs.DirEntry, childMaxDepth int, mounts map[string]bool, prog *Progress) *Node {
	path := filepath.Join(parentPath, item.Name())

	if item.Type()&fs.ModeSymlink != 0 {
		return &Node{Name: item.Name(), Path: path, IsDir: item.IsDir()}
	}
	if !item.IsDir() {
		size := int64(0)
		if info, err := item.Info(); err == nil {
			size = diskUsage(info)
		}
		prog.addFile(size)
		return &Node{Name: item.Name(), Path: path, Size: size}
	}

	// On a walk error buildSubtree still returns the sizes counted so far;
	// keep them rather than reporting the directory as 0B.
	node, _ := buildSubtree(path, item.Name(), childMaxDepth, mounts, prog)
	return node
}

// buildSubtree walks path exactly once and returns a Node tree rooted at
// path. Directory nodes are materialized down to maxDepth levels below
// path; files deeper than that still contribute their size to the nearest
// materialized ancestor, so every node's Size stays exact. mounts (from
// mountPoints) is used to stop at filesystem boundaries that a device-ID
// comparison alone cannot see — see mounts_darwin.go.
func buildSubtree(path, name string, maxDepth int, mounts map[string]bool, prog *Progress) (*Node, error) {
	root := &Node{Name: name, Path: path, IsDir: true}
	index := map[string]*Node{path: root}
	prog.enter(path)

	var rootDev uint64
	var haveRootDev bool
	if info, err := os.Lstat(path); err == nil {
		rootDev, haveRootDev = device(info)
	}

	err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			// Entries can vanish mid-walk (e.g. temp dirs under /tmp); skip
			// them instead of aborting, which would drop the whole subtree.
			if os.IsPermission(err) || os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if p == path {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		info, err := d.Info()
		if err != nil {
			if os.IsPermission(err) || os.IsNotExist(err) {
				return nil
			}
			return err
		}

		if d.IsDir() {
			if mounts[p] {
				return filepath.SkipDir // p is itself a separate mount (e.g. a macOS firmlink target)
			}
			if haveRootDev {
				if dev, ok := device(info); ok && dev != rootDev {
					return filepath.SkipDir // crossed onto a different volume
				}
			}
			prog.enter(p)
			if rel, relErr := filepath.Rel(path, p); relErr == nil {
				depth := strings.Count(rel, string(filepath.Separator)) + 1
				if depth <= maxDepth {
					if parent, ok := index[filepath.Dir(p)]; ok {
						child := &Node{Name: d.Name(), Path: p, IsDir: true}
						parent.Children = append(parent.Children, child)
						index[p] = child
					}
				}
			}
			return nil
		}

		size := diskUsage(info)
		prog.addFile(size)

		for anc := filepath.Dir(p); ; anc = filepath.Dir(anc) {
			if n, ok := index[anc]; ok {
				n.Size += size
			}
			if anc == path {
				break
			}
		}
		return nil
	})

	return root, err
}

// applyLimits sorts each level by size, folds entries past TopN into
// TruncatedN/TruncatedSize, and hides (but does not discard the size of)
// children that fall below Threshold relative to their parent.
func applyLimits(node *Node, opts TreeOptions) {
	sort.Slice(node.Children, func(i, j int) bool { return node.Children[i].Size > node.Children[j].Size })

	if opts.TopN > 0 && len(node.Children) > opts.TopN {
		for _, c := range node.Children[opts.TopN:] {
			node.TruncatedN++
			node.TruncatedSize += c.Size
		}
		node.Children = node.Children[:opts.TopN]
	}

	for _, c := range node.Children {
		if node.Size > 0 && float64(c.Size)/float64(node.Size) >= opts.Threshold {
			applyLimits(c, opts)
		} else {
			c.Children = nil
		}
	}
}
