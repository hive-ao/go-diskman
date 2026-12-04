// @author Seok Kyun. Choi.
// @since 2026-12-04
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/output"
	"github.com/syakuis/go-diskman/internal/progress"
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

// browseScan is how one -i invocation scans and where it keeps the result.
type browseScan struct {
	// roots are the paths to scan: absolute, clean, in the order given.
	roots       []string
	topN        int
	concurrency int
	// file is the snapshot of this set of paths; "" when there is no cache
	// folder, and then nothing is read or saved.
	file string
}

// snapshotDir is the folder -i keeps its saved scans in, "" when the user has
// no cache folder.
func snapshotDir() string {
	cache, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(cache, "diskman")
}

func newBrowseScan(dir string, roots []string, opts rootOptions) browseScan {
	b := browseScan{roots: roots, topN: opts.topN, concurrency: opts.concurrency}
	if dir != "" {
		b.file = filepath.Join(dir, diskusage.SnapshotName(roots, opts.topN))
	}
	return b
}

func (b browseScan) treeOptions(prog *diskusage.Progress) diskusage.TreeOptions {
	return diskusage.TreeOptions{TopN: b.topN, Concurrency: b.concurrency, Progress: prog, Browse: true}
}

// all scans every root, as the first run and R do.
func (b browseScan) all(prog *diskusage.Progress) (*diskusage.Snapshot, error) {
	trees, totals, err := scanPaths(b.roots, b.treeOptions(prog))
	if err != nil {
		return nil, err
	}
	return &diskusage.Snapshot{ScannedAt: time.Now(), Roots: b.roots, TopN: b.topN, Total: totals.Total, Trees: trees}, nil
}

// dir scans one folder again, as r does. Shared sizes are resolved within
// the folder only: what it shares with the rest was recorded by the full scan
// and is not kept. root says the folder is a scanned path, whose hidden space
// is then measured as well.
func (b browseScan) dir(path string, root bool) (*diskusage.Node, error) {
	opts := b.treeOptions(nil)
	opts.Links = diskusage.NewLinks()
	tree, err := diskusage.BuildTree(path, opts)
	if err != nil {
		return nil, fmt.Errorf("스캔 실패: %s (%w)", path, err)
	}
	totals := diskusage.Resolve([]*diskusage.Node{tree}, opts.Links)
	if root {
		diskusage.MeasureHidden(tree, totals.Unique[0])
	}
	return tree, nil
}

// open returns the scan to show: the saved one when there is a usable one
// and rescan is off, otherwise a fresh one from scan, which is saved before
// it is returned. A snapshot that cannot be read is not an error — the paths
// are scanned again — and one that cannot be written is only reported on warn.
func (b browseScan) open(rescan bool, scan func() (*diskusage.Snapshot, error), warn io.Writer) (snap *diskusage.Snapshot, saved bool, err error) {
	if !rescan && b.file != "" {
		if snap, err := diskusage.LoadSnapshot(b.file, b.roots, b.topN); err == nil {
			return snap, true, nil
		}
	}
	snap, err = scan()
	if err != nil {
		return nil, false, err
	}
	b.save(snap, warn)
	return snap, false, nil
}

// save writes the snapshot; a failure costs the next -i a scan and no more,
// so it is reported on warn and otherwise ignored.
func (b browseScan) save(snap *diskusage.Snapshot, warn io.Writer) {
	if b.file == "" {
		return
	}
	if err := diskusage.SaveSnapshot(b.file, snap); err != nil {
		fmt.Fprintf(warn, "스캔 결과를 저장하지 못했습니다(다음 -i는 새로 스캔합니다): %v\n", err)
	}
}

// saveClosed writes the snapshot again when the screen changed the trees.
func (b browseScan) saveClosed(res tui.BrowseResult, warn io.Writer) {
	if !res.Changed {
		return
	}
	b.save(&diskusage.Snapshot{
		ScannedAt: res.ScannedAt, Rescans: res.Rescans, SharedPartial: res.SharedPartial,
		Roots: b.roots, TopN: b.topN, Total: res.Total, Trees: res.Trees,
	}, warn)
}

// runBrowse is `diskman -i`: show the saved scan of paths or scan them, then
// open the screen.
func runBrowse(cmd *cobra.Command, paths []string, opts rootOptions, st *state) error {
	b := newBrowseScan(snapshotDir(), paths, opts)

	// One status line for both steps: reading the snapshot, then scanning.
	prog := &diskusage.Progress{}
	var scanning atomic.Bool
	scan := scanLine(prog)
	line := progress.Start(os.Stderr, progress.Enabled(os.Stderr, st.agent), func(f progress.Frame) string {
		if scanning.Load() {
			return scan(f)
		}
		return fmt.Sprintf("%s 저장해 둔 스캔 결과 읽는 중 · %s", f.Spinner, progress.Elapsed(f.Elapsed))
	})
	defer line.Stop()

	snap, saved, err := b.open(opts.rescan, func() (*diskusage.Snapshot, error) {
		scanning.Store(true)
		return b.all(prog)
	}, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	line.Stop()
	return browse(cmd.OutOrStdout(), cmd.ErrOrStderr(), snap, saved, b, st)
}

// browse runs the -i screen over a scan and, after it closes, saves the scan
// again if the screen changed it and prints what was moved to the trash.
// saved says the scan was read from a snapshot rather than made for this run.
func browse(out, warn io.Writer, snap *diskusage.Snapshot, saved bool, b browseScan, st *state) error {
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

	res, err := tui.Browse(snap.Trees, snap.Total, tui.BrowseOptions{
		ScannedAt:     snap.ScannedAt,
		Rescans:       snap.Rescans,
		SharedPartial: snap.SharedPartial,
		FromSnapshot:  saved,
		RescanAll: func() ([]*diskusage.Node, int64, error) {
			fresh, err := b.all(nil)
			if err != nil {
				return nil, 0, err
			}
			return fresh.Trees, fresh.Total, nil
		},
		RescanDir: b.dir,
		Home:      env.Home,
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
	b.saveClosed(res, warn)
	results := res.Results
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
