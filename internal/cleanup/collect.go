// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// ItemStatus says whether an item can be selected for deletion.
type ItemStatus string

const (
	StatusReady       ItemStatus = "ready"
	StatusInUse       ItemStatus = "in-use"      // a process has files open under it
	StatusUnavailable ItemStatus = "unavailable" // size or deletion cannot be determined (e.g. Docker not running)
)

// Item is one selectable deletion candidate.
type Item struct {
	Rule *Rule
	// Paths are the targets. More than one only for older_than rules, where
	// each stale entry is removed as a whole.
	Paths []string
	// Label is shown instead of Paths when the item has none (provider items).
	Label string
	App   string
	Size  int64
	// Estimate means Size is an upper bound (rule estimate: max).
	Estimate bool
	Status   ItemStatus
	Note     string
}

// Provider handles rules whose targets cannot be described as paths, such
// as Docker's build cache.
type Provider interface {
	Collect(rule *Rule, env Env) ([]Item, error)
	Delete(item Item, env Env) (freed int64, err error)
}

type match struct {
	path    string
	capture string // what the first wildcard component matched
	appRoot string // path up to and including that component
}

// expand resolves one rule path pattern into concrete matches.
func expand(pattern string, env Env) []match {
	pattern = env.expandHome(pattern)
	found := diskusage.Glob(pattern)

	parts := strings.Split(pattern, string(filepath.Separator))
	wild := -1
	for i, p := range parts {
		if strings.ContainsAny(p, "*?[") {
			wild = i
			break
		}
	}

	out := make([]match, 0, len(found))
	for _, f := range found {
		m := match{path: f, appRoot: filepath.Dir(f)}
		if wild >= 0 {
			fp := strings.Split(f, string(filepath.Separator))
			if wild < len(fp) {
				m.capture = fp[wild]
				m.appRoot = strings.Join(fp[:wild+1], string(filepath.Separator))
			}
		}
		out = append(out, m)
	}
	return out
}

func hasMarker(root string, markers []string) bool {
	if len(markers) == 0 {
		return true
	}
	for _, m := range markers {
		if _, err := os.Lstat(filepath.Join(root, m)); err == nil {
			return true
		}
	}
	return false
}

// Collect evaluates rules against the filesystem and returns the candidate
// items, largest first. The second result lists matches that were rejected
// by the safety checks, with the reason.
func Collect(rules []Rule, env Env, providers map[string]Provider) ([]Item, []string) {
	var items []Item
	var skipped []string

	for i := range rules {
		r := &rules[i]
		if r.Provider != "" {
			p, ok := providers[r.Provider]
			if !ok {
				skipped = append(skipped, fmt.Sprintf("%s: 알 수 없는 provider %q", r.ID, r.Provider))
				continue
			}
			got, err := p.Collect(r, env)
			if err != nil {
				skipped = append(skipped, fmt.Sprintf("%s: %v", r.ID, err))
			}
			items = append(items, got...)
			continue
		}

		for _, pattern := range r.Paths {
			for _, m := range expand(pattern, env) {
				if !hasMarker(m.appRoot, r.Marker) || env.Exclude.Match(m.path) {
					continue
				}
				app := strings.ReplaceAll(r.App, "{1}", m.capture)
				if r.Action == ActionFiles {
					if it, ok := collectFiles(r, m.path, env, &skipped); ok {
						items = append(items, it)
					}
					continue
				}
				if r.OlderThan > 0 {
					if it, ok := collectOlder(r, m.path, app, env, &skipped); ok {
						items = append(items, it)
					}
					continue
				}
				if err := checkPath(m.path, env); err != nil {
					skipped = append(skipped, fmt.Sprintf("%s: %s (%v)", r.ID, m.path, err))
					continue
				}
				items = append(items, Item{Rule: r, Paths: []string{m.path}, App: app,
					Estimate: r.Estimate == "max", Status: StatusReady})
			}
		}
	}

	items = mergeByApp(items)
	measure(items, env)
	items = dedupe(items, env)

	out := items[:0]
	for _, it := range items {
		if it.Size > 0 || it.Status == StatusUnavailable {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Size > out[b].Size })
	return out, skipped
}

