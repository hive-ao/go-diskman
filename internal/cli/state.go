// @author Seok Kyun. Choi.
// @since 2026-10-26
package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
	"github.com/syakuis/go-diskman/internal/platform"
)

// state is what every command needs to know about how it was invoked:
// whether it runs for an AI caller and which agent guards are configured.
type state struct {
	agent    bool
	cfg      config.Agent
	resolved bool
	warnings []string
}

// resolve decides agent mode from the --agent flag and the configured
// detect_env variables. A config file that cannot be read leaves both
// guards on and is reported as a warning.
func (s *state) resolve(flagAgent bool) {
	s.resolved = true
	cfg, err := config.LoadAgent(cleanup.DefaultEnv().ConfigDir)
	if err != nil {
		s.warnings = append(s.warnings, err.Error()+" — 가장 안전한 기본 설정을 씁니다")
	}
	s.cfg = cfg
	s.agent = flagAgent || cfg.Detected(os.Getenv)
}

// warn reports a non-fatal problem: on stderr for people, in the envelope
// for agents.
func (s *state) warn(w io.Writer, format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	if s.agent {
		s.warnings = append(s.warnings, msg)
		return
	}
	fmt.Fprintln(w, msg)
}

// detectPlatform reports the running environment; tests replace it.
var detectPlatform = platform.Detect

// vhdxNotice returns the one-line WSL2 disk-space notice, or "" outside WSL2.
// diskman only prints it; it never runs the Windows commands it names.
func vhdxNotice() string {
	p := detectPlatform()
	if !p.WSL2 {
		return ""
	}
	return "WSL 디스크(ext4.vhdx)는 지워도 C: 여유 공간이 바로 늘지 않음 — Windows에서: wsl --shutdown; wsl --manage " +
		p.Distro + " --set-sparse true"
}

// noticeVHDX adds the WSL2 notice to the output. inEnvelope or agent mode
// puts it in warnings (call before the envelope is written); otherwise it is
// one line on w — pass stdout for the human screen, stderr for json.
func (s *state) noticeVHDX(w io.Writer, inEnvelope bool) {
	msg := vhdxNotice()
	if msg == "" {
		return
	}
	if s.agent || inEnvelope {
		s.warnings = append(s.warnings, msg)
		return
	}
	fmt.Fprintln(w, msg)
}

// wslMemNotice returns the one-line note that mem sees only the WSL VM, or ""
// outside WSL.
func wslMemNotice() string {
	if !detectPlatform().WSL {
		return ""
	}
	return "WSL VM 안 메모리만 보임 — Windows 쪽 프로세스는 목록에 없음"
}

// noticeWSLMem adds the WSL memory note like noticeVHDX does: warnings in
// agent mode or inEnvelope, else one line on w.
func (s *state) noticeWSLMem(w io.Writer, inEnvelope bool) {
	msg := wslMemNotice()
	if msg == "" {
		return
	}
	if s.agent || inEnvelope {
		s.warnings = append(s.warnings, msg)
		return
	}
	fmt.Fprintln(w, msg)
}

// hasAgentFlag scans raw arguments for --agent. cobra reports parse errors
// before any command runs, so Execute needs this to render them as JSON.
func hasAgentFlag(args []string) bool {
	for _, a := range args {
		switch a {
		case "--":
			return false
		case "--agent", "--agent=true", "--agent=1":
			return true
		}
	}
	return false
}

// usageArgs makes a positional-argument validator report usage errors.
func usageArgs(fn cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := fn(cmd, args); err != nil {
			return cliutil.Usage(err)
		}
		return nil
	}
}

func stdinIsTerminal() bool { return isatty.IsTerminal(os.Stdin.Fd()) }

// shellQuote quotes s for a POSIX shell only when it needs it.
func shellQuote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.,:/=@%+-") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
