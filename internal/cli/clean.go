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
	"time"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
	"github.com/syakuis/go-diskman/internal/output"
	"github.com/syakuis/go-diskman/internal/tui"
)

type cleanOptions struct {
	dryRun   bool
	format   string
	yes      bool
	only     []string
	rules    bool
	discover bool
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
	cmd.Flags().StringVarP(&opts.format, "format", "f", "human", "목록 출력 형식: human|json (삭제하지 않음)")
	cmd.Flags().BoolVar(&opts.yes, "yes", false, "확인 없이 --only 항목을 삭제 (--only 필수)")
	cmd.Flags().StringSliceVar(&opts.only, "only", nil, "대상 규칙 ID (쉼표로 구분)")
	cmd.Flags().BoolVar(&opts.rules, "rules", false, "병합된 규칙 목록과 출처 출력")
	cmd.Flags().BoolVar(&opts.discover, "discover", false, "규칙에 없는 큰 캐시 디렉토리 나열 (읽기 전용)")
	return cmd
}

func runClean(cmd *cobra.Command, opts cleanOptions, st *state) error {
	if err := refuseRoot(os.Geteuid()); err != nil {
		return err
	}
	if opts.yes && len(opts.only) == 0 {
		return errors.New("--yes는 --only와 함께 써야 합니다")
	}
	if opts.yes && (opts.dryRun || opts.format != "human") {
		return errors.New("--yes는 --dry-run·--format과 함께 쓸 수 없습니다")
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
	if excludeErr := loadExclude(&env); excludeErr != nil {
		st.warn(errOut, "경고: %v\n제외 설정을 읽지 못해 삭제하지 않고 목록만 보여 줍니다.", excludeErr)
		if opts.yes {
			return excludeErr
		}
		opts.dryRun = true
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

	providers := cleanup.DefaultProviders()
	items, skipped := cleanup.Collect(rules, env, providers)
	for _, s := range skipped {
		st.warn(errOut, "건너뜀: %s", s)
	}
	openFiles, lsofErr := cleanup.OpenFiles()
	cleanup.MarkInUse(items, openFiles, lsofErr)

	if opts.discover {
		found := cleanup.Discover(env, items)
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
		return deleteItems(out, items, env, providers)
	}

	if st.agent {
		return cliutil.WriteOK(out, struct {
			output.CleanListData
			HumanCommand string `json:"human_command"`
		}{output.CleanList(items, refilled), humanDeleteCommand(safeReadyIDs(items))}, st.warnings)
	}

	interactive := isatty.IsTerminal(os.Stdout.Fd()) && isatty.IsTerminal(os.Stdin.Fd())
	if opts.dryRun || opts.format != "human" || !interactive {
		return output.WriteCleanList(out, output.Format(opts.format), items, refilled, env.Home)
	}

	selected, ok, err := tui.Select(items, refilled, env.Home)
	if err != nil {
		return err
	}
	if !ok || len(selected) == 0 {
		fmt.Fprintln(out, "취소했습니다. 아무것도 지우지 않았습니다.")
		return nil
	}
	return deleteItems(out, selected, env, providers)
}

// filterByID keeps items whose rule ID is in ids; an unknown ID is an error.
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
		return nil, fmt.Errorf("후보에 없는 규칙 ID: %s", strings.Join(missing, ", "))
	}
	return out, nil
}

// deleteItems re-checks which items are in use right before deleting,
// deletes the ready ones, prints the results and appends them to history.
func deleteItems(w io.Writer, items []cleanup.Item, env cleanup.Env, providers map[string]cleanup.Provider) error {
	openFiles, lsofErr := cleanup.OpenFiles()
	cleanup.MarkInUse(items, openFiles, lsofErr)

	run := cleanup.Run{Time: time.Now()}
	for _, it := range items {
		var res cleanup.Result
		if it.Status != cleanup.StatusReady {
			res = cleanup.Result{ID: it.Rule.ID, Paths: it.Paths, Outcome: "skipped", Reason: it.Note}
		} else {
			fmt.Fprintf(w, "  삭제 중: %s ...\n", it.Rule.Name)
			res = cleanup.Delete(it, env, providers)
		}
		run.Results = append(run.Results, res)
		run.Total += res.Freed
	}

	output.WriteCleanResults(w, run.Results)
	if err := cleanup.AppendHistory(env, run); err != nil {
		return fmt.Errorf("삭제는 끝났지만 기록을 남기지 못했습니다: %w", err)
	}
	return nil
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
