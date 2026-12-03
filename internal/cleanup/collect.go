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
	StatusManual      ItemStatus = "manual"      // a person runs Item.Command; diskman never deletes it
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
	// Overlaps means the item lies inside another listed item (rule
	// keep_nested), so its Size is already part of that item's Size and must
	// not be added to a total.
	Overlaps bool
	// Command is the command a person runs themselves (action: manual items).
	Command string
	// SizeMin means Size is a lower bound: some entries could not be read.
	SizeMin bool
	// SizeUnknown means nothing could be measured (manual items only).
	SizeUnknown bool
	// Newest is the most recent mtime of the item and everything below it,
	// as of the listing (stale items only). Moving a stale item to the trash
	// must find the same value again, or the item was written to meanwhile.
	Newest time.Time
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

// DefaultCollectBudget bounds the whole Collect call (rule evaluation plus
// size measuring) when Env.CollectBudget is unset. Past it Collect returns
// what finished and names the rules it gave up on.
const DefaultCollectBudget = 5 * time.Minute

// ruleResult is what evaluating one rule produced.
type ruleResult struct {
	items   []Item
	skipped []string
}

// Collect evaluates rules against the filesystem and returns the candidate
// items, largest first. The second result lists matches that were rejected
// by the safety checks, with the reason, and the rules or measurements that
// did not finish within Env.CollectBudget (their items are left out).
func Collect(rules []Rule, env Env, providers map[string]Provider) ([]Item, []string) {
	budget := env.CollectBudget
	if budget <= 0 {
		budget = DefaultCollectBudget
	}
	// The budget is split so that a stuck rule cannot leave the rules that
	// did finish without any time to be measured: 60% to evaluate rules,
	// the rest to measure sizes. Closing a channel lets every waiter see it.
	ruleBudget := budget * 6 / 10
	stop := make(chan struct{})
	timer := time.AfterFunc(ruleBudget, func() { close(stop) })
	defer timer.Stop()

	type indexed struct {
		i   int
		res ruleResult
		d   time.Duration
	}
	// Rules run in parallel so a stuck one costs the budget once, not once
	// per rule. The channel is buffered: abandoned workers never block.
	done := make(chan indexed, len(rules))
	for i := range rules {
		go func(i int) {
			start := time.Now()
			res := collectRule(&rules[i], env, providers)
			done <- indexed{i, res, time.Since(start)}
		}(i)
	}
	results := make([]*ruleResult, len(rules))
	var skipped []string
	timedOut := false
	for n := 0; n < len(rules) && !timedOut; n++ {
		select {
		case r := <-done:
			results[r.i] = &r.res
			if env.OnRule != nil {
				env.OnRule(rules[r.i].ID, r.d, false)
			}
		case <-stop:
			timedOut = true
		}
	}
	var items []Item
	for i := range rules {
		if results[i] == nil {
			skipped = append(skipped, fmt.Sprintf("%s: 시간 제한(%s)에 걸려 건너뜀", rules[i].ID, ruleBudget))
			if env.OnRule != nil {
				env.OnRule(rules[i].ID, ruleBudget, true)
			}
			continue
		}
		items = append(items, results[i].items...)
		skipped = append(skipped, results[i].skipped...)
	}

	items = mergeByApp(items)
	var unmeasured []string
	measureStop := make(chan struct{})
	measureTimer := time.AfterFunc(budget-ruleBudget, func() { close(measureStop) })
	defer measureTimer.Stop()
	measureStart := time.Now()
	items, unmeasured = measure(items, env, measureStop)
	if env.OnPhase != nil {
		env.OnPhase("measure", time.Since(measureStart), len(unmeasured) > 0)
	}
	skipped = append(skipped, unmeasured...)
	dedupeStart := time.Now()
	items = dedupe(items, env)
	if env.OnPhase != nil {
		env.OnPhase("dedupe", time.Since(dedupeStart), false)
	}

	out := items[:0]
	for _, it := range items {
		if it.Size > 0 || it.Status == StatusUnavailable || (it.Status == StatusManual && it.SizeUnknown) {
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Size > out[b].Size })
	return out, skipped
}

