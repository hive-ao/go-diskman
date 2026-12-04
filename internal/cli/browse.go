// @author Seok Kyun. Choi.
// @since 2026-12-04
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/output"
	"github.com/syakuis/go-diskman/internal/tui"
)

// checkInteractive rejects -i where its screen cannot run: for an AI caller,
// with JSON output, or without a terminal on stdin and stdout.
func checkInteractive(agent bool, format string, tty bool) error {
	switch {
	case agent:
		return cliutil.Usage(errors.New("-i(대화형 탐색)는 에이전트 모드(--agent)에서 쓸 수 없습니다"))
	case output.Format(format) != output.FormatHuman:
		return cliutil.Usage(errors.New("-i(대화형 탐색)는 --format json과 함께 쓸 수 없습니다"))
	case !tty:
		return cliutil.Usage(errors.New("-i(대화형 탐색)는 터미널(TTY)에서만 실행합니다"))
	}
	return nil
}

// browseExclude loads the exclusions a trash move from -i must honor:
// clean.exclude into env and the stale.exclude list as the result. When
// either cannot be read the exclusions are unknown and nothing may be moved.
func browseExclude(env *cleanup.Env) (*cleanup.Excluder, error) {
	if err := loadExclude(env); err != nil {
		return nil, err
	}
	cfg, err := config.LoadStale(env.ConfigDir)
	if err != nil {
		return nil, err
	}
	ex, err := cleanup.NewExcluder(cfg.Exclude, env.Home)
	if err != nil {
		return nil, fmt.Errorf("%s의 stale.exclude: %w", filepath.Join(env.ConfigDir, config.FileName), err)
	}
	return ex, nil
}

// browse runs the -i screen over the scanned trees and, after it closes,
// prints what was moved to the trash.
func browse(out io.Writer, trees []*diskusage.Node, total int64, st *state) error {
	env := cleanup.DefaultEnv()
	exclude, excludeErr := browseExclude(&env)
	gate := func() error {
		if excludeErr != nil {
			return fmt.Errorf("제외 설정을 읽지 못해 옮기지 않습니다: %w", excludeErr)
		}
		if err := refuseRoot(os.Geteuid()); err != nil {
			return err
		}
		return gateDelete(st.agent, st.cfg, stdinIsTerminal(), nil)
	}

	results, err := tui.Browse(trees, total, tui.BrowseOptions{
		Home: env.Home,
		Blocked: func(path string) string {
			if excludeErr != nil {
				return "제외 설정을 읽지 못함"
			}
			return cleanup.BrowseBlocked(path, exclude, env)
		},
		Trash: func(paths []string) ([]cleanup.Result, error) {
			run, err := trashPicked(paths, exclude, env, gate)
			return run.Results, err
		},
	})
	if err != nil {
		return err
	}
	if len(results) > 0 {
		output.WriteCleanResults(out, results)
	}
	st.noticeVHDX(out, false)
	for _, r := range results {
		if r.Outcome == "error" {
			return &cliutil.Error{Code: cliutil.CodePartial, Message: "일부 항목을 휴지통으로 옮기지 못했습니다"}
		}
	}
	return nil
}

// trashPicked moves the paths picked in -i to the trash, one by one, and
// appends the run to the history. gate decides whether this invocation may
// delete at all; when it refuses nothing is tried and the run is empty. A
// path is only ever moved to the trash — one that cannot be moved stays.
func trashPicked(paths []string, exclude *cleanup.Excluder, env cleanup.Env, gate func() error) (cleanup.Run, error) {
	run := cleanup.Run{Time: time.Now()}
	if err := gate(); err != nil {
		return run, err
	}
	for _, p := range paths {
		res := cleanup.TrashBrowse(p, exclude, env)
		run.Results = append(run.Results, res)
		run.Trashed += res.Trashed
	}
	if err := cleanup.AppendHistory(env, run); err != nil {
		return run, fmt.Errorf("옮기기는 끝났지만 기록을 남기지 못했습니다: %w", err)
	}
	return run, nil
}
