// @author Seok Kyun. Choi.
// @since 2026-10-23
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/output"
	"github.com/syakuis/go-diskman/internal/progress"
	"github.com/syakuis/go-diskman/internal/tui"
)

type cleanOptions struct {
	dryRun   bool
	format   string
	yes      bool
	only     []string
	rules    bool
	discover bool

	stalePaths []string
	staleDays  int
	staleMin   string
	noStale    bool
}

func newCleanCmd(st *state) *cobra.Command {
	var opts cleanOptions

	cmd := &cobra.Command{
		Use:   "clean",
		Short: "지워도 되는 캐시·앱 데이터를 찾아 고른 것만 삭제",
		Long: "규칙 목록으로 지워도 되는 것(safe)과 확인이 필요한 것(review)을 찾아 보여 주고,\n" +
			"터미널 체크리스트에서 고른 것만 영구 삭제한다.\n" +
			"사용자 규칙: ~/.config/diskman/rules.yaml (형식은 docs/design-clean.md)",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runClean(cmd, opts, st)
		},
	}

	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "목록만 출력하고 삭제하지 않음")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "human", "출력 형식: human|json (--yes와 함께면 삭제 결과를 JSON 봉투로)")
	cmd.Flags().BoolVar(&opts.yes, "yes", false, "확인 없이 --only 항목을 삭제 (--only 필수)")
	cmd.Flags().StringSliceVar(&opts.only, "only", nil, "대상 규칙 ID (쉼표로 구분)")
	cmd.Flags().BoolVar(&opts.rules, "rules", false, "병합된 규칙 목록과 출처 출력")
	cmd.Flags().BoolVar(&opts.discover, "discover", false, "규칙에 없는 큰 캐시 디렉토리 나열 (읽기 전용)")
	cmd.Flags().StringArrayVar(&opts.stalePaths, "stale-path", nil, "오래되고 큰 항목을 찾을 경로 (반복 가능, 이번 실행만 config.yaml의 stale.paths를 교체)")
	cmd.Flags().IntVar(&opts.staleDays, "stale-days", 0, "오래되고 큰 항목의 기준 일수 (이번 실행만 stale.older_than을 교체)")
	cmd.Flags().StringVar(&opts.staleMin, "stale-min", "", "오래되고 큰 항목의 최소 크기, 예: 500MB (이번 실행만 stale.min_size를 교체)")
	cmd.Flags().BoolVar(&opts.noStale, "no-stale", false, "오래되고 큰 항목을 찾지 않음")
	return cmd
}

// newProviders builds the external-tool providers (docker and the like);
// tests replace it so they never call real tools.
var newProviders = cleanup.DefaultProviders

// reported marks an error whose envelope is already on stdout, so Execute
// must not print it again.
type reported struct{ error }

func (r reported) Unwrap() error { return r.error }

// runClean runs clean. With --yes --format json every outcome, including a
// refusal before anything is deleted, is one envelope on stdout.
func runClean(cmd *cobra.Command, opts cleanOptions, st *state) error {
	err := cleanCommand(cmd, opts, st)
	if err != nil && opts.yes && opts.format == "json" {
		_ = cliutil.WriteError(cmd.OutOrStdout(), err, st.warnings)
		return reported{err}
	}
	return err
}

