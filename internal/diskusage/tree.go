// @author Seok Kyun. Choi.
// @since 2026-09-07
package diskusage

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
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
	// Shared is how many of Size's bytes belong to hard-linked files and to
	// APFS clones that the scan also found outside this node, so
	// Size-Shared approximates what deleting the node would free. It is
	// SharedHardlink plus SharedClone. Set by Resolve.
	Shared         int64 `json:"shared,omitempty"`
	SharedHardlink int64 `json:"sharedHardlink,omitempty"`
	SharedClone    int64 `json:"sharedClone,omitempty"`
	// PermissionDenied counts entries the walk could not read for lack of
	// permission. Only set on the root of a scanned path.
	PermissionDenied int `json:"permissionDenied,omitempty"`
	// VolumeUsed is the space the volume mounted at this node occupies.
	// Only set by MeasureHidden on a root that is a mount point.
	VolumeUsed int64 `json:"volumeUsed,omitempty"`
	// Hidden is the part of VolumeUsed the scan did not reach. It stays
	// zero when the scan adds up to more than the volume uses.
	Hidden       int64         `json:"hidden,omitempty"`
	HiddenCauses *HiddenCauses `json:"hiddenCauses,omitempty"`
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
	// Links, when set, records every hard-linked file the walk meets so
	// Resolve can work out shared sizes afterwards. Pass the same value to
	// every BuildTree of one run to see links that span scanned paths.
	Links *Links
	// Browse builds the tree for stepping through it folder by folder:
	// every directory gets a node whatever MaxDepth and Threshold say, and of
	// each directory's files only the TopN largest get one. The other files
	// are folded into that directory's TruncatedN/TruncatedSize, which then
	// count files only.
	Browse bool
}

// walkState is what one BuildTree run shares between its goroutines.
type walkState struct {
	mounts map[string]bool
	prog   *Progress
	links  *Links
	denied atomic.Int64
	// browse and topFiles carry TreeOptions.Browse and TopN into the walk.
	browse   bool
	topFiles int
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

	items, err := listDir(root)
	if err != nil {
		return nil, err
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = runtime.NumCPU() * 4
	}

	if opts.Browse {
		opts.MaxDepth = math.MaxInt32
	}

	node := &Node{Name: root, Path: root, IsDir: true}
	ws := &walkState{mounts: mountPoints(), prog: opts.Progress, links: opts.Links, browse: opts.Browse, topFiles: opts.TopN}
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	var mu sync.Mutex

	for _, item := range items {
		wg.Add(1)
		go func(item entryInfo) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			child := scanEntry(root, item, opts.MaxDepth-1, ws)

			mu.Lock()
			node.Children = append(node.Children, child)
			node.Size += child.Size
			mu.Unlock()
		}(item)
	}

	wg.Wait()
	node.PermissionDenied = int(ws.denied.Load())
	if opts.Browse {
		foldFiles(node, opts.TopN)
	} else {
		applyLimits(node, opts)
	}
	return node, nil
}

// scanEntry builds the Node for one direct child of a scanned directory.
// Directories are fully walked (via buildSubtree) so their Size is exact
// regardless of childMaxDepth; childMaxDepth only limits how many further
// levels are materialized as tree nodes.
func scanEntry(parentPath string, item entryInfo, childMaxDepth int, ws *walkState) *Node {
	path := filepath.Join(parentPath, item.name)

	if item.isSymlink() {
		return &Node{Name: item.name, Path: path}
	}
	if !item.isDir() {
		size := int64(0)
		if item.err == nil {
			size = item.size
			var recs scanRecs
			recordFile(&recs, &item, path, ws)
			ws.links.add(recs)
		} else if os.IsPermission(item.err) {
			ws.denied.Add(1)
		}
		ws.prog.addFile(size)
		return &Node{Name: item.name, Path: path, Size: size}
	}

	// On a walk error buildSubtree still returns the sizes counted so far;
	// keep them rather than reporting the directory as 0B.
	node, _ := buildSubtree(path, item.name, childMaxDepth, ws)
	return node
}

// recordFile notes a file that can share blocks with another path: a hard
// link by its inode, otherwise a clone by its clone id. Nothing is recorded
// when links is not collecting.
func recordFile(recs *scanRecs, e *entryInfo, path string, ws *walkState) {
	if ws.links == nil {
		return
	}
	if id, ok := e.hardLinkID(); ok {
		recs.links = append(recs.links, linkRec{id: id, size: e.size, path: path})
		return
	}
	if key, shared, ok := e.cloneShared(); ok {
		recs.clones = append(recs.clones, cloneRec{key: key, shared: shared, path: path})
	}
}

// buildSubtree walks path exactly once and returns a Node tree rooted at
// path. Directory nodes are materialized down to maxDepth levels below
// path; files deeper than that still contribute their size to the nearest
// materialized ancestor, so every node's Size stays exact. ws.mounts (from
// mountPoints) is used to stop at filesystem boundaries that a device-ID
// comparison alone cannot see — see mounts_darwin.go.
func buildSubtree(path, name string, maxDepth int, ws *walkState) (*Node, error) {
	root := &Node{Name: name, Path: path, IsDir: true}
	ws.prog.enter(path)

	// Shared files are collected here and handed over once, so the shared
	// recorder's lock is taken per subtree rather than per file.
	var recs scanRecs
	defer func() { ws.links.add(recs) }()

	var rootDev uint64
	var haveRootDev bool
	if info, err := os.Lstat(path); err == nil {
		rootDev, haveRootDev = device(info)
	}

	w := subtreeWalk{maxDepth: maxDepth, ws: ws, recs: &recs, rootDev: rootDev, haveRootDev: haveRootDev}
	size, err := w.dir(path, root, 0)
	root.Size = size
	return root, err
}