// collectOlder groups the direct entries of dir whose newest mtime (anywhere
// beneath them) is older than the rule's threshold into one item.
func collectOlder(r *Rule, dir, app string, env Env, skipped *[]string) (Item, bool) {
	entries, err := diskusage.ReadDirLimited(dir)
	if err != nil {
		return Item{}, false
	}
	cutoff := time.Now().Add(-time.Duration(r.OlderThan))
	it := Item{Rule: r, App: app, Status: StatusReady}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if !ownedByMe(p) || env.Exclude.Match(p) {
			continue // shared dirs like /private/tmp hold other users' entries
		}
		if err := checkPath(p, env); err != nil {
			*skipped = append(*skipped, fmt.Sprintf("%s: %s (%v)", r.ID, p, err))
			continue
		}
		if !stale(p, cutoff) {
			continue
		}
		it.Paths = append(it.Paths, p)
	}
	return it, len(it.Paths) > 0
}

// measure fills Size for path items that do not have one yet, in parallel.
// Excluded subpaths are left out of the size; a command item that contains
// one cannot honor the exclusion (the command cleans its whole directory),
// so it becomes unavailable.
func measure(items []Item, env Env) {
	sem := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i := range items {
		if items[i].Size > 0 || items[i].Rule.Provider != "" {
			continue
		}
		wg.Add(1)
		go func(it *Item) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			size, skipped := measureExcluding(it.Paths, env.Exclude)
			it.Size = size
			if skipped > 0 && it.Rule.Action == ActionCommand {
				it.Status = StatusUnavailable
				it.Note = "제외 설정과 겹쳐 명령으로는 지울 수 없음"
			}
		}(&items[i])
	}
	wg.Wait()
}

// measureExcluding is measurePaths without the entries ex excludes; skipped
// counts how many it left out.
func measureExcluding(paths []string, ex *Excluder) (size int64, skipped int) {
	var skip func(string) bool
	if !ex.Empty() {
		skip = ex.Match
	}
	for _, p := range paths {
		if u, err := diskusage.MeasureSkipping(p, skip); err == nil {
			size += u.Size
			skipped += u.Skipped
		}
	}
	return size, skipped
}

func measurePaths(paths []string) int64 {
	var total int64
	for _, p := range paths {
		if u, err := diskusage.Measure(p); err == nil {
			total += u.Size
		}
	}
	return total
}

// dedupe drops items whose paths lie inside another item's path, or that
// repeat a path an earlier item already has, so no byte is counted (or
// deleted) twice. Earlier rules win ties. A files item (many individual
// files) loses only the files another item covers, not the whole item.
func dedupe(items []Item, env Env) []Item {
	roots := map[string]bool{}
	for _, it := range items {
		for _, p := range it.Paths {
			roots[p] = true
		}
	}
	insideRoot := func(p string) bool {
		for dir := filepath.Dir(p); dir != p && dir != "/" && dir != "."; p, dir = dir, filepath.Dir(dir) {
			if roots[dir] {
				return true
			}
		}
		return false
	}

	claimed := map[string]bool{}
	out := items[:0]
	for _, it := range items {
		if it.Rule.Action == ActionFiles {
			var keep []string
			for _, p := range it.Paths {
				if !claimed[p] && !insideRoot(p) {
					keep = append(keep, p)
				}
			}
			if len(keep) == 0 {
				continue
			}
			if len(keep) != len(it.Paths) {
				it.Paths = keep
				it.Size, _ = measureExcluding(keep, env.Exclude)
			}
			for _, p := range keep {
				claimed[p] = true
			}
			out = append(out, it)
			continue
		}
		drop := false
		for _, p := range it.Paths {
			if claimed[p] || insideRoot(p) {
				drop = true
				break
			}
		}
		if drop {
			continue
		}
		for _, p := range it.Paths {
			claimed[p] = true
		}
		out = append(out, it)
	}
	return out
}

