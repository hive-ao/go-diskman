// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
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
	found, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}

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
				if !hasMarker(m.appRoot, r.Marker) {
					continue
				}
				app := strings.ReplaceAll(r.App, "{1}", m.capture)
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
	measure(items)
	items = dedupe(items)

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
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Item{}, false
	}
	cutoff := time.Now().Add(-time.Duration(r.OlderThan))
	it := Item{Rule: r, App: app, Status: StatusReady}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if !ownedByMe(p) {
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
func measure(items []Item) {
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
			it.Size = measurePaths(it.Paths)
		}(&items[i])
	}
	wg.Wait()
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
// deleted) twice. Earlier rules win ties.
func dedupe(items []Item) []Item {
	var roots []string
	for _, it := range items {
		roots = append(roots, it.Paths...)
	}
	claimed := map[string]bool{}
	out := items[:0]
	for _, it := range items {
		drop := false
		for _, p := range it.Paths {
			if claimed[p] {
				drop = true
			}
			for _, r := range roots {
				if within(p, r) {
					drop = true
				}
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
		p = fmt.Sprintf("%s (%d개)", filepath.Dir(p), len(it.Paths))
	}
	if home != "" {
		if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
			return "~/" + rest
		}
	}
	return p
}

// Discovered is a large cache-like directory no rule covers yet.
type Discovered struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// discoverMinSize is the smallest directory Discover reports.
const discoverMinSize = 100 << 20

// Discover lists cache-like directories of at least 100MB that none of
// items covers: direct children of ~/Library/Caches and ~/.cache, and
// directories named *Cache* directly under an app's Application Support
// folder. It is read-only and meant to find the next rules to write.
func Discover(env Env, items []Item) []Discovered {
	var candidates []string
	for _, pattern := range []string{
		"~/Library/Caches/*",
		"~/.cache/*",
		"~/Library/Application Support/*/*Cache*",
	} {
		for _, m := range expand(pattern, env) {
			if info, err := os.Lstat(m.path); err == nil && info.IsDir() {
				candidates = append(candidates, m.path)
			}
		}
	}

	var covered []string
	for _, it := range items {
		covered = append(covered, it.Paths...)
	}

	var out []Discovered
	for _, c := range candidates {
		skip := false
		for _, p := range covered {
			if c == p || within(c, p) || within(p, c) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if size := measurePaths([]string{c}); size >= discoverMinSize {
			out = append(out, Discovered{Path: c, Size: size})
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Size > out[b].Size })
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
		if it.App == "" || it.Rule.Provider != "" || it.Rule.OlderThan > 0 {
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
