// @author Seok Kyun. Choi.
// @since 2026-12-03
package cleanup

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// OutcomeTrashed is the Result outcome of an item moved to the trash. Its
// size is in Result.Trashed; nothing is freed until the trash is emptied.
const OutcomeTrashed = "trashed"

// ErrTrashOtherDevice is returned by a Trasher that cannot take an item
// because it lies on another device than the trash. The item is skipped.
var ErrTrashOtherDevice = errors.New("휴지통으로 옮길 수 없음(다른 장치)")

// Trasher moves one file or folder to the user's trash, from where it can be
// put back.
type Trasher interface {
	Trash(path string) error
}

// TrashStale moves one stale item to the trash. It never deletes: when a
// check or the move fails the item stays where it is and the reason is
// reported.
//
// Right before the move the item must still pass every guard: it lies
// strictly below one of opts.Roots (the registered paths — $HOME alone is
// not enough), it is not a path that may not be registered, a forbidden root,
// a symlink or a mount point, neither exclude list matches it, no rule item
// covers it, and its subtree is exactly as old as when it was listed
// (item.Newest) and still older than opts.OlderThan. An item that holds
// excluded or rule-covered entries, or a mounted filesystem, is refused too:
// the move would take them along.
//
// opts and covered must be the ones the item was collected with.
func TrashStale(item Item, opts StaleOptions, covered []Item, env Env) Result {
	res := Result{ID: StaleID, Paths: item.Paths}
	if item.Rule == nil || item.Rule.Group != GroupStale || item.Rule.Action != ActionTrash || len(item.Paths) != 1 {
		res.Outcome, res.Reason = "skipped", "오래되고 큰 항목이 아님"
		return res
	}
	path := item.Paths[0]
	size, err := checkStale(path, item.Newest, opts, covered, env)
	if err != nil {
		res.Outcome, res.Reason = "skipped", fmt.Sprintf("%s: %v", path, err)
		return res
	}
	trasher := env.Trasher
	if trasher == nil {
		trasher = defaultTrasher(env)
	}
	switch err := trasher.Trash(path); {
	case errors.Is(err, ErrTrashOtherDevice):
		res.Outcome, res.Reason = "skipped", fmt.Sprintf("%s: %v", path, err)
	case err != nil:
		res.Outcome, res.Reason = "error", fmt.Sprintf("%s: 휴지통으로 옮기지 못함 (%v)", path, err)
	default:
		res.Outcome, res.Trashed = OutcomeTrashed, size
	}
	return res
}

// checkStale is the guard a stale item passes right before it is moved to
// the trash. It returns the item's current disk usage.
func checkStale(path string, newest time.Time, opts StaleOptions, covered []Item, env Env) (int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return 0, errors.New("심볼릭 링크는 대상이 아님")
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return 0, errors.New("파일·폴더가 아님")
	}

	real := realPath(path)
	registered := false
	for _, root := range opts.Roots {
		if within(real, realPath(root)) {
			registered = true
			break
		}
	}
	if !registered {
		return 0, fmt.Errorf("등록 경로 밖: %s", real)
	}
	if why := staleForbidden(real, env, runtime.GOOS); why != "" {
		return 0, fmt.Errorf("등록할 수 없는 경로 (%s)", why)
	}
	home := realPath(env.Home)
	if real == realPath(env.TmpDir) {
		return 0, errors.New("금지 경로")
	}
	for _, rel := range forbiddenRel {
		if real == filepath.Join(home, rel) {
			return 0, errors.New("금지 경로")
		}
	}
	dev, haveDev := statDev(info)
	if parent := deviceOf(filepath.Dir(real)); diskusage.InMountTable(real) || (haveDev && parent != 0 && dev != parent) {
		return 0, errors.New("마운트 지점은 대상이 아님")
	}

	w, cov := newStaleWalk(opts, covered, env)
	if w.skip(path) || w.skip(real) {
		return 0, errors.New("제외 설정이나 규칙 항목에 해당")
	}
	if insideAny([]string{filepath.Clean(path), real}, cov) {
		return 0, errors.New("규칙 항목 안에 있음")
	}

	// The same walk that listed it, so both see the same newest mtime.
	w.dev, w.haveDev = dev, haveDev
	var agg staleAgg
	if info.IsDir() {
		agg, _ = w.dir(path)
	} else {
		agg.size = diskusage.FileDiskUsage(info)
	}
	if info.ModTime().After(agg.newest) {
		agg.newest = info.ModTime()
	}
	switch {
	case w.timedOut:
		return 0, errors.New("시간 제한에 걸려 다시 확인하지 못함")
	case agg.opaque:
		return 0, errors.New("읽을 수 없는 폴더가 있어 다시 확인하지 못함")
	case agg.skipped > 0:
		return 0, errors.New(StaleHoldsExcluded)
	case agg.mounts > 0:
		return 0, errors.New("안에 마운트된 볼륨이 있어 옮기지 않음")
	case !agg.newest.Equal(newest) || !agg.newest.Before(w.cutoff):
		return 0, errors.New("목록을 만든 뒤 변경됨")
	}
	return agg.size, nil
}