// Location is a short display string for the item: its Label, or its
// path with the home directory shortened to "~". Multi-path items show
// their common parent and the entry count.
func (it Item) Location(home string) string {
	if len(it.Paths) == 0 {
		return it.Label
	}
	p := it.Paths[0]
	if len(it.Paths) > 1 {
		p = fmt.Sprintf("%s (%d개)", commonDir(it.Paths), len(it.Paths))
	}
	if home != "" {
		if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
			return "~/" + rest
		}
	}
	return p
}

// commonDir is the deepest directory that contains every path.
func commonDir(paths []string) string {
	dir := filepath.Dir(paths[0])
	for _, p := range paths[1:] {
		for dir != "/" && dir != "." && !within(p, dir) {
			dir = filepath.Dir(dir)
		}
	}
	return dir
}

// Kinds of Discovered candidates.
const (
	KindCache = "cache" // a cache directory
	KindLog   = "log"   // a log, crash dump or heap dump file
	KindTemp  = "temp"  // a temporary or backup file
	KindDir   = "dir"   // a directory named tmp, temp, log or logs
)

// Discovered is a large cache, log or temporary candidate no rule covers.
type Discovered struct {
	Path  string    `json:"path"`
	Size  int64     `json:"size"`
	Kind  string    `json:"kind"`
	MTime time.Time `json:"mtime,omitzero"`
}

const (
	// discoverMinSize is the smallest cache or named directory Discover reports.
	discoverMinSize = 100 << 20
	// discoverMinFile is the smallest log or temp file Discover reports.
	discoverMinFile = 50 << 20
	// discoverPerKind caps how many candidates of each kind are returned.
	discoverPerKind = 20
	// discoverDepth is how many levels below a search root Discover looks.
	discoverDepth = 6
)

var (
	logGlobs  = []string{"*.log", "*.log.[0-9]*", "*.log.gz", "*.out", "hs_err_pid*", "*.hprof", "core.[0-9]*"}
	tempGlobs = []string{"*.tmp", "*.temp", "*.swp", "*.bak", "*~", "*.crdownload", "*.part"}
	dirNames  = []string{"tmp", "temp", ".tmp", "log", "logs"}
	// discoverSkipNames are never entered: dependencies and repository
	// internals are not logs even when they hold files named like them.
	discoverSkipNames = []string{"node_modules", ".git"}
)

// Discover lists candidates that none of items covers, for finding the next
// rules to write. It is read-only. It reports: cache directories of at least
// 100MB (direct children of ~/Library/Caches and ~/.cache, and *Cache*
// directories under an app's Application Support folder); log and temporary
// files of at least 50MB and directories named tmp, temp, log or logs of at
// least 100MB, found below the home directory, /private/tmp and
// /private/var/tmp. Excluded paths are not looked at.
func Discover(env Env, items []Item) []Discovered {
	return discover(env, items, true)
}

// DiscoverLogsTemp is Discover without the cache directories: only log and
// temporary files and tmp/log directories. `diskman clean` shows these
// beside the rule candidates so that logs no rule covers are not hidden.
func DiscoverLogsTemp(env Env, items []Item) []Discovered {
	return discover(env, items, false)
}

