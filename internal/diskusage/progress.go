// @author Seok Kyun. Choi.
// @since 2026-11-03
package diskusage

import "sync/atomic"

// Progress counts what a running BuildTree has visited so far, for showing
// it while the scan runs. Its methods are safe for concurrent use, and a nil
// *Progress counts nothing.
type Progress struct {
	files atomic.Int64
	bytes atomic.Int64
	dir   atomic.Pointer[string]
}

// Files is the number of files (not directories) counted so far.
func (p *Progress) Files() int64 {
	if p == nil {
		return 0
	}
	return p.files.Load()
}

// Bytes is the disk usage of the files counted so far.
func (p *Progress) Bytes() int64 {
	if p == nil {
		return 0
	}
	return p.bytes.Load()
}

// Dir is the directory a scan worker entered most recently, or "".
func (p *Progress) Dir() string {
	if p == nil {
		return ""
	}
	if d := p.dir.Load(); d != nil {
		return *d
	}
	return ""
}

func (p *Progress) addFile(size int64) {
	if p == nil {
		return
	}
	p.files.Add(1)
	p.bytes.Add(size)
}

func (p *Progress) enter(dir string) {
	if p == nil {
		return
	}
	p.dir.Store(&dir)
}