// subtreeWalk is the state of one buildSubtree walk.
type subtreeWalk struct {
	maxDepth    int
	ws          *walkState
	recs        *scanRecs
	rootDev     uint64
	haveRootDev bool
}

// dir walks dir and returns the disk usage of everything under it. A
// directory within maxDepth gets its own node, whose Size is that usage;
// deeper ones only add to their ancestors' totals. On an error the usage
// counted so far is still returned.
func (w *subtreeWalk) dir(dir string, parent *Node, depth int) (int64, error) {
	items, err := listDir(dir)
	if err != nil {
		// Entries can vanish mid-walk (e.g. temp dirs under /tmp); skip
		// them instead of aborting, which would drop the whole subtree.
		if os.IsPermission(err) {
			w.ws.denied.Add(1)
			return 0, nil
		}
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	mounts, prog := w.ws.mounts, w.ws.prog
	var total int64
	// In a browse walk the files of a directory that has a node are noted
	// and turned into nodes once the directory is done.
	var files []browseFile
	keepFiles := w.ws.browse && parent != nil
	if keepFiles {
		defer func() { w.addFiles(parent, files) }()
	}
	for i := range items {
		it := &items[i]
		p := dir + string(os.PathSeparator) + it.name
		if dir == string(os.PathSeparator) {
			p = dir + it.name
		}

		if it.isSymlink() {
			continue
		}
		if it.err != nil {
			if os.IsPermission(it.err) {
				w.ws.denied.Add(1)
				continue
			}
			if os.IsNotExist(it.err) {
				continue
			}
			return total, it.err
		}

		if it.isDir() {
			if mounts[p] {
				continue // p is itself a separate mount (e.g. a macOS firmlink target)
			}
			if w.haveRootDev && it.dev != w.rootDev {
				continue // crossed onto a different volume
			}
			prog.enter(p)
			var child *Node
			if depth+1 <= w.maxDepth && parent != nil {
				child = &Node{Name: it.name, Path: p, IsDir: true}
				parent.Children = append(parent.Children, child)
			}
			// Below the materialized levels no node is kept, so parent is nil
			// and the recursion only returns totals.
			size, err := w.dir(p, child, depth+1)
			if child != nil {
				child.Size = size
			}
			total += size
			if err != nil {
				return total, err
			}
			continue
		}

		prog.addFile(it.size)
		recordFile(w.recs, it, p, w.ws)
		total += it.size
		if keepFiles {
			files = append(files, browseFile{path: p, name: len(it.name), size: it.size})
		}
	}
	return total, nil
}

// browseFile is a file met in a browse directory: its full path, how many
// of the path's last bytes are its name, and its disk usage.
type browseFile struct {
	path string
	name int
	size int64
}

func (f browseFile) base() string { return f.path[len(f.path)-f.name:] }

// addFiles finishes a browse directory: of its files the topFiles largest
// become nodes under node, the rest are folded into
// TruncatedN/TruncatedSize, and the children are put in display order.
func (w *subtreeWalk) addFiles(node *Node, files []browseFile) {
	sort.Slice(files, func(a, b int) bool {
		if files[a].size != files[b].size {
			return files[a].size > files[b].size
		}
		return files[a].base() < files[b].base()
	})
	keep := len(files)
	if n := w.ws.topFiles; n > 0 && keep > n {
		keep = n
	}
	for _, f := range files[:keep] {
		// Name shares Path's bytes, so a file node costs no string of its own.
		node.Children = append(node.Children, &Node{Name: f.base(), Path: f.path, Size: f.size})
	}
	for _, f := range files[keep:] {
		node.TruncatedN++
		node.TruncatedSize += f.size
	}
	sortChildren(node)
}

// foldFiles applies the browse file limit to node's own children: every
// directory stays, the topN largest files stay, and the other files are
// folded into TruncatedN/TruncatedSize. A topN <= 0 keeps every file.
func foldFiles(node *Node, topN int) {
	sortChildren(node)
	if topN <= 0 {
		return
	}
	kept, files := node.Children[:0], 0
	for _, c := range node.Children {
		if !c.IsDir {
			if files++; files > topN {
				node.TruncatedN++
				node.TruncatedSize += c.Size
				continue
			}
		}
		kept = append(kept, c)
	}
	clear(node.Children[len(kept):])
	node.Children = kept
}

// sortChildren orders node's children by size, largest first. Ties break on
// the name so that the parallel walk's arrival order never decides which
// entries are shown or folded away.
func sortChildren(node *Node) {
	sort.Slice(node.Children, func(i, j int) bool {
		a, b := node.Children[i], node.Children[j]
		if a.Size != b.Size {
			return a.Size > b.Size
		}
		return a.Name < b.Name
	})
}

// applyLimits sorts each level by size (then name), folds entries past TopN into
// TruncatedN/TruncatedSize, and hides (but does not discard the size of)
// children that fall below Threshold relative to their parent.
func applyLimits(node *Node, opts TreeOptions) {
	sortChildren(node)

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
