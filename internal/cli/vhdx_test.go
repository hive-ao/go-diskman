// @author Seok Kyun. Choi.
// @since 2026-11-08
package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/platform"
)

func fakePlatform(t *testing.T, p platform.Info) {
	t.Helper()
	old := detectPlatform
	detectPlatform = func() platform.Info { return p }
	t.Cleanup(func() { detectPlatform = old })
}

func TestVHDXNoticeOnlyOnWSL2(t *testing.T) {
	fakePlatform(t, platform.Info{WSL: true, WSL2: true, Distro: "Ubuntu"})
	msg := vhdxNotice()
	for _, want := range []string{"ext4.vhdx", "wsl --shutdown", "wsl --manage Ubuntu --set-sparse true"} {
		if !strings.Contains(msg, want) {
			t.Errorf("notice %q lacks %q", msg, want)
		}
	}
	fakePlatform(t, platform.Info{WSL: true})
	if vhdxNotice() != "" {
		t.Error("WSL1 must not get the notice")
	}
	fakePlatform(t, platform.Info{})
	if vhdxNotice() != "" {
		t.Error("non-WSL must not get the notice")
	}
}

func TestNoticeVHDXPlacement(t *testing.T) {
	fakePlatform(t, platform.Info{WSL2: true, Distro: "Ubuntu"})

	var w bytes.Buffer
	human := &state{}
	human.noticeVHDX(&w, false)
	if !strings.Contains(w.String(), "ext4.vhdx") || len(human.warnings) != 0 {
		t.Errorf("human: out=%q warnings=%v", w.String(), human.warnings)
	}

	w.Reset()
	agent := &state{agent: true}
	agent.noticeVHDX(&w, false)
	if w.Len() != 0 || len(agent.warnings) != 1 {
		t.Errorf("agent: out=%q warnings=%v", w.String(), agent.warnings)
	}

	w.Reset()
	env := &state{}
	env.noticeVHDX(&w, true)
	if w.Len() != 0 || len(env.warnings) != 1 {
		t.Errorf("envelope: out=%q warnings=%v", w.String(), env.warnings)
	}
}

func TestNoticeVHDXSilentOffWSL2(t *testing.T) {
	fakePlatform(t, platform.Info{})
	var w bytes.Buffer
	st := &state{agent: true}
	st.noticeVHDX(&w, true)
	if w.Len() != 0 || len(st.warnings) != 0 {
		t.Errorf("out=%q warnings=%v", w.String(), st.warnings)
	}
}

func TestRootScanNoticeByMode(t *testing.T) {
	skipOnWindows(t, "폴더 스캔은 Windows에서 아직 지원하지 않는다")
	isolate(t)
	fakePlatform(t, platform.Info{WSL2: true, Distro: "Ubuntu"})
	dir := t.TempDir()

	// agent: warnings in the envelope
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--agent", "--no-volume", dir})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	var env struct {
		Warnings []string `json:"warnings"`
	}
	if err := json.Unmarshal(out.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Warnings) != 1 || !strings.Contains(env.Warnings[0], "set-sparse") {
		t.Errorf("warnings = %v", env.Warnings)
	}

	// human: last line on stdout
	cmd = NewRootCmd()
	out.Reset()
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--no-volume", dir})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out.String(), "\n"), "\n")
	if !strings.Contains(lines[len(lines)-1], "set-sparse") {
		t.Errorf("last line = %q", lines[len(lines)-1])
	}

	// json: stdout stays pure JSON, notice goes to stderr
	cmd = NewRootCmd()
	out.Reset()
	var errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	cmd.SetArgs([]string{"--no-volume", "-f", "json", dir})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(out.Bytes()) || !strings.Contains(errOut.String(), "set-sparse") {
		t.Errorf("json out valid=%v stderr=%q", json.Valid(out.Bytes()), errOut.String())
	}
}

func TestRootScanNoNoticeOffWSL2(t *testing.T) {
	skipOnWindows(t, "폴더 스캔은 Windows에서 아직 지원하지 않는다")
	isolate(t)
	fakePlatform(t, platform.Info{})
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--no-volume", t.TempDir()})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "vhdx") {
		t.Errorf("unexpected notice: %q", out.String())
	}
}

func TestWSLMemNotice(t *testing.T) {
	fakePlatform(t, platform.Info{WSL: true})
	if !strings.Contains(wslMemNotice(), "WSL VM 안 메모리만") {
		t.Errorf("notice = %q", wslMemNotice())
	}
	var out bytes.Buffer
	st := &state{}
	st.noticeWSLMem(&out, false)
	if !strings.Contains(out.String(), "WSL VM") {
		t.Errorf("human notice not written: %q", out.String())
	}
	agent := &state{agent: true}
	agent.noticeWSLMem(nil, true)
	if len(agent.warnings) != 1 {
		t.Errorf("agent warnings = %v", agent.warnings)
	}
	fakePlatform(t, platform.Info{})
	if wslMemNotice() != "" {
		t.Error("non-WSL must not get the notice")
	}
}
