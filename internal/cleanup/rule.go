// @author Seok Kyun. Choi.
// @since 2026-10-23

// Package cleanup finds disk space that is safe (or probably safe) to
// reclaim, using a rule catalog, and deletes only what the caller selects.
// The rule format and safety model are described in docs/design-clean.md.
package cleanup

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Group says how confident a rule is that its targets can be deleted.
type Group string

const (
	// GroupSafe targets are regenerated automatically and hold no user data.
	GroupSafe Group = "safe"
	// GroupReview targets are probably deletable but need a human decision.
	GroupReview Group = "review"
	// GroupManual marks rules with action: manual. The loader assigns it; a
	// rule file does not write it.
	GroupManual Group = "manual"
)

// Action says how a rule's targets are deleted.
type Action string

const (
	// ActionContents deletes everything inside the target directory but keeps the directory.
	ActionContents Action = "contents"
	// ActionRemove deletes the target path itself.
	ActionRemove Action = "remove"
	// ActionCommand runs Rule.Command; Paths are used only to measure size.
	ActionCommand Action = "command"
	// ActionFiles deletes the files under Paths whose name matches
	// Rule.NameGlob and whose own mtime is older than Rule.OlderThan.
	// Directories are never deleted.
	ActionFiles Action = "files"
	// ActionManual never deletes. It measures Paths (only the files matching
	// NameGlob when set) and hands the person Rule.ManualCommand to run
	// themselves, for areas that need sudo. diskman neither runs the command
	// nor offers the item for selection.
	ActionManual Action = "manual"
)

// Rule is one entry of the rule catalog. YAML keys match docs/design-clean.md.
type Rule struct {
	ID        string   `yaml:"id"`
	Name      string   `yaml:"name"`
	Group     Group    `yaml:"group"`
	Paths     []string `yaml:"paths"`
	Action    Action   `yaml:"action"`
	Reason    string   `yaml:"reason"`
	Regen     string   `yaml:"regen"`
	Command   []string `yaml:"command"`
	Requires  string   `yaml:"requires"`
	App       string   `yaml:"app"`
	OlderThan Duration `yaml:"older_than"`
	// AgeDepth limits the older_than judgement (newest mtime, unix sockets)
	// to the entry and its descendants down to this many levels. Zero judges
	// the whole subtree. Use it for entries that hold huge trees whose
	// directories change whenever anything inside does (app bundle copies).
	AgeDepth int `yaml:"age_depth"`
	// KeepLatest, with action: remove, keeps the N direct entries of each
	// path whose own mtime is newest and makes the rest candidates ("keep the
	// current version, drop the old ones"). Zero disables it. It combines with
	// older_than (an entry must also be stale). The newest entries are
	// recomputed right before deletion, and in-use entries are dropped like
	// older_than entries.
	KeepLatest int `yaml:"keep_latest"`
	// CloneShared marks entries that are APFS clones of one another: they
	// share blocks, so summing their sizes overstates what deleting frees by
	// orders of magnitude. The displayed size is that of one entry.
	CloneShared bool `yaml:"clone_shared"`
	// KeepNested keeps the item in the list even when its paths lie inside
	// another item's path. Use it for a partial choice (stale files of a
	// cache) next to the whole-cache rule. Such an item never absorbs or is
	// absorbed by the enclosing item; Item.Overlaps marks it so totals skip it.
	KeepNested bool `yaml:"keep_nested"`
	// NameGlob lists file-name patterns (* ? [...]) for action: files and
	// action: manual (which then measures only the matching files below Paths).
	NameGlob []string `yaml:"name_glob"`
	// ManualCommand is the shell command a person runs themselves, for
	// action: manual. It is shown, never executed.
	ManualCommand string   `yaml:"manual_command"`
	Marker        []string `yaml:"marker"`
	// Estimate is "max" when a command may reclaim less than the measured size.
	Estimate string `yaml:"estimate"`
	Provider string `yaml:"provider"`
	OS       string `yaml:"os"`
	Disabled bool   `yaml:"disabled"`

	// Source is "builtin" or "user"; set by the loader.
	Source string `yaml:"-"`
}

// perEntry reports whether the rule judges each direct entry of its paths
// on its own (older_than or keep_latest) instead of the path as a whole.
func (r *Rule) perEntry() bool { return r.OlderThan > 0 || r.KeepLatest > 0 }

// Duration is a time.Duration that also accepts a day suffix ("7d") in YAML.
type Duration time.Duration

