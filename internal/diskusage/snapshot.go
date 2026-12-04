// @author Seok Kyun. Choi.
// @since 2026-12-04
package diskusage

import (
	"bufio"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// SnapshotVersion is the format of a saved browse scan. Raise it whenever the
// header, the saved node or the shape of a browse tree changes: a snapshot of
// another version is never read, the paths are scanned again instead.
const SnapshotVersion = 1

const snapshotMagic = "diskman-browse"

// Snapshot is a browse scan (TreeOptions.Browse) kept on disk so that the
// next `diskman -i` of the same paths can show it without scanning.
type Snapshot struct {
	// ScannedAt is when every path was last scanned together.
	ScannedAt time.Time
	// Rescans maps a folder scanned again on its own since then to when.
	Rescans map[string]time.Time
	// SharedPartial is set once a folder was scanned again on its own: shared
	// sizes are then exact only within that folder.
	SharedPartial bool
	// Roots are the scanned paths, absolute and clean, in the order given.
	Roots []string
	// TopN is the --top value the trees were built with.
	TopN int
	// Total is the disk usage of all roots together, each file counted once.
	Total int64
	// Trees holds one browse tree per root, in the order of Roots.
	Trees []*Node
}

// snapshotHeader is the first gob value of a snapshot file. It is read on its
// own so that a file of another version or for other paths costs nothing more.
type snapshotHeader struct {
	Magic         string
	Version       int
	ScannedAt     time.Time
	Rescans       map[string]time.Time
	SharedPartial bool
	Roots         []string
	TopN          int
	Total         int64
}

// snapshotNode is a Node as saved: everything but Path, which is put back
// from the names when the file is read. Its field names must stay those of
// Node — the file is decoded straight into Nodes.
type snapshotNode struct {
	Name             string
	Size             int64
	IsDir            bool
	Children         []snapshotNode
	TruncatedN       int
	TruncatedSize    int64
	Shared           int64
	SharedHardlink   int64
	SharedClone      int64
	PermissionDenied int
	VolumeUsed       int64
	Hidden           int64
	HiddenCauses     *HiddenCauses
}

// SnapshotName returns the file name of the snapshot for a set of scanned
// paths. roots must be absolute and clean; their order is part of the key, as
// is topN, the only option that changes what a browse tree holds.
func SnapshotName(roots []string, topN int) string {
	key := strconv.Itoa(SnapshotVersion) + "\n" + strconv.Itoa(topN) + "\n" + strings.Join(roots, "\n")
	sum := sha256.Sum256([]byte(key))
	return "browse-" + hex.EncodeToString(sum[:])[:16] + ".gob"
}

// SaveSnapshot writes s to file, creating its folder when needed. The file is
// written under a temporary name and renamed, so an interrupted save never
// leaves a broken snapshot behind.
func SaveSnapshot(file string, s *Snapshot) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "browse-*.tmp")
	if err != nil {
		return err
	}
	if err := writeSnapshot(tmp, s); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), file); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

func writeSnapshot(f *os.File, s *Snapshot) error {
	w := bufio.NewWriterSize(f, 1<<20)
	enc := gob.NewEncoder(w)
	head := snapshotHeader{
		Magic: snapshotMagic, Version: SnapshotVersion,
		ScannedAt: s.ScannedAt, Rescans: s.Rescans, SharedPartial: s.SharedPartial,
		Roots: s.Roots, TopN: s.TopN, Total: s.Total,
	}
	if err := enc.Encode(head); err != nil {
		return err
	}
	trees := make([]snapshotNode, len(s.Trees))
	for i, t := range s.Trees {
		trees[i] = toSnapshotNode(t)
	}
	if err := enc.Encode(trees); err != nil {
		return err
	}
	return w.Flush()
}

func toSnapshotNode(n *Node) snapshotNode {
	s := snapshotNode{
		Name: n.Name, Size: n.Size, IsDir: n.IsDir,
		TruncatedN: n.TruncatedN, TruncatedSize: n.TruncatedSize,
		Shared: n.Shared, SharedHardlink: n.SharedHardlink, SharedClone: n.SharedClone,
		PermissionDenied: n.PermissionDenied, VolumeUsed: n.VolumeUsed,
		Hidden: n.Hidden, HiddenCauses: n.HiddenCauses,
	}
	if len(n.Children) > 0 {
		s.Children = make([]snapshotNode, len(n.Children))
		for i, c := range n.Children {
			s.Children[i] = toSnapshotNode(c)
		}
	}
	return s
}

// LoadSnapshot reads the snapshot in file when it was saved by this format
// version for exactly roots and topN. Any other outcome — no file, a broken
// one, another version, other paths — is an error, and the caller scans anew.
func LoadSnapshot(file string, roots []string, topN int) (*Snapshot, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	dec := gob.NewDecoder(bufio.NewReaderSize(f, 1<<20))
	var head snapshotHeader
	if err := dec.Decode(&head); err != nil {
		return nil, fmt.Errorf("snapshot header: %w", err)
	}
	switch {
	case head.Magic != snapshotMagic:
		return nil, errors.New("not a diskman browse snapshot")
	case head.Version != SnapshotVersion:
		return nil, fmt.Errorf("snapshot version %d, want %d", head.Version, SnapshotVersion)
	case head.TopN != topN || !slices.Equal(head.Roots, roots):
		return nil, errors.New("snapshot was saved for other paths or another --top")
	}

	var trees []*Node
	if err := dec.Decode(&trees); err != nil {
		return nil, fmt.Errorf("snapshot tree: %w", err)
	}
	if len(trees) != len(roots) {
		return nil, fmt.Errorf("snapshot holds %d trees for %d paths", len(trees), len(roots))
	}
	for i, t := range trees {
		if t == nil || t.Name != roots[i] {
			return nil, errors.New("snapshot tree does not match its path")
		}
		t.Path = t.Name
		restorePaths(t)
	}
	return &Snapshot{
		ScannedAt: head.ScannedAt, Rescans: head.Rescans, SharedPartial: head.SharedPartial,
		Roots: head.Roots, TopN: head.TopN, Total: head.Total, Trees: trees,
	}, nil
}

// restorePaths rebuilds Path below n the way the walk made it: the parent's
// path joined with the name.
func restorePaths(n *Node) {
	for _, c := range n.Children {
		c.Path = filepath.Join(n.Path, c.Name)
		// Share the path's bytes, as the walk does, and let the decoded name go.
		c.Name = c.Path[len(c.Path)-len(c.Name):]
		restorePaths(c)
	}
}