func cleanCommand(cmd *cobra.Command, opts cleanOptions, st *state) error {
	if err := refuseRoot(os.Geteuid()); err != nil {
		return err
	}
	if opts.yes && len(opts.only) == 0 {
		return cliutil.Usage(errors.New("--yes는 --only와 함께 써야 합니다"))
	}
	if opts.yes && (opts.dryRun || (opts.format != "human" && opts.format != "json")) {
		return cliutil.Usage(errors.New("--yes는 --dry-run과 함께 쓸 수 없고, --format은 human|json만 됩니다"))
	}
	for _, id := range opts.only {
		if strings.TrimSpace(id) == cleanup.StaleID {
			return cliutil.Usage(errors.New("오래되고 큰 항목(stale)은 --only·--yes로 고르거나 지울 수 없습니다"))
		}
	}
	if opts.yes {
		if err := gateDelete(st.agent, st.cfg, stdinIsTerminal(), opts.only); err != nil {
			return err
		}
	}
	if st.agent {
		opts.dryRun = true
	}
	out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()

	env := cleanup.DefaultEnv()
	// Flags naming a path that may not be registered end the run before
	// anything is scanned.
	sf, err := parseStaleFlags(cmd, opts, env)
	if err != nil {
		return err
	}
	excludeErr := loadExclude(&env)
	if excludeErr != nil {
		st.warn(errOut, "경고: %v\n제외 설정을 읽지 못해 삭제하지 않고 목록만 보여 줍니다.", excludeErr)
		if opts.yes {
			return excludeErr
		}
		opts.dryRun = true
	}
	if timeoutErr := loadCommandTimeout(&env); timeoutErr != nil {
		st.warn(errOut, "경고: %v\n기본 %s를 씁니다.", timeoutErr, cleanup.DefaultCommandTimeout)
	}
	rules, loadErr := cleanup.LoadRules(env)
	if loadErr != nil {
		st.warn(errOut, "경고: %v\n고칠 때까지 삭제하지 않고 기본 규칙으로 목록만 보여 줍니다.", loadErr)
		if opts.yes {
			return loadErr
		}
		opts.dryRun = true
	}
	if opts.rules {
		if st.agent {
			return cliutil.WriteOK(out, output.RuleViews(rules), st.warnings)
		}
		output.WriteRules(out, rules)
		return nil
	}

	showProgress := progress.Enabled(os.Stderr, st.agent)
	providers := newProviders()
	if os.Getenv("DISKMAN_CLEAN_TRACE") != "" {
		env.OnRule = func(id string, d time.Duration, timedOut bool) {
			fmt.Fprintf(errOut, "[trace] rule %s %s timedOut=%v\n", id, d.Round(time.Millisecond), timedOut)
		}
		env.OnPhase = func(name string, d time.Duration, timedOut bool) {
			fmt.Fprintf(errOut, "[trace] phase %s %s timedOut=%v\n", name, d.Round(time.Millisecond), timedOut)
		}
	}
	// --only measures just the chosen rules; --discover still needs them all.
	collectRules := rules
	if len(opts.only) > 0 && !opts.discover {
		picked, err := selectRules(rules, opts.only)
		if err != nil {
			return err
		}
		collectRules = picked
	}
	line := progress.Start(os.Stderr, showProgress, waitLine("후보 찾는 중"))
	items, skipped := cleanup.Collect(collectRules, env, providers)
	lsofStart := time.Now()
	openFiles, lsofErr := cleanup.OpenFiles(env.CommandTimeout)
	if env.OnPhase != nil {
		env.OnPhase("lsof", time.Since(lsofStart), lsofErr != nil)
	}
	inuseStart := time.Now()
	cleanup.MarkInUse(items, openFiles, lsofErr)
	if env.OnPhase != nil {
		env.OnPhase("inuse", time.Since(inuseStart), false)
	}
	line.Stop()
	for _, s := range skipped {
		st.warn(errOut, "건너뜀: %s", s)
	}
	// warnBlocked reports the directories that timed out as one warning and
	// returns them; call it once, after the listing is complete.
	warnBlocked := func() []string {
		blocked := diskusage.Blocked()
		if len(blocked) > 0 {
			st.warn(errOut, "%s", output.BlockedSummary(blocked, env.Home))
		}
		return blocked
	}

	if opts.discover {
		line := progress.Start(os.Stderr, showProgress, waitLine("규칙에 없는 큰 디렉토리 찾는 중"))
		found := cleanup.Discover(env, items)
		line.Stop()
		if cleanup.DiscoverTruncated() {
			st.warn(errOut, "규칙에 없는 큰 디렉토리 찾기가 시간 제한에 걸려 일부만 찾음")
		}
		warnBlocked()
		if st.agent {
			if found == nil {
				found = []cleanup.Discovered{}
			}
			return cliutil.WriteOK(out, found, st.warnings)
		}
		output.WriteDiscovered(out, found, env.Home)
		return nil
	}

	if len(opts.only) > 0 {
		filtered, err := filterByID(items, opts.only)
		if err != nil {
			return err
		}
		items = filtered
	}

	last, _ := cleanup.LastRun(env)
	refilled := cleanup.Refilled(last, items)

	if opts.yes {
		warnBlocked()
		jsonOut := opts.format == "json"
		run, err := deleteItems(out, items, env, providers, showProgress, jsonOut, nil)
		st.noticeVHDX(out, jsonOut)
		if err == nil && jsonOut {
			return cliutil.WriteOK(out, run, st.warnings)
		}
		return err
	}

	// Logs and temp files no rule covers are shown beside the candidates
	// for reference; --only narrows to chosen rules, so they are left out.
	var unruled []cleanup.Discovered
	if len(opts.only) == 0 {
		line := progress.Start(os.Stderr, showProgress, waitLine("규칙에 없는 로그·임시 파일 찾는 중"))
		unruled = cleanup.DiscoverLogsTemp(env, items)
		line.Stop()
		if cleanup.DiscoverTruncated() {
			st.warn(errOut, "규칙에 없는 로그·임시 파일 찾기가 시간 제한에 걸려 일부만 찾음")
		}
	}
	// The stale group is listed in the previews and offered in the checklist,
	// where a chosen item goes to the trash. --only narrows to chosen rules,
	// so it is left out; without the exclusions it is not searched at all.
	interactive := isatty.IsTerminal(os.Stdout.Fd()) && isatty.IsTerminal(os.Stdin.Fd())
	listOnly := st.agent || opts.dryRun || opts.format != "human" || !interactive
	var stale *output.StaleSection
	var staleOpts *cleanup.StaleOptions
	if len(opts.only) == 0 && excludeErr == nil {
		var warning string
		staleOpts, warning = resolveStale(sf, env)
		if warning != "" {
			st.warn(errOut, "경고: %s\n오래되고 큰 항목은 찾지 않습니다.", warning)
		}
		if staleOpts != nil {
			line := progress.Start(os.Stderr, showProgress, waitLine("오래되고 큰 항목 찾는 중"))
			found, skippedRoots := cleanup.CollectStale(*staleOpts, items, env)
			cleanup.MarkStaleInUse(found, openFiles, lsofErr)
			line.Stop()
			for _, s := range skippedRoots {
				st.warn(errOut, "건너뜀: %s", s)
			}
			stale = &output.StaleSection{Items: found, OlderThan: staleOpts.OlderThan, MinSize: staleOpts.MinSize,
				ICloud: cleanup.StaleICloudWarning(staleOpts.Roots, env)}
		}
	}
	blocked := warnBlocked()

	if st.agent {
		st.noticeVHDX(nil, true)
		return cliutil.WriteOK(out, struct {
			output.CleanListData
			HumanCommand string `json:"human_command"`
		}{output.CleanList(items, refilled, unruled, output.BlockedDirs(blocked, env.Home)).WithStale(stale), humanDeleteCommand(safeReadyIDs(items))}, st.warnings)
	}

	if listOnly {
		if err := output.WriteCleanListStale(out, output.Format(opts.format), items, stale, refilled, unruled, blocked, env.Home); err != nil {
			return err
		}
		if output.Format(opts.format) == output.FormatJSON {
			st.noticeVHDX(errOut, false)
		} else {
			st.noticeVHDX(out, false)
		}
		return nil
	}

	selected, ok, err := tui.Select(items, stale, refilled, env.Home, output.UnruledSummary(unruled))
	if err != nil {
		return err
	}
	if !ok || len(selected) == 0 {
		fmt.Fprintln(out, "취소했습니다. 아무것도 지우지 않았습니다.")
		output.WriteManualCommands(out, items)
		output.WriteUnruled(out, unruled, env.Home)
		return nil
	}
	var trash *staleTrash
	if staleOpts != nil {
		trash = &staleTrash{opts: *staleOpts, covered: items, gate: func() error {
			return gateDelete(st.agent, st.cfg, stdinIsTerminal(), nil)
		}}
	}
	_, err = deleteItems(out, selected, env, providers, showProgress, false, trash)
	output.WriteManualCommands(out, items)
	output.WriteUnruled(out, unruled, env.Home)
	st.noticeVHDX(out, false)
	return err
}

