// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"sync"
	"unsafe"

	"golang.org/x/sys/unix"
)

// getattrlistbulk(2) is not wrapped by x/sys/unix; this is its syscall number.
const sysGetattrlistbulk = 461

const (
	fsoptNoFollow    = 0x1
	fsoptCmnExtended = 0x20

	attrCmnName          = 0x1
	attrCmnDevID         = 0x2
	attrCmnObjType       = 0x8
	attrCmnFileID        = 0x02000000
	attrCmnReturnedAttrs = 0x80000000
	attrFileLinkCount    = 0x1
	attrFileAllocSize    = 0x4

	// Extended common attributes, requested through the fork bitmap with
	// FSOPT_ATTR_CMN_EXTENDED.
	attrCmnextPrivateSize = 0x8
	attrCmnextCloneID     = 0x100

	vtReg  = 1
	vtDir  = 2
	vtLink = 5
)

// bulkBufSize holds a few thousand entries per call; directories bigger than
// that take several calls.
const bulkBufSize = 128 << 10

var bulkBufs = sync.Pool{New: func() any { b := make([]byte, bulkBufSize); return &b }}

// listDir lists dir with one getattrlistbulk call per buffer-full instead of
// readdir plus an lstat per entry, and reads the clone attributes in the
// same pass. A filesystem that refuses the call is listed the old way.
func listDir(dir string) ([]entryInfo, error) {
	fd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: dir, Err: err}
	}
	defer unix.Close(fd)

	list := unix.Attrlist{
		Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
		Commonattr:  attrCmnReturnedAttrs | attrCmnName | attrCmnDevID | attrCmnObjType | attrCmnFileID,
		Fileattr:    attrFileLinkCount | attrFileAllocSize,
		Forkattr:    attrCmnextPrivateSize | attrCmnextCloneID,
	}
	bufp := bulkBufs.Get().(*[]byte)
	defer bulkBufs.Put(bufp)
	buf := *bufp

	var out []entryInfo
	for {
		n, _, errno := unix.Syscall6(sysGetattrlistbulk, uintptr(fd), uintptr(unsafe.Pointer(&list)),
			uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), fsoptNoFollow|fsoptCmnExtended, 0)
		if errno != 0 {
			if errno == unix.EINTR {
				continue
			}
			if len(out) == 0 && (errno == unix.ENOTSUP || errno == unix.EINVAL || errno == unix.ENOSYS) {
				return listDirStat(dir)
			}
			return nil, &fs.PathError{Op: "getattrlistbulk", Path: dir, Err: errno}
		}
		if int(n) == 0 {
			return out, nil
		}
		var perr error
		if out, perr = parseBulk(buf, int(n), out); perr != nil {
			return listDirStat(dir)
		}
	}
}

var errBulkShort = errors.New("getattrlistbulk: truncated entry")

// parseBulk decodes count packed entries from buf. Each entry is a length, the
// returned-attributes set, then only the attributes that set names, in the
// order of their bits, with no padding.
func parseBulk(buf []byte, count int, out []entryInfo) ([]entryInfo, error) {
	off := 0
	for i := 0; i < count; i++ {
		if off+24 > len(buf) {
			return out, errBulkShort
		}
		length := int(binary.LittleEndian.Uint32(buf[off:]))
		if length < 24 || off+length > len(buf) {
			return out, errBulkShort
		}
		ent := buf[off : off+length]
		off += length

		var set [5]uint32
		for k := range set {
			set[k] = binary.LittleEndian.Uint32(ent[4+4*k:])
		}
		p := 24
		need := func(n int) bool { return p+n <= len(ent) }

		var e entryInfo
		var objType uint32
		if set[0]&attrCmnName != 0 {
			if !need(8) {
				return out, errBulkShort
			}
			ref := p
			dataOff := int(int32(binary.LittleEndian.Uint32(ent[p:])))
			nameLen := int(binary.LittleEndian.Uint32(ent[p+4:]))
			p += 8
			if nameLen < 1 || ref+dataOff < 0 || ref+dataOff+nameLen > len(ent) {
				return out, errBulkShort
			}
			e.name = string(ent[ref+dataOff : ref+dataOff+nameLen-1])
		}
		if set[0]&attrCmnDevID != 0 {
			if !need(4) {
				return out, errBulkShort
			}
			e.dev = uint64(binary.LittleEndian.Uint32(ent[p:]))
			p += 4
		}
		if set[0]&attrCmnObjType != 0 {
			if !need(4) {
				return out, errBulkShort
			}
			objType = binary.LittleEndian.Uint32(ent[p:])
			p += 4
		}
		if set[0]&attrCmnFileID != 0 {
			if !need(8) {
				return out, errBulkShort
			}
			e.ino = binary.LittleEndian.Uint64(ent[p:])
			p += 8
		}
		if set[3]&attrFileLinkCount != 0 {
			if !need(4) {
				return out, errBulkShort
			}
			e.multi = binary.LittleEndian.Uint32(ent[p:]) > 1
			p += 4
		}
		if set[3]&attrFileAllocSize != 0 {
			if !need(8) {
				return out, errBulkShort
			}
			e.size = int64(binary.LittleEndian.Uint64(ent[p:]))
			p += 8
		}
		if set[4]&attrCmnextPrivateSize != 0 {
			if !need(8) {
				return out, errBulkShort
			}
			e.clone.private = int64(binary.LittleEndian.Uint64(ent[p:]))
			e.clone.ok = true
			p += 8
		}
		if set[4]&attrCmnextCloneID != 0 {
			if !need(8) {
				return out, errBulkShort
			}
			e.clone.id = binary.LittleEndian.Uint64(ent[p:])
			p += 8
		}

		switch objType {
		case vtReg:
		case vtDir:
			e.mode = fs.ModeDir
		case vtLink:
			e.mode = fs.ModeSymlink
		default:
			e.mode = fs.ModeIrregular
		}
		if e.mode != 0 {
			e.multi = false
			e.clone = cloneAttr{}
		}
		out = append(out, e)
	}
	return out, nil
}
