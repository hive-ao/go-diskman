// @author Seok Kyun. Choi.
// @since 2026-09-07

// Package cli wires diskman's command tree: a single root command that
// scans one or more paths and prints where their disk usage is
// concentrated.
package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/output"
	"github.com/syakuis/go-diskman/internal/progress"
)

type rootOptions struct {
	depth       int
	threshold   float64
	topN        int
	concurrency int
	format      string
	noVolume    bool
	interactive bool
	rescan      bool
}

// NewRootCmd builds diskman's command tree.
func NewRootCmd() *cobra.Command {
	cmd, _ := newRoot()
	return cmd
}

func newRoot() (*cobra.Command, *state) {
	var opts rootOptions
	var agent bool
	st := &state{}

	cmd := &cobra.Command{
		Use:   "diskman [paths...]",
		Short: "디스크 사용량을 크기순 트리로 분석",
		Long: "지정한 경로들을 스캔해 용량을 많이 차지하는 하위 디렉토리를 크기순 트리로 보여준다.\n" +
			"경로를 생략하면 현재 디렉토리를 스캔한다.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		PersistentPreRun: func(*cobra.Command, []string) {
			st.resolve(agent)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd, args, opts, st)
		},
	}
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return cliutil.Usage(err) })
	cmd.PersistentFlags().BoolVar(&agent, "agent", false, "AI 호출용: 항상 JSON 봉투로 출력하고 프롬프트·TUI·삭제를 하지 않음")

	cmd.Flags().IntVarP(&opts.depth, "depth", "d", 4, "최대 탐색 깊이")
	cmd.Flags().Float64VarP(&opts.threshold, "threshold", "t", 0.05, "부모 대비 이 비율(0~1) 이상인 항목만 펼침")
	cmd.Flags().IntVarP(&opts.topN, "top", "n", 10, "레벨당 최대 표시 개수 (0 = 무제한)")
	cmd.Flags().IntVarP(&opts.concurrency, "concurrency", "c", 0, "병렬 스캔 워커 수 (0 = 자동)")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "human", "출력 형식: human|json")
	cmd.Flags().BoolVar(&opts.noVolume, "no-volume", false, "전체 볼륨(df) 요약 생략")
	cmd.Flags().BoolVarP(&opts.interactive, "interactive", "i", false, "대화형 탐색: 폴더를 드나들며 보고, 담은 것을 휴지통으로 옮김 (터미널 전용)")
	cmd.Flags().BoolVar(&opts.rescan, "rescan", false, "-i와 함께: 저장해 둔 스캔 결과를 건너뛰고 새로 스캔")

	cmd.AddCommand(newCleanCmd(st))
	cmd.AddCommand(newMemCmd(st))
	return cmd, st
}

// Execute runs the root command and returns a process exit code. In agent
// mode a failure is a JSON envelope on stdout instead of a line on stderr.
func Execute() int {
	enableConsoleColors()
	cmd, st := newRoot()
	err := cmd.Execute()
	if err == nil {
		return cliutil.ExitOK
	}
	if !st.resolved {
		st.resolve(hasAgentFlag(os.Args[1:]))
	}
	if _, done := errors.AsType[reported](err); done {
		// envelope already written by the command
	} else if st.agent {
		_ = cliutil.WriteError(os.Stdout, err, st.warnings)
	} else {
		fmt.Fprintln(os.Stderr, "오류:", err)
	}
	return cliutil.ExitCode(err)
}

func run(cmd *cobra.Command, args []string, opts rootOptions, st *state) error {
	if len(args) == 0 {
		args = []string{"."}
	}

	if opts.rescan && !opts.interactive {
		return cliutil.Usage(errors.New("--rescan은 -i(대화형 탐색)와 함께만 씁니다"))
	}
	if opts.interactive {
		tty := isatty.IsTerminal(os.Stdin.Fd()) && isatty.IsTerminal(os.Stdout.Fd())
		if err := checkInteractive(st.agent, opts.format, tty); err != nil {
			return err
		}
	}
	// After the flag checks, so a wrong flag is reported as that on every system.
	if err := scanSupported(); err != nil {
		return err
	}

	paths := make([]string, len(args))
	for i, arg := range args {
		path, err := filepath.Abs(arg)
		if err != nil {
			return fmt.Errorf("경로를 확인할 수 없습니다: %s (%w)", arg, err)
		}
		paths[i] = path
	}

	if opts.interactive {
		return runBrowse(cmd, paths, opts, st)
	}

	treeOpts := diskusage.TreeOptions{
		MaxDepth:    opts.depth,
		Threshold:   opts.threshold,
		TopN:        opts.topN,
		Concurrency: opts.concurrency,
		Progress:    &diskusage.Progress{},
	}
	line := progress.Start(os.Stderr, progress.Enabled(os.Stderr, st.agent), scanLine(treeOpts.Progress))
	defer line.Stop()

	volumes := map[string]diskusage.VolumeInfo{}
	var volumeOrder []string
	if !opts.noVolume {
		for _, path := range paths {
			if v, err := diskusage.Volume(path); err == nil {
				if _, seen := volumes[v.Mount]; !seen {
					volumeOrder = append(volumeOrder, v.Mount)
					volumes[v.Mount] = v
				}
			}
		}
	}

	trees, totals, err := scanPaths(paths, treeOpts)
	if err != nil {
		return err
	}

	line.Stop()

	volumeList := make([]diskusage.VolumeInfo, 0, len(volumes))
	for _, m := range volumeOrder {
		volumeList = append(volumeList, volumes[m])
	}

	result := output.Result{Volumes: volumeList, Trees: trees, Total: totals.Total, Unique: totals.Unique}
	if st.agent {
		st.noticeVHDX(nil, true)
		return cliutil.WriteOK(cmd.OutOrStdout(), result, st.warnings)
	}
	if err := output.Write(cmd.OutOrStdout(), output.Format(opts.format), result); err != nil {
		return err
	}
	if output.Format(opts.format) == output.FormatJSON {
		st.noticeVHDX(cmd.ErrOrStderr(), false)
	} else {
		st.noticeVHDX(cmd.OutOrStdout(), false)
	}
	return nil
}

// scanPaths scans every path with opts and then works out what needs all of
// them scanned first — shared sizes and hidden space: a hard link may span
// two paths. opts.Links is replaced with a fresh recorder for this scan.
func scanPaths(paths []string, opts diskusage.TreeOptions) ([]*diskusage.Node, diskusage.Totals, error) {
	opts.Links = diskusage.NewLinks()
	trees := make([]*diskusage.Node, 0, len(paths))
	for _, path := range paths {
		tree, err := diskusage.BuildTree(path, opts)
		if err != nil {
			return nil, diskusage.Totals{}, fmt.Errorf("스캔 실패: %s (%w)", path, err)
		}
		trees = append(trees, tree)
	}
	totals := diskusage.Resolve(trees, opts.Links)
	for i, tree := range trees {
		diskusage.MeasureHidden(tree, totals.Unique[i])
	}
	return trees, totals, nil
}

// scanLine renders the status line shown while BuildTree runs, e.g.
// "⠋ 스캔 중 128,402개 · 41.2GB · 12s · ~/Library/Caches/...".
func scanLine(p *diskusage.Progress) progress.Render {
	return func(f progress.Frame) string {
		prefix := fmt.Sprintf("%s 스캔 중 %s개 · %s · %s · ",
			f.Spinner, progress.Count(p.Files()), output.FormatSize(p.Bytes()), progress.Elapsed(f.Elapsed))
		return progress.WithPath(prefix, p.Dir(), f.Width)
	}
}