// staleFlags are the --stale-* overrides for one run. A nil field keeps the
// value from config.yaml.
type staleFlags struct {
	off       bool
	roots     []string // nil: not given
	olderThan *time.Duration
	minSize   *int64
}

// parseStaleFlags validates the --stale-* flags. A malformed value or a path
// that may not be registered is a usage error.
func parseStaleFlags(cmd *cobra.Command, opts cleanOptions, env cleanup.Env) (staleFlags, error) {
	f := staleFlags{off: opts.noStale}
	if cmd.Flags().Changed("stale-days") {
		if opts.staleDays < 0 {
			return f, cliutil.Usage(errors.New("--stale-days는 0 이상이어야 합니다"))
		}
		d := time.Duration(opts.staleDays) * 24 * time.Hour
		f.olderThan = &d
	}
	if cmd.Flags().Changed("stale-min") {
		n, err := config.ParseSize(opts.staleMin)
		if err != nil {
			return f, cliutil.Usage(fmt.Errorf("--stale-min: %w", err))
		}
		f.minSize = &n
	}
	if len(opts.stalePaths) > 0 {
		var paths []string
		for _, p := range opts.stalePaths {
			if p != "~" && !strings.HasPrefix(p, "~/") {
				abs, err := filepath.Abs(p)
				if err != nil {
					return f, cliutil.Usage(fmt.Errorf("--stale-path %s: %w", p, err))
				}
				p = abs
			}
			paths = append(paths, p)
		}
		roots, err := cleanup.StaleRoots(paths, env)
		if err != nil {
			return f, cliutil.Usage(fmt.Errorf("--stale-path %w", err))
		}
		f.roots = roots
	}
	return f, nil
}

