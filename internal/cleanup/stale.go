// @author Seok Kyun. Choi.
// @since 2026-12-03
package cleanup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

const (
	// GroupStale is the third group: old and large items found under the
	// paths the user registered. No rule backs them, so diskman only shows
	// them and a person judges each one. A rule file cannot use this group.
	GroupStale Group = "stale"
	// ActionTrash marks stale items: they are never deleted permanently, only
	// moved to the trash. A rule file cannot use this action.
	ActionTrash Action = "trash"
	// StaleID is the rule ID every stale item carries.
	StaleID = "stale"
)

// ErrStaleUnsupported is why StaleRoots refuses on a system that has no stale
// search yet (Windows). It is a state, not a fault: a caller that did not ask
// for stale paths skips the group without a word.
var ErrStaleUnsupported = errors.New("Windows에서는 오래되고 큰 항목(stale)을 아직 지원하지 않음")

// StaleSkipReason is why Delete leaves stale items alone: they only ever go
// to the trash, through TrashStale.
const StaleSkipReason = "오래되고 큰 항목은 영구 삭제하지 않는다"

// StaleHoldsExcluded is why a stale folder that holds excluded or
// rule-covered paths is never moved to the trash.
const StaleHoldsExcluded = "제외·규칙 경로를 품어 휴지통으로 옮길 수 없음"

// StaleScope is the search stale items were collected with. Delete needs it
// to re-judge an item right before it goes to the trash.
type StaleScope struct {
	Options StaleOptions
	// Covered are the rule items of the same run.
	Covered []Item
}

// StaleOptions says where and how to look for stale items.
type StaleOptions struct {
	// Roots are the registered paths as returned by StaleRoots.
	Roots []string
	// OlderThan: the newest mtime of the item and everything below it must
	// be at least this far in the past.
	OlderThan time.Duration
	// MinSize is the least actual disk usage of an item, in bytes.
	MinSize int64
	// Exclude is the stale.exclude list; nil excludes nothing. Env.Exclude
	// (clean.exclude) is honored as well.
	Exclude *Excluder
}

// staleHomeForbidden are the folders under Home that cannot be registered,
// with everything beneath them: they hold app data, not the user's own files.
func staleHomeForbidden(goos string) []string {
	if goos == "darwin" {
		return []string{"Library"}
	}
	return []string{".config", ".local", ".cache"}
}

// staleSystemForbidden are name patterns of top-level system folders; they
// and everything beneath them cannot be registered.
func staleSystemForbidden(goos string) []string {
	if goos == "darwin" {
		return []string{"System", "Library", "Applications", "usr", "bin", "sbin", "private", "opt"}
	}
	return []string{"bin", "boot", "dev", "etc", "lib*", "proc", "run", "sbin", "srv", "sys", "usr", "var", "opt", "snap"}
}

// staleVolumeParents are folders that cannot be registered themselves, nor
// can their direct children (volume and drive roots); deeper folders can.
func staleVolumeParents(goos string) []string {
	if goos == "darwin" {
		return []string{"/Volumes"}
	}
	return []string{"/mnt"}
}

// staleForbidden returns why the real path cannot be registered as a stale
// path, or "" when it can. The list is a safety guard and cannot be changed
// by settings (docs/design-clean.md 「등록할 수 없는 경로」, docs/design-wsl.md).
// A path below Home is judged by the Home list alone, so a home directory
// that itself lies under a system folder still works.
func staleForbidden(real string, env Env, goos string) string {
	home := realPath(env.Home)
	switch {
	case real == "/":
		return "루트"
	case real == home:
		return "홈 폴더 자체"
	case within(home, real):
		return "홈 폴더의 상위 경로"
	case isMountPoint(real):
		return "마운트 지점(볼륨 루트)"
	}
	if within(real, home) {
		for _, rel := range staleHomeForbidden(goos) {
			if dir := filepath.Join(home, rel); real == dir || within(real, dir) {
				return "~/" + rel + "와 그 아래"
			}
		}
		return ""
	}
	if real == "/Users" || real == "/home" {
		return real + " 자체"
	}
	top := splitPath(real)[0]
	for _, pat := range staleSystemForbidden(goos) {
		if ok, _ := filepath.Match(pat, top); ok {
			return "/" + top + "와 그 아래"
		}
	}
	for _, parent := range staleVolumeParents(goos) {
		if real == parent || filepath.Dir(real) == parent {
			return parent + "와 볼륨 루트"
		}
	}
	return ""
}