// collectRule evaluates one rule into candidate items.
func collectRule(r *Rule, env Env, providers map[string]Provider) ruleResult {
	var res ruleResult
	if r.Provider != "" {
		p, ok := providers[r.Provider]
		if !ok {
			res.skipped = append(res.skipped, fmt.Sprintf("%s: 알 수 없는 provider %q", r.ID, r.Provider))
			return res
		}
		got, err := p.Collect(r, env)
		if err != nil {
			res.skipped = append(res.skipped, fmt.Sprintf("%s: %v", r.ID, err))
		}
		res.items = append(res.items, got...)
		return res
	}

	var manualPaths []string
	for _, pattern := range r.Paths {
		for _, m := range expand(pattern, env) {
			if !hasMarker(m.appRoot, r.Marker) || env.Exclude.Match(m.path) {
				continue
			}
			app := strings.ReplaceAll(r.App, "{1}", m.capture)
			if r.Action == ActionManual {
				manualPaths = append(manualPaths, m.path)
				continue
			}
			if r.Action == ActionFiles {
				if it, ok := collectFiles(r, m.path, env, &res.skipped); ok {
					res.items = append(res.items, it)
				}
				continue
			}
			if r.perEntry() {
				if it, ok := collectOlder(r, m.path, app, env, &res.skipped); ok {
					res.items = append(res.items, it)
				}
				continue
			}
			if err := checkPath(m.path, env); err != nil {
				res.skipped = append(res.skipped, fmt.Sprintf("%s: %s (%v)", r.ID, m.path, err))
				continue
			}
			res.items = append(res.items, Item{Rule: r, Paths: []string{m.path}, App: app,
				Estimate: r.Estimate == "max", Status: StatusReady})
		}
	}
	if r.Action == ActionManual {
		if it, ok := collectManual(r, manualPaths); ok {
			res.items = append(res.items, it)
		}
	}
	return res
}

// collectOlder groups the direct entries of dir whose newest mtime (anywhere
// beneath them) is older than the rule's threshold into one item.
func collectOlder(r *Rule, dir, app string, env Env, skipped *[]string) (Item, bool) {
	entries, err := diskusage.ReadDirLimited(dir)
	if err != nil {
		return Item{}, false
	}
	cutoff := time.Now().Add(-time.Duration(r.OlderThan))
	newest := newestEntries(dir, entries, r.KeepLatest)
	it := Item{Rule: r, App: app, Status: StatusReady}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if r.KeepLatest > 0 && !e.IsDir() {
			continue // keep_latest counts versions (directories); stray files are neither kept nor listed
		}
		if newest[p] {
			continue // keep_latest: the current version stays
		}
		if !ownedByMe(p) || env.Exclude.Match(p) {
			continue // shared dirs like /private/tmp hold other users' entries
		}
		if err := checkPath(p, env); err != nil {
			*skipped = append(*skipped, fmt.Sprintf("%s: %s (%v)", r.ID, p, err))
			continue
		}
		if r.OlderThan > 0 && !stale(r, p, cutoff) {
			continue
		}
		it.Paths = append(it.Paths, p)
	}
	return it, len(it.Paths) > 0
}

// newestEntries returns the paths of the n direct subdirectories of dir with the
// newest own mtime (ties broken by name, later name wins). n <= 0 returns nil.
func newestEntries(dir string, entries []fs.DirEntry, n int) map[string]bool {
	if n <= 0 {
		return nil
	}
	type ent struct {
		p string
		t time.Time
	}
	var all []ent
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if info, err := os.Lstat(p); err == nil {
			all = append(all, ent{p, info.ModTime()})
		}
	}
	sort.Slice(all, func(a, b int) bool {
		if !all[a].t.Equal(all[b].t) {
			return all[a].t.After(all[b].t)
		}
		return all[a].p > all[b].p
	})
	out := map[string]bool{}
	for i := 0; i < n && i < len(all); i++ {
		out[all[i].p] = true
	}
	return out
}