// resolveStale merges the stale section of config.yaml with the flags. It
// returns nil when the stale group is not to be scanned; a non-empty warning
// says the settings could not be used, which locks the stale group only.
func resolveStale(f staleFlags, env cleanup.Env) (*cleanup.StaleOptions, string) {
	if f.off || !cleanup.StaleSupported() {
		// Where there is no stale search the settings are not read either: a
		// fault in them would be warned about on every run for a feature that is
		// not there. (Never taken on macOS and Linux.)
		return nil, ""
	}
	cfg, err := config.LoadStale(env.ConfigDir)
	if err != nil {
		return nil, err.Error()
	}
	if !cfg.Enabled {
		return nil, ""
	}
	file := filepath.Join(env.ConfigDir, config.FileName)
	exclude, err := cleanup.NewExcluder(cfg.Exclude, env.Home)
	if err != nil {
		return nil, fmt.Sprintf("%s의 stale.exclude: %v", file, err)
	}
	roots, err := cleanup.StaleRoots(cfg.Paths, env)
	if err != nil {
		return nil, fmt.Sprintf("%s의 stale.paths: %v", file, err)
	}
	out := &cleanup.StaleOptions{Roots: roots, OlderThan: cfg.OlderThan, MinSize: cfg.MinSize, Exclude: exclude}
	if f.roots != nil {
		out.Roots = f.roots
	}
	if f.olderThan != nil {
		out.OlderThan = *f.olderThan
	}
	if f.minSize != nil {
		out.MinSize = *f.minSize
	}
	return out, ""
}

// filterByID keeps items whose rule ID is in ids; an unknown ID is an error.
// selectRules returns the rules whose ID is in ids, so that Collect measures
// only those. An unknown ID fails with the same error filterByID gives.
func selectRules(rules []cleanup.Rule, ids []string) ([]cleanup.Rule, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[strings.TrimSpace(id)] = false
	}
	var out []cleanup.Rule
	for _, r := range rules {
		if _, ok := want[r.ID]; ok {
			want[r.ID] = true
			out = append(out, r)
		}
	}
	var missing []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if found, ok := want[id]; ok && !found {
			missing = append(missing, id)
			want[id] = true
		}
	}
	if len(missing) > 0 {
		return nil, cliutil.Usage(fmt.Errorf("후보에 없는 규칙 ID: %s", strings.Join(missing, ", ")))
	}
	return out, nil
}

func filterByID(items []cleanup.Item, ids []string) ([]cleanup.Item, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[strings.TrimSpace(id)] = false
	}
	var out []cleanup.Item
	for _, it := range items {
		if _, ok := want[it.Rule.ID]; ok {
			want[it.Rule.ID] = true
			out = append(out, it)
		}
	}
	var missing []string
	for id, found := range want {
		if !found {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		return nil, cliutil.Usage(fmt.Errorf("후보에 없는 규칙 ID: %s", strings.Join(missing, ", ")))
	}
	return out, nil
}