// StaleRoots turns registered stale paths into the roots to scan: "~" is
// expanded, symlinks are resolved, and when one path lies inside another only
// the outer one is kept. A path that may not be registered is an error, and
// then nothing is returned.
func StaleRoots(paths []string, env Env) ([]string, error) {
	return staleRoots(paths, env, runtime.GOOS)
}

// StaleSupported reports whether this system has a stale search at all. Where it
// has none (Windows) the stale group, and its settings with it, are not worth a
// word to the person: there is nothing they could fix.
func StaleSupported() bool { return staleSupportedOn(runtime.GOOS) }

func staleSupportedOn(goos string) bool { return goos != "windows" }

func staleRoots(paths []string, env Env, goos string) ([]string, error) {
	// The forbidden lists above are Unix paths, and the trash move is not
	// written for Windows yet: refuse rather than judge a Windows path by them.
	if !staleSupportedOn(goos) {
		return nil, ErrStaleUnsupported
	}
	var reals []string
	for _, p := range paths {
		full := env.expandHome(p)
		if !filepath.IsAbs(full) {
			return nil, fmt.Errorf("%s: 절대 경로나 ~로 시작해야 함", p)
		}
		real := realPath(full)
		if why := staleForbidden(real, env, goos); why != "" {
			return nil, fmt.Errorf("%s: 등록할 수 없는 경로 (%s)", p, why)
		}
		reals = append(reals, real)
	}
	sort.Strings(reals)
	var roots []string
	for _, r := range reals {
		nested := false
		for _, kept := range roots {
			if r == kept || within(r, kept) {
				nested = true
				break
			}
		}
		if !nested {
			roots = append(roots, r)
		}
	}
	return roots, nil
}

// CollectStale walks every root once and returns the stale items, largest
// first: entries whose whole subtree was last modified before OlderThan ago
// and that use at least MinSize on disk. A directory that qualifies is one
// item and is not descended into; one that was modified recently is searched
// one level down. Paths of covered items (what the rules matched in this
// run), clean.exclude and stale.exclude are left out of the walk, the sizes
// and the age judgement. Symlinks are not followed and mounted filesystems
// are not entered. A directory that cannot be read makes everything above it
// "not old", since a recent file may be hiding in it.
//
// The second result lists roots that were skipped, with the reason. Delete
// refuses stale items; TrashStale moves one to the trash.
func CollectStale(opts StaleOptions, covered []Item, env Env) ([]Item, []string) {
	budget := env.CollectBudget
	if budget <= 0 {
		budget = DefaultCollectBudget
	}
	w, cov := newStaleWalk(opts, covered, env)

	var items []Item
	var warnings []string
	for _, root := range opts.Roots {
		info, err := os.Lstat(root)
		if err != nil {
			if !os.IsNotExist(err) {
				warnings = append(warnings, fmt.Sprintf("%s: 읽을 수 없어 건너뜀 (%v)", root, err))
			}
			continue
		}
		if !info.IsDir() {
			warnings = append(warnings, fmt.Sprintf("%s: 폴더가 아니라 건너뜀", root))
			continue
		}
		if w.skip(root) || insideAny([]string{root}, cov) {
			warnings = append(warnings, fmt.Sprintf("%s: 제외 설정이나 규칙 항목에 해당해 건너뜀", root))
			continue
		}
		if _, err := diskusage.ReadDirLimited(root); err != nil {
			warnings = append(warnings, fmt.Sprintf("%s: 읽을 권한이 없어 건너뜀 (macOS는 터미널에 「파일 및 폴더」 접근 허용 필요)", root))
			continue
		}
		w.dev, w.haveDev = statDev(info)
		_, found := w.dir(root)
		if w.timedOut {
			warnings = append(warnings, fmt.Sprintf("%s: 시간 제한(%s)에 걸려 건너뜀", root, budget))
			break
		}
		items = append(items, found...)
	}
	sort.SliceStable(items, func(a, b int) bool { return items[a].Size > items[b].Size })
	return items, warnings
}