// BrowseID is the Result ID of a path picked in `diskman -i` and moved to
// the trash. No rule backs it.
const BrowseID = "browse"

// BrowseBlocked returns why path may not be picked for the trash in
// `diskman -i`, or "" when it may. It is the part of the guard that needs no
// walk, cheap enough to mark rows with; TrashBrowse checks again, and more,
// right before the move.
//
// A path may be picked when it is a regular file or folder (not a symlink),
// passes checkPath (below Home or TmpDir, not a forbidden root or a mount
// point), is not a path that cannot be registered as a stale path (Home
// itself, ~/Library and the like, system folders, volume roots), and neither
// exclude list matches it. exclude is the stale.exclude list; nil excludes
// nothing. Env.Exclude (clean.exclude) is honored as well.
func BrowseBlocked(path string, exclude *Excluder, env Env) string {
	info, err := os.Lstat(path)
	if err != nil {
		return "읽을 수 없음"
	}
	if why := browseBlocked(path, info, exclude, env); why != nil {
		return why.Error()
	}
	return ""
}

func browseBlocked(path string, info fs.FileInfo, exclude *Excluder, env Env) error {
	if info.Mode()&fs.ModeSymlink != 0 {
		return errors.New("심볼릭 링크는 대상이 아님")
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return errors.New("파일·폴더가 아님")
	}
	if err := checkPath(path, env); err != nil {
		return err
	}
	real := realPath(path)
	if why := staleForbidden(real, env, runtime.GOOS); why != "" {
		return fmt.Errorf("담을 수 없는 경로 (%s)", why)
	}
	for _, p := range []string{filepath.Clean(path), real} {
		if env.Exclude.Match(p) || exclude.Match(p) {
			return errors.New("제외 설정에 해당")
		}
	}
	return nil
}

// TrashBrowse moves one path picked in `diskman -i` to the trash. It never
// deletes: when a check or the move fails the path stays where it is and the
// reason is reported.
//
// Right before the move the path must pass BrowseBlocked again, and its
// subtree is walked once more: a folder that holds an excluded entry, a
// mounted filesystem or a folder that cannot be read is refused, since the
// move would take those along unseen. exclude is the stale.exclude list.
func TrashBrowse(path string, exclude *Excluder, env Env) Result {
	res := Result{ID: BrowseID, Paths: []string{path}}
	size, err := checkBrowse(path, exclude, env)
	if err != nil {
		res.Outcome, res.Reason = "skipped", fmt.Sprintf("%s: %v", path, err)
		return res
	}
	trasher := env.Trasher
	if trasher == nil {
		trasher = defaultTrasher(env)
	}
	switch err := trasher.Trash(path); {
	case errors.Is(err, ErrTrashOtherDevice):
		res.Outcome, res.Reason = "skipped", fmt.Sprintf("%s: %v", path, err)
	case err != nil:
		res.Outcome, res.Reason = "error", fmt.Sprintf("%s: 휴지통으로 옮기지 못함 (%v)", path, err)
	default:
		res.Outcome, res.Trashed = OutcomeTrashed, size
	}
	return res
}

// checkBrowse is the guard a picked path passes right before it is moved to
// the trash. It returns the path's current disk usage.
func checkBrowse(path string, exclude *Excluder, env Env) (int64, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, err
	}
	if err := browseBlocked(path, info, exclude, env); err != nil {
		return 0, err
	}
	if !info.IsDir() {
		return diskusage.FileDiskUsage(info), nil
	}

	// The stale walk leaves out the same exclusions and stops at the same
	// mounts; its age and size thresholds are switched off.
	w, _ := newStaleWalk(StaleOptions{Exclude: exclude, MinSize: math.MaxInt64}, nil, env)
	w.dev, w.haveDev = statDev(info)
	agg, _ := w.dir(path)
	switch {
	case w.timedOut:
		return 0, errors.New("시간 제한에 걸려 다시 확인하지 못함")
	case agg.opaque:
		return 0, errors.New("읽을 수 없는 폴더가 있어 다시 확인하지 못함")
	case agg.skipped > 0:
		return 0, errors.New("제외 경로를 품어 휴지통으로 옮길 수 없음")
	case agg.mounts > 0:
		return 0, errors.New("안에 마운트된 볼륨이 있어 옮기지 않음")
	}
	return agg.size, nil
}
