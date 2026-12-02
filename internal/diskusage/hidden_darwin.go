// @author Seok Kyun. Choi.
// @since 2026-12-02
package diskusage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

// dataVolume is where macOS mounts the Data half of the boot volume group.
const dataVolume = "/System/Volumes/Data"

// volumeUsed returns the bytes the volume mounted at mount occupies.
//
// statfs cannot answer this on APFS: its block counts describe the whole
// container, so every volume in it reports the same "used" (the sum of all
// of them). getattrlist's ATTR_VOL_SPACEUSED is the per-volume figure `df`
// and `diskutil` show.
//
// "/" is the sealed System volume, but a scan of it also walks /Users,
// /Library and the other firmlinks into the Data volume, so for "/" the two
// volumes are added together.
func volumeUsed(mount string) (int64, bool) {
	used, ok := volumeSpaceUsed(mount)
	if !ok {
		v, err := Volume(mount)
		return v.Used, err == nil
	}
	if mount == "/" && mountPoints()[dataVolume] {
		if data, ok := volumeSpaceUsed(dataVolume); ok {
			used += data
		}
	}
	return used, true
}

// mountOf returns the mount point statfs reported for path.
func mountOf(_ string, stat *unix.Statfs_t) string {
	return unix.ByteSliceToString(stat.Mntonname[:])
}

// volumeOwnUsed is the volume's own usage as `diskutil apfs list` shows it
// ("Capacity Consumed"), with no System+Data summing.
func volumeOwnUsed(mount string) (int64, bool) {
	return volumeSpaceUsed(mount)
}

// hiddenCauses reports the macOS-specific holders of unseen space.
func hiddenCauses(mount string) HiddenCauses {
	// Snapshots and purgeable files of the boot volume group live on Data.
	if mount == "/" && mountPoints()[dataVolume] {
		mount = dataVolume
	}
	return HiddenCauses{
		LocalSnapshots: localSnapshots(mount),
		Purgeable:      purgeable(mount),
	}
}

var (
	libOnce        sync.Once
	getattrlist    func(path *byte, list *unix.Attrlist, buf unsafe.Pointer, size uintptr, options uint64) int32
	cfURLCreate    func(alloc uintptr, path *byte, n int, isDir bool) uintptr
	cfURLCopyValue func(url, key uintptr, value *uintptr, cfErr uintptr) bool
	cfNumberGet    func(number uintptr, numberType int, out *int64) bool
	cfRelease      func(ref uintptr)
	cfKeyAvailable uintptr
	cfKeyImportant uintptr
)

// loadLibs binds the system calls used here through purego (no cgo). A
// function left nil means its library or symbol was not found.
func loadLibs() {
	libOnce.Do(func() {
		if lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL); err == nil {
			if sym, err := purego.Dlsym(lib, "getattrlist"); err == nil {
				purego.RegisterFunc(&getattrlist, sym)
			}
		}

		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		syms := map[string]uintptr{}
		for _, name := range []string{
			"CFURLCreateFromFileSystemRepresentation", "CFURLCopyResourcePropertyForKey", "CFNumberGetValue", "CFRelease",
			"kCFURLVolumeAvailableCapacityKey", "kCFURLVolumeAvailableCapacityForImportantUsageKey",
		} {
			sym, err := purego.Dlsym(cf, name)
			if err != nil {
				return
			}
			syms[name] = sym
		}
		// The two keys are exported CFStringRef variables: the symbol is the
		// variable's address, the key is what it holds.
		cfKeyAvailable = derefSymbol(syms["kCFURLVolumeAvailableCapacityKey"])
		cfKeyImportant = derefSymbol(syms["kCFURLVolumeAvailableCapacityForImportantUsageKey"])
		purego.RegisterFunc(&cfNumberGet, syms["CFNumberGetValue"])
		purego.RegisterFunc(&cfRelease, syms["CFRelease"])
		purego.RegisterFunc(&cfURLCopyValue, syms["CFURLCopyResourcePropertyForKey"])
		purego.RegisterFunc(&cfURLCreate, syms["CFURLCreateFromFileSystemRepresentation"])
	})
}

// derefSymbol reads the pointer-sized value stored at a dlsym address. The
// address is outside the Go heap, so it is reinterpreted in place rather
// than converted from uintptr (which vet rejects).
func derefSymbol(addr uintptr) uintptr {
	return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&addr)))
}

// volumeSpaceUsed asks getattrlist for ATTR_VOL_SPACEUSED.
func volumeSpaceUsed(mount string) (int64, bool) {
	loadLibs()
	if getattrlist == nil {
		return 0, false
	}
	path, err := unix.BytePtrFromString(mount)
	if err != nil {
		return 0, false
	}
	list := unix.Attrlist{
		Bitmapcount: unix.ATTR_BIT_MAP_COUNT,
		Volattr:     unix.ATTR_VOL_INFO | unix.ATTR_VOL_SPACEUSED,
	}
	// The reply is a uint32 length followed, unpadded, by the off_t value.
	var buf [12]byte
	if getattrlist(path, &list, unsafe.Pointer(&buf[0]), uintptr(len(buf)), 0) != 0 {
		return 0, false
	}
	if binary.LittleEndian.Uint32(buf[:4]) < uint32(len(buf)) {
		return 0, false
	}
	return int64(binary.LittleEndian.Uint64(buf[4:])), true
}

// purgeable returns the space macOS will free by itself when something
// important needs it: the capacity "available for important usage" minus
// what is free right now. Zero when the system does not report it.
func purgeable(mount string) int64 {
	loadLibs()
	if cfURLCreate == nil {
		return 0
	}
	path := []byte(mount)
	url := cfURLCreate(0, &path[0], len(path), true)
	if url == 0 {
		return 0
	}
	defer cfRelease(url)

	available, ok1 := cfVolumeNumber(url, cfKeyAvailable)
	important, ok2 := cfVolumeNumber(url, cfKeyImportant)
	if !ok1 || !ok2 || important <= available {
		return 0
	}
	return important - available
}

func cfVolumeNumber(url, key uintptr) (int64, bool) {
	const cfNumberSInt64Type = 4
	var value uintptr
	if !cfURLCopyValue(url, key, &value, 0) || value == 0 {
		return 0, false
	}
	defer cfRelease(value)
	var n int64
	if !cfNumberGet(value, cfNumberSInt64Type, &n) {
		return 0, false
	}
	return n, true
}

// localSnapshots counts the volume's local snapshots as listed by
// `tmutil listlocalsnapshots`. Zero when tmutil is missing, fails or does
// not answer in time.
func localSnapshots(mount string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/tmutil", "listlocalsnapshots", mount).Output()
	if err != nil {
		return 0
	}
	return countSnapshotLines(out)
}

// countSnapshotLines counts the snapshot names in tmutil's output, which is
// a "Snapshots for disk …:" heading followed by one name per line.
func countSnapshotLines(out []byte) int {
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasSuffix(line, ":") {
			continue
		}
		n++
	}
	return n
}