// newStaleWalk builds the walk that CollectStale and the re-judgement before
// a trash move share, so both leave out the same paths: what the rules
// matched (also returned, as a set of clean and real paths), clean.exclude
// and stale.exclude.
func newStaleWalk(opts StaleOptions, covered []Item, env Env) (*staleWalk, map[string]bool) {
	now := time.Now()
	budget := env.CollectBudget
	if budget <= 0 {
		budget = DefaultCollectBudget
	}
	cov := map[string]bool{}
	for _, it := range covered {
		for _, p := range it.Paths {
			cov[filepath.Clean(p)] = true
			cov[realPath(p)] = true
		}
	}
	return &staleWalk{
		cutoff:   now.Add(-opts.OlderThan),
		min:      opts.MinSize,
		deadline: now.Add(budget),
		days:     int(opts.OlderThan / (24 * time.Hour)),
		skip: func(p string) bool {
			return cov[p] || env.Exclude.Match(p) || opts.Exclude.Match(p)
		},
	}, cov
}

// staleAgg is what one subtree adds up to.
type staleAgg struct {
	size   int64
	newest time.Time
	// opaque: part of the subtree could not be read, so its age is unknown.
	opaque bool
	// skipped counts excluded or rule-covered entries left out below.
	skipped int
	// mounts counts mounted filesystems below, which the walk did not enter.
	mounts int
}

func (a *staleAgg) add(b staleAgg) {
	a.size += b.size
	if b.newest.After(a.newest) {
		a.newest = b.newest
	}
	a.opaque = a.opaque || b.opaque
	a.skipped += b.skipped
	a.mounts += b.mounts
}

type staleWalk struct {
	cutoff   time.Time
	min      int64
	days     int
	deadline time.Time
	skip     func(string) bool
	dev      uint64
	haveDev  bool
	timedOut bool
}

// dir sums the entries of path and returns the stale items found among
// them. Every entry is visited once.
func (w *staleWalk) dir(path string) (staleAgg, []Item) {
	var agg staleAgg
	if time.Now().After(w.deadline) {
		w.timedOut = true
		return agg, nil
	}
	entries, err := diskusage.ReadDirLimited(path)
	if err != nil {
		agg.opaque = !os.IsNotExist(err)
		return agg, nil
	}
	var items []Item
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		p := filepath.Join(path, e.Name())
		if w.skip(p) {
			agg.skipped++
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // vanished mid-walk
		}
		var sub staleAgg
		var below []Item
		if info.IsDir() {
			if dev, ok := statDev(info); diskusage.InMountTable(p) || (ok && w.haveDev && dev != w.dev) {
				agg.mounts++
				continue
			}
			sub, below = w.dir(p)
			if w.timedOut {
				return agg, nil
			}
		} else {
			sub.size = diskusage.FileDiskUsage(info)
		}
		if info.ModTime().After(sub.newest) {
			sub.newest = info.ModTime()
		}
		whole := info.IsDir() || info.Mode().IsRegular()
		if whole && !sub.opaque && sub.size > 0 && sub.size >= w.min && sub.newest.Before(w.cutoff) {
			items = append(items, w.item(p, sub))
		} else {
			items = append(items, below...)
		}
		agg.add(sub)
	}
	return agg, items
}