// UnmarshalYAML parses values such as "7d", "12h" or "30m".
func (d *Duration) UnmarshalYAML(node *yaml.Node) error {
	v, err := parseDuration(node.Value)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func parseDuration(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil {
			return 0, fmt.Errorf("잘못된 기간: %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("잘못된 기간: %q", s)
	}
	return v, nil
}

// Env holds the directories cleanup works against. Tests point these at a
// temp directory so the real home is never touched.
type Env struct {
	Home   string
	TmpDir string // system temp root, e.g. /private/tmp
	// UserXDir is the per-user "X" folder next to $TMPDIR on macOS
	// (/private/var/folders/<..>/<..>/X); empty when it cannot be determined.
	// Rule paths reach it with the "$USER_X_DIR" prefix, and the safety guard
	// allows deletions below it (never the folder itself).
	UserXDir string
	// LocalAppData is %LOCALAPPDATA% and SystemRoot is %SystemRoot% on Windows.
	// Rule paths reach them with the "$LOCALAPPDATA" and "$SYSTEMROOT" prefixes
	// ("$TEMP" reaches TmpDir); on other systems both are empty.
	LocalAppData string
	SystemRoot   string
	ConfigDir    string // holds the user rule file rules.yaml
	StateDir     string // holds clean-history.jsonl
	// Exclude lists paths clean must never list, measure or delete; nil excludes nothing.
	Exclude *Excluder
	// CommandTimeout bounds each external command of the listing step
	// (`docker system df`, `lsof`); zero means DefaultCommandTimeout.
	CommandTimeout time.Duration
	// CollectBudget bounds the whole Collect call; zero means
	// DefaultCollectBudget. Rules still running at the deadline are skipped.
	CollectBudget time.Duration
	// OnRule, when set, is called once per rule with how long Collect waited
	// for it (the budget when timedOut), for finding slow rules.
	OnRule func(id string, d time.Duration, timedOut bool)
	// OnPhase, when set, is called with how long a stage outside any one rule
	// took ("measure" for size calculation), for finding where time goes.
	OnPhase func(name string, d time.Duration, timedOut bool)
	// OnRemoved, when set, is called with the disk usage of each file or
	// link right after Delete removes it, so a caller can show progress
	// within one item. Command and provider items do not report through it.
	OnRemoved func(bytes int64)
	// Trasher moves stale items to the trash; nil means the trash of this
	// operating system. Tests replace it so the real trash is never touched.
	Trasher Trasher
	// Stale is the search the stale items of this run were collected with.
	// Without it Delete skips stale items: they cannot be re-judged.
	Stale *StaleScope
}

// DefaultEnv returns the Env for the current user, honoring
// XDG_CONFIG_HOME and XDG_STATE_HOME.
func DefaultEnv() Env {
	home, _ := os.UserHomeDir()
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		config = filepath.Join(home, ".config")
	}
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	env := Env{
		Home:      home,
		ConfigDir: filepath.Join(config, "diskman"),
		StateDir:  filepath.Join(state, "diskman"),
	}
	platformEnv(&env)
	return env
}

// userXDir returns the user's "X" folder: the sibling of the per-user temp
// folder reported by `getconf DARWIN_USER_TEMP_DIR` (not $TMPDIR, which a
// process may override). Empty on platforms without it.
func userXDir() string {
	out, err := runLimited(DefaultCommandTimeout, "getconf", "DARWIN_USER_TEMP_DIR")
	if err != nil {
		return ""
	}
	t := strings.TrimSpace(string(out))
	if !filepath.IsAbs(t) {
		return ""
	}
	x := filepath.Join(filepath.Dir(filepath.Clean(t)), "X")
	if info, err := os.Stat(x); err != nil || !info.IsDir() {
		return ""
	}
	return realPath(x)
}

// userXPrefix is the rule-path prefix that stands for Env.UserXDir.
const userXPrefix = "$USER_X_DIR"

// The rule-path prefixes of the Windows folders: Env.LocalAppData, Env.TmpDir
// and Env.SystemRoot.
const (
	localAppDataPrefix = "$LOCALAPPDATA"
	tempPrefix         = "$TEMP"
	systemRootPrefix   = "$SYSTEMROOT"
)

// cutVarPrefix cuts a "$NAME" prefix off p when it names a whole path
// component, so "$TEMP/x" matches "$TEMP" but "$TEMPLATES/x" does not.
func cutVarPrefix(p, prefix string) (rest string, ok bool) {
	rest, ok = strings.CutPrefix(p, prefix)
	if !ok || (rest != "" && rest[0] != '/' && rest[0] != filepath.Separator) {
		return "", false
	}
	return rest, true
}

// expandHome replaces a leading "~" with env.Home and a leading
// "$USER_X_DIR" with env.UserXDir (no match when it is unknown). A leading
// "$LOCALAPPDATA", "$TEMP" or "$SYSTEMROOT" is replaced the same way with the
// Windows folder of that name — but only where there are Windows folders: on
// Windows, or when Env carries LocalAppData (the tests run the Windows
// catalog on every system). Elsewhere such a path stays the literal path it
// always was.
func (env Env) expandHome(p string) string {
	if rest, ok := strings.CutPrefix(p, userXPrefix); ok {
		if env.UserXDir == "" {
			return filepath.Join("/nonexistent-user-x-dir", rest)
		}
		return filepath.Join(env.UserXDir, rest)
	}
	if env.LocalAppData != "" || runtime.GOOS == "windows" {
		for _, v := range []struct{ prefix, dir string }{
			{localAppDataPrefix, env.LocalAppData}, {tempPrefix, env.TmpDir}, {systemRootPrefix, env.SystemRoot},
		} {
			if rest, ok := cutVarPrefix(p, v.prefix); ok {
				if v.dir == "" {
					return filepath.Join("/nonexistent-env-dir", rest)
				}
				return filepath.Join(v.dir, rest)
			}
		}
	}
	if p == "~" {
		return env.Home
	}
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		return filepath.Join(env.Home, rest)
	}
	return p
}
