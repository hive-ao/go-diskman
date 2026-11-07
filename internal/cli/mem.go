// @author Seok Kyun. Choi.
// @since 2026-10-26
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/syakuis/go-diskman/internal/allow"

	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/memusage"
	"github.com/syakuis/go-diskman/internal/output"
)

// killWait is how long a process may take to exit after SIGTERM.
const killWait = 5 * time.Second

type memOptions struct {
	top    int
	pids   bool
	sample int
	format string
}

// maxSampleSeconds bounds --sample so a typo does not hang the command.
const maxSampleSeconds = 60

type killOptions struct {
	app    string
	dryRun bool
	yes    bool
}

func newMemCmd(st *state) *cobra.Command {
	var opts memOptions
	cmd := &cobra.Command{
		Use:   "mem",
		Short: "메모리 사용 현황을 앱 단위로 조회하고 프로세스를 종료",
		Long: "시스템 메모리와 앱별 물리 메모리 점유(공유 메모리를 중복 집계하지 않는 값)를 큰 순서로 보여 준다.\n" +
			"프로세스 종료는 diskman mem kill.",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMem(cmd, opts, st)
		},
	}
	cmd.Flags().IntVarP(&opts.top, "top", "n", 10, "표시할 앱 수 (0 = 전부)")
	cmd.Flags().BoolVar(&opts.pids, "pids", false, "앱 안의 프로세스(PID)까지 펼침")
	cmd.Flags().IntVar(&opts.sample, "sample", 0, "N초 간격으로 두 번 읽어 그동안의 CPU 사용량을 함께 표시 (유휴 여부 추정, 0 = 끔)")
	cmd.Flags().StringVarP(&opts.format, "format", "f", "human", "출력 형식: human|json")
	cmd.AddCommand(newKillCmd(st))
	return cmd
}

func newKillCmd(st *state) *cobra.Command {
	var opts killOptions
	cmd := &cobra.Command{
		Use:   "kill [pid...]",
		Short: "프로세스를 종료 (SIGTERM, 5초 후 SIGKILL)",
		Long: "PID 또는 --app으로 고른 프로세스를 종료한다. SIGTERM을 보내고 5초 안에 끝나지 않으면 SIGKILL을 보낸다.\n" +
			"같은 사용자의 프로세스만 종료할 수 있고(다른 사용자·root는 OS가 거부), root로 실행하면 거부한다.\n" +
			"모든 종료는 ~/.local/state/diskman/mem-history.jsonl에 기록한다.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runKill(cmd, args, opts, st)
		},
	}
	cmd.Flags().StringVar(&opts.app, "app", "", "앱 이름(대소문자 무시, 완전 일치)의 프로세스 전부")
	cmd.Flags().BoolVar(&opts.dryRun, "dry-run", false, "신호를 보내지 않고 대상만 출력")
	cmd.Flags().BoolVar(&opts.yes, "yes", false, "확인 프롬프트 생략")
	return cmd
}

func runMem(cmd *cobra.Command, opts memOptions, st *state) error {
	sys, err := memusage.NewSystem()
	if err != nil {
		return err
	}
	stats, err := sys.Stats()
	if err != nil {
		return err
	}
	procs, err := sys.Processes()
	if err != nil {
		return err
	}

	if opts.sample < 0 || opts.sample > maxSampleSeconds {
		return cliutil.Usage(fmt.Errorf("--sample은 0~%d초여야 합니다", maxSampleSeconds))
	}
	if opts.sample > 0 {
		procs = memusage.Sample(sys, procs, time.Duration(opts.sample)*time.Second, time.Sleep)
	}

	apps := memusage.GroupApps(procs)
	if opts.top > 0 && len(apps) > opts.top {
		apps = apps[:opts.top]
	}
	if !opts.pids {
		for i := range apps {
			apps[i].Processes = nil
		}
	}
	data := output.MemData{Stats: stats, Apps: apps, SampleSeconds: opts.sample}
	if st.agent {
		st.noticeWSLMem(nil, true)
		return cliutil.WriteOK(cmd.OutOrStdout(), data, st.warnings)
	}
	if err := output.WriteMem(cmd.OutOrStdout(), output.Format(opts.format), data); err != nil {
		return err
	}
	if output.Format(opts.format) == output.FormatJSON {
		st.noticeWSLMem(cmd.ErrOrStderr(), false)
	} else {
		st.noticeWSLMem(cmd.OutOrStdout(), false)
	}
	return nil
}