func discover(env Env, items []Item, withCaches bool) []Discovered {
	covered := map[string]bool{}
	for _, it := range items {
		for _, p := range it.Paths {
			covered[p] = true
		}
	}
	isCovered := func(p string) bool {
		for q := p; q != "/" && q != "."; q = filepath.Dir(q) {
			if covered[q] {
				return true
			}
		}
		return false
	}
	coversInside := func(dir string) bool {
		for c := range covered {
			if within(c, dir) {
				return true
			}
		}
		return false
	}

	var out []Discovered
	if withCaches {
		var cacheDirs []string
		for _, c := range discoverCacheDirs(env) {
			if !env.Exclude.Match(c) && !isCovered(c) && !coversInside(c) {
				cacheDirs = append(cacheDirs, c)
			}
		}
		out = measureDirs(cacheDirs, env.Exclude, KindCache, discoverMinSize)
	}

	var dirs []string
	walkTruncated.Store(false)
	deadline := time.Now().Add(discoverBudget)
	for _, root := range discoverRoots(env) {
		files, namedDirs := walkForLogsAndTemp(root, env, isCovered, deadline)
		out = append(out, files...)
		dirs = append(dirs, namedDirs...)
	}
	var namedDirs []string
	for _, d := range dirs {
		if !coversInside(d) {
			namedDirs = append(namedDirs, d)
		}
	}
	out = append(out, measureDirs(namedDirs, env.Exclude, KindDir, discoverMinSize)...)

	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Kind != out[b].Kind {
			return kindOrder(out[a].Kind) < kindOrder(out[b].Kind)
		}
		return out[a].Size > out[b].Size
	})
	var capped []Discovered
	count := map[string]int{}
	for _, d := range out {
		if count[d.Kind]++; count[d.Kind] <= discoverPerKind {
			capped = append(capped, d)
		}
	}
	return capped
}

func kindOrder(k string) int {
	switch k {
	case KindLog:
		return 0
	case KindTemp:
		return 1
	case KindDir:
		return 2
	}
	return 3
}

func mtimeOf(p string) time.Time {
	if info, err := os.Lstat(p); err == nil {
		return info.ModTime()
	}
	return time.Time{}
}

func discoverCacheDirs(env Env) []string {
	var dirs []string
	for _, pattern := range []string{
		"~/Library/Caches/*",
		"~/.cache/*",
		"~/Library/Application Support/*/*Cache*",
	} {
		for _, m := range expand(pattern, env) {
			if info, err := os.Lstat(m.path); err == nil && info.IsDir() {
				dirs = append(dirs, m.path)
			}
		}
	}
	return dirs
}

// discoverRoots are the places searched for logs and temporary files.
func discoverRoots(env Env) []string {
	roots := []string{env.Home, env.TmpDir}
	if varTmp := filepath.Join(filepath.Dir(env.TmpDir), "var", "tmp"); varTmp != env.TmpDir {
		if info, err := os.Lstat(varTmp); err == nil && info.IsDir() {
			roots = append(roots, varTmp)
		}
	}
	return roots
}