func (w *staleWalk) item(path string, agg staleAgg) Item {
	it := Item{
		Rule: &Rule{
			ID:     StaleID,
			Name:   filepath.Base(path),
			Group:  GroupStale,
			Action: ActionTrash,
			Reason: fmt.Sprintf("%d일 이상 바뀌지 않았고 큼 — 규칙 없음, 무엇인지 diskman은 모른다(오래 안 연 것이 아니라 오래 안 바뀐 것)", w.days),
			Regen:  "다시 생기지 않음 — 사용자 파일일 수 있어 확인 후 고른다",
			Source: "stale",
		},
		Paths:  []string{path},
		Size:   agg.size,
		Newest: agg.newest,
		Status: StatusReady,
	}
	if agg.skipped > 0 {
		// Moving the folder would take the excluded entries along, so it is
		// listed but cannot be selected.
		it.Status = StatusUnavailable
		it.Note = fmt.Sprintf("%s (제외·규칙 항목 %d곳을 뺀 크기)", StaleHoldsExcluded, agg.skipped)
	}
	return it
}

// MarkStaleInUse marks stale items as in use when an open file lies under
// them. When the open-file lookup failed every stale item counts as in use:
// they may be the user's originals, so the failure must skip them.
func MarkStaleInUse(items []Item, openFiles []string, lookupErr error) {
	for i := range items {
		it := &items[i]
		if it.Status != StatusReady {
			continue
		}
		switch {
		case lookupErr != nil:
			it.Status, it.Note = StatusInUse, "사용 여부를 확인할 수 없어 건너뜀"
		case pathsInUse(it.Paths, openFiles):
			it.Status, it.Note = StatusInUse, "실행 중인 프로세스가 사용 중"
		}
	}
}

// iCloud warnings shown at the head of the stale group.
const (
	ICloudSynced  = "iCloud 동기화 중 — 지우면 다른 기기에서도 사라짐"
	ICloudUnknown = "iCloud 동기화 여부를 확인할 수 없음 — 동기화 중이면 지우면 다른 기기에서도 사라짐"
)

// StaleICloudWarning returns the warning to show when a root is synced with
// iCloud, or "" when none is. Linux has no iCloud.
func StaleICloudWarning(roots []string, env Env) string {
	return staleICloudWarning(roots, env, runtime.GOOS)
}

// staleICloudWarning judges by the file system alone, so it needs no
// framework call and tests can stage it under a temp home:
//
//   - a root inside ~/Library/Mobile Documents is iCloud Drive itself;
//   - a root at or below ~/Desktop or ~/Documents is synced when the iCloud
//     Drive folder (~/Library/Mobile Documents/com~apple~CloudDocs) has a
//     Desktop or Documents entry — the "Desktop & Documents Folders" option
//     puts links to both there. Either entry counts for both folders.
//
// No iCloud Drive folder at all means not synced. Any other failure to look
// (macOS privacy protection denies the read) returns ICloudUnknown: when it
// cannot be told, warn.
func staleICloudWarning(roots []string, env Env, goos string) string {
	if goos != "darwin" {
		return ""
	}
	home := realPath(env.Home)
	mobile := filepath.Join(home, "Library", "Mobile Documents")
	drive := filepath.Join(mobile, "com~apple~CloudDocs")
	warning := ""
	for _, root := range roots {
		real := realPath(root)
		if real == mobile || within(real, mobile) {
			return ICloudSynced
		}
		synced := false
		for _, name := range []string{"Desktop", "Documents"} {
			if dir := filepath.Join(home, name); real == dir || within(real, dir) {
				synced = true
			}
		}
		if !synced {
			continue
		}
		if _, err := os.Lstat(drive); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				warning = ICloudUnknown
			}
			continue
		}
		for _, name := range []string{"Desktop", "Documents"} {
			_, err := os.Lstat(filepath.Join(drive, name))
			switch {
			case err == nil:
				return ICloudSynced
			case !errors.Is(err, fs.ErrNotExist):
				warning = ICloudUnknown
			}
		}
	}
	return warning
}
