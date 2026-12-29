// @author Seok Kyun. Choi.
// @since 2026-12-29
package cleanup

import "errors"

// errTrashUnsupported is why a Windows stale item is never moved: the Recycle
// Bin move is not written yet, and a stale item is never deleted for good.
var errTrashUnsupported = errors.New("Windows 휴지통 이동은 아직 지원하지 않음")

// unsupportedTrasher refuses every move, so a stale item stays where it is.
type unsupportedTrasher struct{}

// Trash implements Trasher.
func (unsupportedTrasher) Trash(string) error { return errTrashUnsupported }

func defaultTrasher(Env) Trasher { return unsupportedTrasher{} }
