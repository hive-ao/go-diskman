// @author Seok Kyun. Choi.
// @since 2026-12-03

package cleanup

import (
	"errors"
	"fmt"
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// fileManagerTrasher moves items to the trash with NSFileManager, called
// through purego (no cgo). macOS picks the trash of the item's own volume
// and records where it came from, so Finder's "Put Back" works.
type fileManagerTrasher struct{}

func defaultTrasher(Env) Trasher { return fileManagerTrasher{} }

var (
	foundationOnce sync.Once
	foundationErr  error
)

// Trash implements Trasher.
func (fileManagerTrasher) Trash(path string) error {
	foundationOnce.Do(func() {
		_, foundationErr = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	})
	if foundationErr != nil {
		return fmt.Errorf("Foundation을 열 수 없음: %w", foundationErr)
	}

	// An autorelease pool belongs to one thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))

	nsPath := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), path)
	if nsPath == 0 {
		return errors.New("경로를 NSString으로 바꿀 수 없음")
	}
	fileURL := objc.ID(objc.GetClass("NSURL")).Send(objc.RegisterName("fileURLWithPath:"), nsPath)
	manager := objc.ID(objc.GetClass("NSFileManager")).Send(objc.RegisterName("defaultManager"))
	if fileURL == 0 || manager == 0 {
		return errors.New("NSFileManager를 쓸 수 없음")
	}

	var nsErr objc.ID
	if objc.Send[bool](manager, objc.RegisterName("trashItemAtURL:resultingItemURL:error:"), fileURL, uintptr(0), &nsErr) {
		return nil
	}
	if nsErr != 0 {
		if desc := nsErr.Send(objc.RegisterName("localizedDescription")); desc != 0 {
			return errors.New(objc.Send[string](desc, objc.RegisterName("UTF8String")))
		}
	}
	return errors.New("알 수 없는 오류")
}
