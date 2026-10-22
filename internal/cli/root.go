// @author Seok Kyun. Choi.
// @since 2026-09-07

// Package cli wires diskman's command tree: a single root command that
// scans one or more paths and prints where their disk usage is
// concentrated.
package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/output"
)

type rootOptions struct {
	depth       int
	threshold   float64
	topN        int
	concurrency int
	format      string
	noVolume    bool
}

// NewRootCmd builds diskman's command tree.
func NewRootCmd() *cobra.Command {
	var opts rootOptions

	cmd := &cobra.Command{
		Use:   "diskman [paths...]",
		Short: "디스크 사용량을 크기순 트리로 분석",
		Long: "지정한 경로들을 스캔해 용량을 많이 차지하는 하위 디렉토리를 크기순 트리로 보여준다.\n" +
			"경로를 생략하면 현재 디렉토리를 스캔한다.",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return run(cmd, args, opts)
		},
	}

	cmd.Flags().IntVarP(&opts.depth, "depth", "d", 4, "최대 탐색 깊이")
	cmd.Flags().Float64VarP(&opts.threshold, "threshold", "t", 0.05, "부모 대비 이 비율(0~1) 이상인 항목만 펼침")
	cmd.Flags().IntVarP(&opts.topN, "top", "n", 10, "레벨당 최대 표시 개수 (0 = 무제한)")
	cmd.Flags().IntVarP(&opts.concurrency, "concurrency", "c", 0, "병렬 스캔 워커 수 (0 = 자동)")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "human", "출력 형식: human|json")
	cmd.Flags().BoolVar(&opts.noVolume, "no-volume", false, "전체 볼륨(df) 요약 생략")

	cmd.AddCommand(newCleanCmd())
	return cmd
}

// Execute runs the root command and returns a process exit code.
func Execute() int {
	if err := NewRootCmd().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "오류:", err)
		return 1
	}
	return 0
}

func run(cmd *cobra.Command, args []string, opts rootOptions) error {
	if len(args) == 0 {
		args = []string{"."}
	}

	treeOpts := diskusage.TreeOptions{
		MaxDepth:    opts.depth,
		Threshold:   opts.threshold,
		TopN:        opts.topN,
		Concurrency: opts.concurrency,
	}

	var trees []*diskusage.Node
	volumes := map[int64]diskusage.VolumeInfo{}

	for _, arg := range args {
		path, err := filepath.Abs(arg)
		if err != nil {
			return fmt.Errorf("경로를 확인할 수 없습니다: %s (%w)", arg, err)
		}

		if !opts.noVolume {
			if v, err := diskusage.Volume(path); err == nil {
				volumes[v.Total] = v
			}
		}

		tree, err := diskusage.BuildTree(path, treeOpts)
		if err != nil {
			return fmt.Errorf("스캔 실패: %s (%w)", path, err)
		}
		trees = append(trees, tree)
	}

	volumeList := make([]diskusage.VolumeInfo, 0, len(volumes))
	for _, v := range volumes {
		volumeList = append(volumeList, v)
	}

	return output.Write(cmd.OutOrStdout(), output.Format(opts.format), output.Result{
		Volumes: volumeList,
		Trees:   trees,
	})
}
