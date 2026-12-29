// @author Seok Kyun. Choi.
// @since 2026-10-26
package cleanup

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Excluder decides which paths clean must never list, measure or delete.
// It is built from the user's clean.exclude patterns (docs/design-clean.md
// 「제외」). A nil *Excluder excludes nothing.
//
// Pattern forms:
//
//   - a name without "/" (".git", "*.keep", "Docker") matches any path
//     component, so every folder or file with that name is excluded together
//     with everything beneath it;
//   - a path starting with "/" or "~" matches that path (excluding
//     everything beneath it); "**" stands for any number of components and
//     "*" "?" "[...]" never cross a "/";
//   - "**/name/..." is shorthand for "/**/name/...".
type Excluder struct {
	home  string
	names []string
	paths [][]string
}

// NewExcluder validates patterns and builds an Excluder. home expands "~".
func NewExcluder(patterns []string, home string) (*Excluder, error) {
	e := &Excluder{home: canonPath(realPath(home))}
	for _, raw := range patterns {
		p := strings.TrimSpace(raw)
		if p == "" {
			return nil, fmt.Errorf("빈 제외 패턴")
		}
		p = tildeSlash(p)
		if p == "~" || strings.HasPrefix(p, "~/") {
			p = home + strings.TrimPrefix(p, "~")
		}
		p = patternPath(p)
		if err := checkPattern(raw, p); err != nil {
			return nil, fmt.Errorf("제외 패턴 %q: %w", raw, err)
		}
		switch {
		case !strings.Contains(strings.TrimRight(p, "/"), "/") && !strings.HasPrefix(p, "/"):
			name := strings.TrimRight(p, "/")
			if _, err := filepath.Match(name, ""); err != nil {
				return nil, fmt.Errorf("제외 패턴 %q: %w", raw, err)
			}
			e.names = append(e.names, name)
		case strings.HasPrefix(p, "/") || strings.HasPrefix(p, "**/"):
			if !strings.HasPrefix(p, "/") {
				p = "/" + p
			}
			segs := splitPath(p)
			for _, s := range segs {
				if _, err := filepath.Match(s, ""); err != nil {
					return nil, fmt.Errorf("제외 패턴 %q: %w", raw, err)
				}
			}
			e.paths = append(e.paths, segs)
			// A candidate path may be a symlink-resolved one (macOS
			// /var → /private/var), so the resolved form of the pattern's
			// literal prefix is registered as well.
			if rs := resolvedPatternSegs(segs); rs != nil {
				e.paths = append(e.paths, rs)
			}
		default:
			return nil, fmt.Errorf("제외 패턴 %q: 경로는 /, ~, **/ 중 하나로 시작해야 함 (이름만 쓰면 어느 위치든 매칭)", raw)
		}
	}
	return e, nil
}

// Empty reports whether e excludes nothing.
func (e *Excluder) Empty() bool { return e == nil || (len(e.names) == 0 && len(e.paths) == 0) }

// Match reports whether path, or any directory above it, is excluded. Both
// the path as given and its symlink-resolved form are checked.
func (e *Excluder) Match(path string) bool {
	if e.Empty() {
		return false
	}
	path = filepath.Clean(path)
	if e.match(path) {
		return true
	}
	if real := realPath(path); real != path {
		return e.match(real)
	}
	return false
}

func (e *Excluder) match(path string) bool {
	path = canonPath(path)
	segs := splitPath(path)
	for i := 1; i <= len(segs); i++ {
		for _, pat := range e.paths {
			if matchSegs(pat, segs[:i]) {
				return true
			}
		}
	}
	// Names are checked below the home directory so "Users" or the user's
	// own account name cannot exclude everything.
	named := segs
	if rest, ok := strings.CutPrefix(path, e.home+"/"); ok {
		named = splitPath(rest)
	}
	for _, seg := range named {
		for _, name := range e.names {
			if ok, _ := filepath.Match(name, seg); ok {
				return true
			}
		}
	}
	return false
}

// resolvedPatternSegs returns the pattern with the symlink-resolved form of
// its leading glob-free components, or nil when that equals the pattern.
func resolvedPatternSegs(segs []string) []string {
	n := 0
	for n < len(segs) && !strings.ContainsAny(segs[n], "*?[\\") {
		n++
	}
	if n == 0 {
		return nil
	}
	prefix := fsPrefix(segs[:n])
	real := realPath(prefix)
	if canonPath(real) == canonPath(prefix) {
		return nil
	}
	out := append(splitPath(canonPath(real)), segs[n:]...)
	return out
}

func splitPath(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// matchSegs matches pattern segments against path segments; "**" matches
// zero or more whole segments.
func matchSegs(pat, segs []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for len(pat) > 1 && pat[1] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 1 {
				return true
			}
			for i := 0; i <= len(segs); i++ {
				if matchSegs(pat[1:], segs[i:]) {
					return true
				}
			}
			return false
		}
		if len(segs) == 0 {
			return false
		}
		if ok, _ := filepath.Match(pat[0], segs[0]); !ok {
			return false
		}
		pat, segs = pat[1:], segs[1:]
	}
	return len(segs) == 0
}