func runKill(cmd *cobra.Command, args []string, opts killOptions, st *state) error {
	pids := make([]int, 0, len(args))
	for _, a := range args {
		pid, err := strconv.Atoi(a)
		if err != nil {
			return cliutil.Usage(fmt.Errorf("PID가 숫자가 아닙니다: %s", a))
		}
		pids = append(pids, pid)
	}
	if !opts.dryRun {
		if err := refuseRootKill(os.Geteuid()); err != nil {
			return err
		}
		if st.agent {
			if err := gateAgentKill(args, opts); err != nil {
				return err
			}
		}
	}

	sys, err := memusage.NewSystem()
	if err != nil {
		return err
	}
	procs, err := sys.Processes()
	if err != nil {
		return err
	}
	self := os.Getpid()
	targets, err := memusage.ResolveTargets(procs, pids, opts.app, self)
	if err != nil {
		if _, invalid := errors.AsType[memusage.InvalidError](err); invalid {
			return cliutil.Usage(err)
		}
		return err
	}
	ancestors := memusage.Ancestors(procs, self)
	out := cmd.OutOrStdout()

	if opts.dryRun {
		if st.agent {
			return cliutil.WriteOK(out, killPlan{DryRun: true, Targets: targets, Ancestors: ancestorList(targets, ancestors)}, st.warnings)
		}
		output.WriteKillTargets(out, targets, ancestors)
		return nil
	}

	if !st.agent && !opts.yes {
		if !stdinIsTerminal() {
			return cliutil.Usage(errors.New("확인 프롬프트를 띄울 수 없습니다. --yes가 필요합니다"))
		}
		output.WriteKillTargets(out, targets, ancestors)
		if !confirm(cmd, "위 프로세스를 종료합니다") {
			fmt.Fprintln(out, "취소했습니다. 아무것도 종료하지 않았습니다.")
			return nil
		}
	}

	env := cleanup.DefaultEnv()
	results := memusage.Kill(sys, targets, memusage.Options{
		Wait:            killWait,
		CallerAncestors: ancestors,
		Recorder:        memusage.FileRecorder{Path: filepath.Join(env.StateDir, "mem-history.jsonl"), Agent: st.agent},
	})

	failure := killFailure(results)
	if failure != nil {
		failure.Data = killOutcome{Results: results}
		if !st.agent {
			output.WriteKillResults(out, results)
		}
		return failure
	}
	if st.agent {
		return cliutil.WriteOK(out, killOutcome{Results: results}, st.warnings)
	}
	output.WriteKillResults(out, results)
	return nil
}

type killPlan struct {
	DryRun    bool               `json:"dry_run"`
	Targets   []memusage.Process `json:"targets"`
	Ancestors []int              `json:"ancestor_of_caller,omitempty"`
}

type killOutcome struct {
	Results []memusage.Result `json:"results"`
}

func ancestorList(targets []memusage.Process, ancestors map[int]bool) []int {
	var out []int
	for _, t := range targets {
		if ancestors[t.PID] {
			out = append(out, t.PID)
		}
	}
	return out
}

// killFailure classifies results: nil when every target is gone (done now or
// before), partial when only some are, failed when none is.
func killFailure(results []memusage.Result) *cliutil.Error {
	ok := 0
	for _, r := range results {
		switch r.Result {
		case memusage.ResultTerminated, memusage.ResultKilled, memusage.ResultAlreadyGone:
			ok++
		}
	}
	switch {
	case ok == len(results):
		return nil
	case ok == 0:
		return &cliutil.Error{Code: cliutil.CodeFailed, Message: "종료하지 못했습니다"}
	}
	return &cliutil.Error{Code: cliutil.CodePartial, Message: fmt.Sprintf("%d개 중 %d개만 종료했습니다", len(results), ok)}
}

// gateAgentKill closes mem kill in agent mode unless a person listed it in
// the shared allow file (human decision 2026-11-04: irreversible commands,
// existing ones included, are closed by default and opened only by
// configuration). A person at a terminal is not gated.
func gateAgentKill(args []string, opts killOptions) error {
	err := allow.Check("mem kill", "종료한 프로세스와 그 작업 상태는 되돌릴 수 없습니다")
	if err == nil {
		return nil
	}
	if na, ok := errors.AsType[*allow.NotAllowedError](err); ok {
		return &cliutil.Error{Code: cliutil.CodeNotAllowed, Message: na.Error(), HumanCommand: humanKillCommand(args, opts)}
	}
	return &cliutil.Error{Code: cliutil.CodeFailed, Message: err.Error()}
}

// humanKillCommand is the command a person can run instead.
func humanKillCommand(args []string, opts killOptions) string {
	cmd := "diskman mem kill"
	if opts.app != "" {
		cmd += " --app " + shellQuote(opts.app)
	}
	for _, a := range args {
		cmd += " " + shellQuote(a)
	}
	return cmd
}

// refuseRootKill rejects running as root so the OS permission boundary is
// not crossed by escalation.
func refuseRootKill(euid int) error {
	if euid == 0 {
		return cliutil.Refused("diskman mem kill은 root(sudo)로 실행할 수 없습니다", "")
	}
	return nil
}

func confirm(cmd *cobra.Command, question string) bool {
	fmt.Fprintf(cmd.OutOrStdout(), "%s. 계속할까요? [y/N] ", question)
	line, _ := bufio.NewReader(cmd.InOrStdin()).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "y")
}