// staleTrash is what moving stale items to the trash needs: the search they
// were collected with and the gate that decides whether this invocation may
// delete at all.
type staleTrash struct {
	opts    cleanup.StaleOptions
	covered []cleanup.Item
	gate    func() error
}

// move sends one stale item to the trash. Without a staleTrash, or when the
// gate refuses, the item is skipped: there is no other way to remove it.
func (s *staleTrash) move(it cleanup.Item, env cleanup.Env) cleanup.Result {
	res := cleanup.Result{ID: it.Rule.ID, Paths: it.Paths, Outcome: "skipped", Reason: cleanup.StaleSkipReason}
	if s == nil {
		return res
	}
	if err := s.gate(); err != nil {
		res.Reason = err.Error()
		return res
	}
	env.Stale = &cleanup.StaleScope{Options: s.opts, Covered: s.covered}
	return cleanup.Delete(it, env, nil)
}

// deleteItems re-checks which items are in use right before deleting,
// deletes the ready ones, prints the results and appends them to history.
// Stale items are never deleted: trash moves them to the trash, and with a
// nil trash they are skipped.
// With showProgress a bar on stderr replaces the per-item "삭제 중" lines.
// With quiet nothing is written to w (the caller emits the run as JSON).
// A result with outcome error makes the returned error a partial one that
// carries the run.
func deleteItems(w io.Writer, items []cleanup.Item, env cleanup.Env, providers map[string]cleanup.Provider, showProgress, quiet bool, trash *staleTrash) (cleanup.Run, error) {
	openFiles, lsofErr := cleanup.OpenFiles(env.CommandTimeout)
	cleanup.MarkInUse(items, openFiles, lsofErr)
	for i := range items {
		if items[i].Rule.Group == cleanup.GroupStale {
			cleanup.MarkStaleInUse(items[i:i+1], openFiles, lsofErr)
		}
	}

	bar := &deleteBar{}
	for _, it := range items {
		if it.Status == cleanup.StatusReady {
			bar.items++
			bar.total += it.Size
		}
	}
	env.OnRemoved = func(n int64) { bar.current.Add(n) }
	line := progress.Start(os.Stderr, showProgress, bar.render)
	defer line.Stop()

	run := cleanup.Run{Time: time.Now()}
	for _, it := range items {
		var res cleanup.Result
		if it.Status == cleanup.StatusManual {
			res = cleanup.Result{ID: it.Rule.ID, Paths: it.Paths, Outcome: "skipped", Reason: cleanup.ManualSkipReason + " — 사람이 직접 실행: " + it.Command}
		} else if it.Status != cleanup.StatusReady {
			res = cleanup.Result{ID: it.Rule.ID, Paths: it.Paths, Outcome: "skipped", Reason: it.Note}
		} else if it.Rule.Group == cleanup.GroupStale {
			if !showProgress && !quiet {
				fmt.Fprintf(w, "  휴지통으로 옮기는 중: %s ...\n", output.Printable(it.Rule.Name))
			}
			bar.begin(it)
			res = trash.move(it, env)
			bar.finish(it)
		} else {
			if !showProgress && !quiet {
				fmt.Fprintf(w, "  삭제 중: %s ...\n", it.Rule.Name)
			}
			bar.begin(it)
			res = cleanup.Delete(it, env, providers)
			bar.finish(it)
		}
		run.Results = append(run.Results, res)
		run.Total += res.Freed
		run.Trashed += res.Trashed
	}
	line.Stop()

	if !quiet {
		output.WriteCleanResults(w, run.Results)
	}
	if err := cleanup.AppendHistory(env, run); err != nil {
		return run, &cliutil.Error{Code: cliutil.CodeFailed, Message: fmt.Sprintf("삭제는 끝났지만 기록을 남기지 못했습니다: %v", err), Data: run}
	}
	for _, r := range run.Results {
		if r.Outcome == "error" {
			return run, &cliutil.Error{Code: cliutil.CodePartial, Message: "일부 항목을 지우지 못했습니다", Data: run}
		}
	}
	return run, nil
}

// refuseRoot rejects running as root: sudo may keep HOME, which would make
// root-owned temp entries candidates and hide the user's open files from lsof.
func refuseRoot(euid int) error {
	if euid == 0 {
		return errors.New("diskman clean은 root(sudo)로 실행할 수 없습니다")
	}
	return nil
}