// walkForLogsAndTemp walks root once, at most discoverDepth levels deep,
// and returns log and temp files of at least discoverMinFile plus the
// directories named like temporary or log folders (not entered). The
// entries directly under root are walked in parallel.
func walkForLogsAndTemp(root string, env Env, isCovered func(string) bool, deadline time.Time) (files []Discovered, dirs []string) {
	rootDev := deviceOf(root)
	sameDevice := func(d fs.DirEntry) bool {
		info, err := d.Info()
		if err != nil {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		return !ok || uint64(st.Dev) == rootDev
	}
	skipRel := map[string]bool{}
	if root == env.Home {
		for _, s := range []string{"Library/Caches", "Library/CloudStorage", "Library/Mobile Documents", ".Trash"} {
			skipRel[filepath.FromSlash(s)] = true
		}
	}

	var mu sync.Mutex
	visit := func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if strings.Count(rel, string(filepath.Separator)) >= discoverDepth-1 ||
				skipRel[rel] || env.Exclude.Match(p) || isCovered(p) ||
				nameMatches(discoverSkipNames, d.Name()) ||
				diskusage.InMountTable(p) || !sameDevice(d) {
				return filepath.SkipDir
			}
			if nameMatches(dirNames, strings.ToLower(d.Name())) {
				mu.Lock()
				dirs = append(dirs, p)
				mu.Unlock()
				return filepath.SkipDir
			}
			return nil
		}
		kind := ""
		switch {
		case nameMatches(logGlobs, d.Name()):
			kind = KindLog
		case nameMatches(tempGlobs, d.Name()):
			kind = KindTemp
		default:
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || diskusage.FileDiskUsage(info) < discoverMinFile ||
			env.Exclude.Match(p) || isCovered(p) {
			return nil
		}
		mu.Lock()
		files = append(files, Discovered{Path: p, Size: diskusage.FileDiskUsage(info), Kind: kind, MTime: info.ModTime()})
		mu.Unlock()
		return nil
	}

	entries, err := diskusage.ReadDirLimited(root)
	if err != nil {
		return nil, nil
	}

	// Directories are read concurrently, up to walkReaders at a time. A
	// blocked directory holds its reader for the whole open timeout, so a
	// walk that reads one directory at a time would pay that timeout once
	// per blocked directory in series.
	sem := make(chan struct{}, walkReaders)
	var wg sync.WaitGroup
	var walk func(p string, d fs.DirEntry)
	// spawn takes a reader slot for the entry it starts; walk gives the
	// slot back once the entry's directory has been read.
	spawn := func(p string, d fs.DirEntry) {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			walk(p, d)
		}()
	}
	walk = func(p string, d fs.DirEntry) {
		if time.Now().After(deadline) {
			walkTruncated.Store(true)
			<-sem
			return
		}
		if visit(p, d, nil) != nil || !d.IsDir() {
			<-sem
			return
		}
		kids, err := diskusage.ReadDirLimited(p)
		<-sem
		if err != nil {
			return
		}
		for _, k := range kids {
			spawn(filepath.Join(p, k.Name()), k)
		}
	}
	for _, e := range entries {
		spawn(filepath.Join(root, e.Name()), e)
	}
	wg.Wait()
	return files, dirs
}

// discoverBudget is the longest the log and temp file search keeps walking
// the filesystem. Past it the walk stops descending and the result is
// partial (see DiscoverTruncated), so a listing always ends in minutes
// however large or slow the tree is.
var discoverBudget = 3 * time.Minute

var walkTruncated atomic.Bool

// DiscoverTruncated reports whether the last Discover or DiscoverLogsTemp
// stopped walking at discoverBudget and so may have missed files.
func DiscoverTruncated() bool { return walkTruncated.Load() }

// walkReaders is how many directories walkForLogsAndTemp reads at once.
const walkReaders = 64

// measureDirs measures dirs in parallel and returns the sizes that reach min.
func measureDirs(dirs []string, ex *Excluder, kind string, min int64) []Discovered {
	var (
		mu  sync.Mutex
		out []Discovered
		wg  sync.WaitGroup
		sem = make(chan struct{}, runtime.NumCPU())
	)
	for _, d := range dirs {
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if size, _ := measureExcluding([]string{dir}, ex); size >= min {
				mu.Lock()
				out = append(out, Discovered{Path: dir, Size: size, Kind: kind, MTime: mtimeOf(dir)})
				mu.Unlock()
			}
		}(d)
	}
	wg.Wait()
	return out
}

// mergeByApp combines path items of the same rule and app into one item,
// so an app's Cache, Code Cache and GPUCache show as a single entry.
func mergeByApp(items []Item) []Item {
	type key struct {
		rule *Rule
		app  string
	}
	index := map[key]int{}
	out := items[:0]
	for _, it := range items {
		if it.App == "" || it.Rule.Provider != "" || it.Rule.OlderThan > 0 || it.Rule.Action == ActionFiles {
			out = append(out, it)
			continue
		}
		k := key{it.Rule, it.App}
		if i, ok := index[k]; ok {
			out[i].Paths = append(out[i].Paths, it.Paths...)
			continue
		}
		index[k] = len(out)
		out = append(out, it)
	}
	return out
}

// stale reports whether an older_than entry may be deleted: nothing under
// it changed since cutoff and it holds no unix socket (ssh-agent, tmux).
func stale(p string, cutoff time.Time) bool {
	return !diskusage.NewerThan(p, cutoff) && !diskusage.ContainsSocket(p)
}