// measure fills Size for path items that do not have one yet. Each path of an
// item is measured as its own task, and tasks are handed to a fixed worker
// pool round-robin across items, so an item that gathers thousands of paths
// cannot starve the others of the time budget. A rule with CloneShared is
// sized from its first path alone (copies share blocks, so a sum is
// meaningless) and says so in the Note. Excluded subpaths are left out of the
// size; a command item that contains one cannot honor the exclusion (the
// command cleans its whole directory), so it becomes unavailable. When stop
// fires first, an item with some paths measured is kept with that partial
// size and a Note saying so (it is still every path that gets deleted); an
// item with none measured is dropped and named in the second result.
func measure(items []Item, env Env, stop <-chan struct{}) ([]Item, []string) {
	type task struct {
		i int
		p string
	}
	type sized struct {
		i       int
		size    int64
		skipped int
	}
	type progress struct{ done, total int }
	prog := map[int]*progress{}
	queues := make([][]task, 0, len(items))
	var tasks int
	for i := range items {
		if items[i].Size > 0 || items[i].Rule.Provider != "" || items[i].Status == StatusManual {
			continue
		}
		paths := items[i].Paths
		if items[i].Rule.CloneShared && len(paths) > 1 {
			items[i].Note = fmt.Sprintf("APFS 복제 사본 %d개는 블록을 공유해 합산하지 않고 사본 1개 크기만 표시 — 실제 회수량은 다를 수 있음", len(paths))
			paths = paths[:1]
		}
		prog[i] = &progress{total: len(paths)}
		q := make([]task, len(paths))
		for k, p := range paths {
			q[k] = task{i, p}
		}
		queues = append(queues, q)
		tasks += len(q)
	}
	order := make(chan task, tasks)
	for _, t := range interleave(queues) {
		order <- t
	}
	close(order)
	done := make(chan sized, tasks)
	for w := 0; w < runtime.NumCPU(); w++ {
		go func() {
			for t := range order {
				select {
				case <-stop:
					return // out of time: do not start more walking
				default:
				}
				size, skipped := measureExcluding([]string{t.p}, env.Exclude)
				done <- sized{t.i, size, skipped}
			}
		}()
	}
	timedOut := false
	for n := 0; n < tasks && !timedOut; n++ {
		select {
		case r := <-done:
			pr := prog[r.i]
			pr.done++
			items[r.i].Size += r.size
			if r.skipped > 0 && items[r.i].Rule.Action == ActionCommand {
				items[r.i].Status = StatusUnavailable
				items[r.i].Note = "제외 설정과 겹쳐 명령으로는 지울 수 없음"
			}
		case <-stop:
			timedOut = true
		}
	}
	if !timedOut {
		return items, nil
	}
	var kept []Item
	var skipped []string
	seen := map[string]bool{}
	for i, it := range items {
		pr := prog[i]
		switch {
		case pr == nil || pr.done == pr.total:
			kept = append(kept, it)
		case pr.done > 0 && it.Size > 0:
			it.Note = fmt.Sprintf("크기 계산이 시간 제한에 걸려 %d/%d개만 잼 — 실제는 더 큼", pr.done, pr.total)
			kept = append(kept, it)
			if !seen[it.Rule.ID] {
				seen[it.Rule.ID] = true
				skipped = append(skipped, fmt.Sprintf("%s: 크기 계산이 시간 제한에 걸려 %d/%d개만 잼", it.Rule.ID, pr.done, pr.total))
			}
		default:
			if !seen[it.Rule.ID] {
				seen[it.Rule.ID] = true
				skipped = append(skipped, fmt.Sprintf("%s: 크기 계산이 시간 제한에 걸려 건너뜀", it.Rule.ID))
			}
		}
	}
	return kept, skipped
}

// remeasureBudget bounds the re-measuring of an item whose path list shrank
// after it was sized (dedupe, in-use entries dropped).
var remeasureBudget = 30 * time.Second

// remeasure replaces it.Paths with paths and sizes the item again the same way
// measure does: clone_shared samples one path, the walk is time-bounded and
// keeps partial results. note, when set, is kept ahead of any measure note.
// If nothing could be measured in time, the old size is scaled by the share of
// paths kept — an estimate, and the note says so.
func remeasure(it *Item, paths []string, ex *Excluder, note string) {
	oldSize, oldN := it.Size, len(it.Paths)
	stop := make(chan struct{})
	timer := time.AfterFunc(remeasureBudget, func() { close(stop) })
	defer timer.Stop()
	tmp := Item{Rule: it.Rule, Paths: paths, Status: it.Status}
	kept, _ := measure([]Item{tmp}, Env{Exclude: ex}, stop)
	it.Paths = paths
	notes := []string{}
	if note != "" {
		notes = append(notes, note)
	}
	if len(kept) == 1 {
		it.Size = kept[0].Size
		if kept[0].Note != "" {
			notes = append(notes, kept[0].Note)
		}
	} else if oldN > 0 {
		it.Size = oldSize * int64(len(paths)) / int64(oldN)
		notes = append(notes, "크기 다시 계산이 시간 제한에 걸려 이전 크기에서 비례해 추정")
	}
	it.Note = strings.Join(notes, " · ")
}

// interleave returns the tasks of every queue round-robin: the first of each,
// then the second of each, and so on, so a long queue cannot push the short
// ones behind it.
func interleave[T any](queues [][]T) []T {
	var out []T
	for round := 0; ; round++ {
		more := false
		for _, q := range queues {
			if round < len(q) {
				out = append(out, q[round])
				more = true
			}
		}
		if !more {
			return out
		}
	}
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
		if it.Rule.KeepNested || it.Status == StatusManual {
			continue
		}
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
		if it.Status == StatusManual {
			out = append(out, it) // never deleted, so it neither claims paths nor loses them
			continue
		}
		if it.Rule.KeepNested {
			it.Overlaps = insideAny(it.Paths, roots)
			out = append(out, it)
			continue
		}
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
				remeasure(&it, keep, env.Exclude, "")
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

// insideAny reports whether any path lies inside, or is, one of the roots.
func insideAny(paths []string, roots map[string]bool) bool {
	for _, p := range paths {
		for q := p; q != "/" && q != "."; q = filepath.Dir(q) {
			if roots[q] {
				return true
			}
		}
	}
	return false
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
		if it.App == "" || it.Rule.Provider != "" || it.Rule.perEntry() || it.Rule.Action == ActionFiles {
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
// With r.AgeDepth set only that many levels are looked at.
func stale(r *Rule, p string, cutoff time.Time) bool {
	if r.AgeDepth > 0 {
		return !diskusage.ActiveShallow(p, cutoff, r.AgeDepth)
	}
	return !diskusage.NewerThan(p, cutoff) && !diskusage.ContainsSocket(p)
}