// gateDelete is the one place that decides whether this invocation may
// delete. Agent mode never may; otherwise delete_requires_tty demands a
// terminal on stdin. The refusal carries the command a person can run in a
// regular terminal.
func gateDelete(agent bool, cfg config.Agent, stdinTTY bool, only []string) error {
	switch {
	case agent:
		return cliutil.Refused("에이전트 모드에서는 삭제하지 않습니다. 사람이 Claude Code 밖의 일반 터미널에서 실행해야 합니다", humanDeleteCommand(only))
	case cfg.DeleteRequiresTTY && !stdinTTY:
		return cliutil.Refused("삭제는 터미널(TTY)에서만 실행합니다. 일반 터미널에서 실행하세요 (config.yaml의 agent.delete_requires_tty)", humanDeleteCommand(only))
	}
	return nil
}

// humanDeleteCommand is the command a person runs in a regular terminal to
// delete ids; without ids it opens the checklist.
func humanDeleteCommand(ids []string) string {
	if len(ids) == 0 {
		return "diskman clean"
	}
	return "diskman clean --yes --only " + shellQuote(strings.Join(ids, ","))
}

// safeReadyIDs lists the rule IDs of safe items that can be deleted now, in
// list order without repeats.
func safeReadyIDs(items []cleanup.Item) []string {
	var ids []string
	seen := map[string]bool{}
	for _, it := range output.SortByGroup(items) {
		if it.Rule.Group == cleanup.GroupSafe && it.Status == cleanup.StatusReady && !seen[it.Rule.ID] {
			seen[it.Rule.ID] = true
			ids = append(ids, it.Rule.ID)
		}
	}
	return ids
}

// loadExclude reads clean.exclude from config.yaml into env. When the
// settings cannot be read the exclusions are unknown, so the caller must not
// delete anything.
func loadExclude(env *cleanup.Env) error {
	c, err := config.LoadClean(env.ConfigDir)
	if err != nil {
		return err
	}
	ex, err := cleanup.NewExcluder(c.Exclude, env.Home)
	if err != nil {
		return fmt.Errorf("%s의 clean.exclude: %w", filepath.Join(env.ConfigDir, config.FileName), err)
	}
	env.Exclude = ex
	return nil
}

// loadCommandTimeout reads clean.command_timeout into env. A malformed
// value keeps the default timeout and is returned for a warning: the limit
// is not a safety guard, so it never blocks the run. A config that cannot be
// read at all is reported by loadExclude, not here.
func loadCommandTimeout(env *cleanup.Env) error {
	c, err := config.LoadClean(env.ConfigDir)
	if err != nil {
		return nil
	}
	d, err := c.Timeout()
	if err != nil {
		return fmt.Errorf("%s의 %w", filepath.Join(env.ConfigDir, config.FileName), err)
	}
	env.CommandTimeout = d
	return nil
}

// waitLine renders a spinner with label and the time spent so far, for
// steps whose amount of work is not known in advance.
func waitLine(label string) progress.Render {
	return func(f progress.Frame) string {
		return fmt.Sprintf("%s %s · %s", f.Spinner, label, progress.Elapsed(f.Elapsed))
	}
}

// deleteBar tracks deletion for the progress bar. Its measure is the listed
// size of the ready items: a finished item counts in full, and the item
// being deleted counts what OnRemoved reported so far, capped at its size,
// so the bar never runs backwards or past 100%.
type deleteBar struct {
	items int
	total int64

	mu        sync.Mutex
	doneItems int
	doneBytes int64
	size      int64  // listed size of the item being deleted
	name      string // its rule name
	current   atomic.Int64
}

func (b *deleteBar) begin(it cleanup.Item) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.size, b.name = it.Size, it.Rule.Name
	b.current.Store(0)
}

func (b *deleteBar) finish(it cleanup.Item) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.doneItems++
	b.doneBytes += it.Size
	b.size, b.name = 0, ""
	b.current.Store(0)
}

func (b *deleteBar) render(f progress.Frame) string {
	b.mu.Lock()
	done := b.doneBytes + min(b.current.Load(), b.size)
	doneItems, name := b.doneItems, b.name
	b.mu.Unlock()
	return fmt.Sprintf("%s %d/%d · %s/%s · %s",
		progress.Bar(done, b.total, 20), doneItems, b.items,
		output.FormatSize(done), output.FormatSize(b.total), name)
}
