// @author Seok Kyun. Choi.
// @since 2026-10-23
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/cli/cliutil"
	"github.com/syakuis/go-diskman/internal/config"
)

// isolate points the config dir at an empty temp dir and clears the agent
// detection variables so a test does not depend on the caller's environment.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("CLAUDECODE", "")
	t.Setenv("DISKMAN_AGENT", "")
	if runtime.GOOS == "windows" {
		// Windows reads USERPROFILE, not HOME: without a home of its own a test
		// would list, and with --yes delete in, the real profile.
		setHome(t, t.TempDir())
	}
}

func exitCodeOf(t *testing.T, args ...string) (int, string) {
	t.Helper()
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs(args)
	return cliutil.ExitCode(cmd.Execute()), out.String()
}

func TestCleanYesRequiresOnly(t *testing.T) {
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"clean", "--yes"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "--only") {
		t.Errorf("err = %v, want an error mentioning --only", err)
	}
}

func TestCleanYesRejectsPreviewFlags(t *testing.T) {
	for _, args := range [][]string{
		{"clean", "--yes", "--only", "trash", "--dry-run"},
		{"clean", "--yes", "--only", "trash", "--format", "yaml"},
	} {
		cmd := NewRootCmd()
		cmd.SetArgs(args)
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("%v: err = %v, want --yes to be rejected with preview flags", args, err)
		}
	}
}

func TestRefuseRoot(t *testing.T) {
	if refuseRoot(0) == nil {
		t.Error("euid 0 must be refused")
	}
	if refuseRoot(501) != nil {
		t.Error("normal user must be allowed")
	}
}

func TestGateDelete(t *testing.T) {
	guarded := config.DefaultAgent()
	open := config.Agent{DeleteRequiresTTY: false}
	tests := []struct {
		name    string
		agent   bool
		cfg     config.Agent
		tty     bool
		refused bool
	}{
		{"agent never deletes, even with a terminal", true, open, true, true},
		{"no terminal is refused when guarded", false, guarded, false, true},
		{"terminal is allowed", false, guarded, true, false},
		{"scripts may delete once the guard is off", false, open, false, false},
	}
	for _, tt := range tests {
		err := gateDelete(tt.agent, tt.cfg, tt.tty, []string{"trash"})
		if (err != nil) != tt.refused {
			t.Errorf("%s: err = %v, refused want %v", tt.name, err, tt.refused)
		}
		if err != nil && cliutil.ExitCode(err) != cliutil.ExitRefused {
			t.Errorf("%s: exit code %d, want %d", tt.name, cliutil.ExitCode(err), cliutil.ExitRefused)
		}
	}
}

func TestAgentCleanYesIsRefusedWithHumanCommand(t *testing.T) {
	isolate(t)
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"--agent", "clean", "--yes", "--only", "go-build-cache,npm-cache"})
	err := cmd.Execute()
	e, ok := errors.AsType[*cliutil.Error](err)
	if !ok || e.Code != cliutil.CodeRefused {
		t.Fatalf("err = %v, want a refused error", err)
	}
	if want := "diskman clean --yes --only go-build-cache,npm-cache"; e.HumanCommand != want {
		t.Errorf("human command = %q, want %q", e.HumanCommand, want)
	}
}

func TestDetectEnvTurnsAgentModeOn(t *testing.T) {
	isolate(t)
	t.Setenv("CLAUDECODE", "1")
	code, _ := exitCodeOf(t, "clean", "--yes", "--only", "trash")
	if code != cliutil.ExitRefused {
		t.Errorf("exit code = %d, want %d without --agent when CLAUDECODE is set", code, cliutil.ExitRefused)
	}
}

func TestCleanYesWithoutTerminalIsRefused(t *testing.T) {
	isolate(t)
	code, _ := exitCodeOf(t, "clean", "--yes", "--only", "trash")
	if code != cliutil.ExitRefused {
		t.Errorf("exit code = %d, want %d (no TTY under go test)", code, cliutil.ExitRefused)
	}
}

func TestAgentParseErrorIsUsage(t *testing.T) {
	isolate(t)
	code, _ := exitCodeOf(t, "--agent", "--no-such-flag")
	if code != cliutil.ExitUsage {
		t.Errorf("exit code = %d, want %d", code, cliutil.ExitUsage)
	}
	code, _ = exitCodeOf(t, "clean", "extra-arg")
	if code != cliutil.ExitUsage {
		t.Errorf("extra arg: exit code = %d, want %d", code, cliutil.ExitUsage)
	}
}

func TestAgentRootWritesEnvelope(t *testing.T) {
	skipOnWindows(t, "폴더 스캔은 Windows에서 아직 지원하지 않는다")
	isolate(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), make([]byte, 8192), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out := exitCodeOf(t, "--agent", "--no-volume", "--format", "human", dir)
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d", code)
	}
	var got struct {
		OK   bool            `json:"ok"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || !got.OK || len(got.Data) == 0 {
		t.Errorf("want one ok envelope even with --format human, got %q (err %v)", out, err)
	}
}

func TestHumanDeleteCommandQuotesWhatNeedsIt(t *testing.T) {
	if got := humanDeleteCommand(nil); got != "diskman clean" {
		t.Errorf("no ids: %q", got)
	}
	if got := humanDeleteCommand([]string{"a b", "c"}); got != "diskman clean --yes --only 'a b,c'" {
		t.Errorf("got %q", got)
	}
	if got := shellQuote("it's"); got != `'it'\''s'` {
		t.Errorf("got %q", got)
	}
}

func TestHasAgentFlag(t *testing.T) {
	for args, want := range map[string]bool{"--agent": true, "--agent=true": true, "--agent=false": false, "clean": false} {
		if got := hasAgentFlag([]string{"x", args}); got != want {
			t.Errorf("%q: got %v want %v", args, got, want)
		}
	}
	if hasAgentFlag([]string{"--", "--agent"}) {
		t.Error("flags after -- are not flags")
	}
}

func writeCleanConfig(t *testing.T, content string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "diskman"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "diskman", "config.yaml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadExclude(t *testing.T) {
	isolate(t)
	env := cleanup.DefaultEnv()
	if err := loadExclude(&env); err != nil || !env.Exclude.Empty() {
		t.Errorf("no config: err %v exclude %v", err, env.Exclude)
	}

	writeCleanConfig(t, "clean:\n  exclude: [\".git\", \"~/keep/**\"]\n")
	env = cleanup.DefaultEnv()
	if err := loadExclude(&env); err != nil || env.Exclude.Empty() || !env.Exclude.Match(env.Home+"/p/.git/x") {
		t.Errorf("valid config: err %v", err)
	}

	for name, content := range map[string]string{
		"bad pattern": "clean:\n  exclude: [\"relative/path\"]\n",
		"unknown key": "clean:\n  exclud: [a]\n",
	} {
		writeCleanConfig(t, content)
		env = cleanup.DefaultEnv()
		if err := loadExclude(&env); err == nil {
			t.Errorf("%s: want an error so deletion is blocked", name)
		}
	}
}

func TestLoadCommandTimeout(t *testing.T) {
	isolate(t)
	env := cleanup.DefaultEnv()
	if err := loadCommandTimeout(&env); err != nil || env.CommandTimeout != 0 {
		t.Errorf("no config: err %v timeout %v", err, env.CommandTimeout)
	}

	writeCleanConfig(t, "clean:\n  command_timeout: 45s\n")
	env = cleanup.DefaultEnv()
	if err := loadCommandTimeout(&env); err != nil || env.CommandTimeout != 45*time.Second {
		t.Errorf("valid: err %v timeout %v", err, env.CommandTimeout)
	}

	for _, v := range []string{"abc", "-5s", "0s"} {
		writeCleanConfig(t, "clean:\n  command_timeout: "+v+"\n")
		env = cleanup.DefaultEnv()
		if err := loadCommandTimeout(&env); err == nil || env.CommandTimeout != 0 {
			t.Errorf("%s: want a warning and the default timeout, got err %v timeout %v", v, err, env.CommandTimeout)
		}
	}
}

func TestBrokenExcludeConfigBlocksDeletion(t *testing.T) {
	isolate(t)
	writeCleanConfig(t, "clean:\n  exclude: [\"relative/path\"]\n")
	if code, _ := exitCodeOf(t, "clean", "--yes", "--only", "trash"); code == cliutil.ExitOK {
		t.Error("a config error must stop --yes from deleting")
	}
}

// unattendedEnv points home, config and state at temp dirs and registers a
// user rule "t-cache" that empties ~/tcache. guard sets
// agent.delete_requires_tty. It returns the dir the rule deletes from.
func unattendedEnv(t *testing.T, guard bool) string {
	t.Helper()
	home := t.TempDir()
	cfg := t.TempDir()
	orig := newProviders
	newProviders = func() map[string]cleanup.Provider { return map[string]cleanup.Provider{} }
	t.Cleanup(func() { newProviders = orig })
	setHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("CLAUDECODE", "")
	t.Setenv("DISKMAN_AGENT", "")
	dir := filepath.Join(home, "tcache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "blob"), make([]byte, 64*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(cfg, "diskman")
	if err := os.MkdirAll(conf, 0o755); err != nil {
		t.Fatal(err)
	}
	rules := "- id: t-cache\n  name: 테스트 캐시\n  group: safe\n  paths: [~/tcache]\n  action: contents\n  reason: 테스트\n  regen: 없음\n"
	if err := os.WriteFile(filepath.Join(conf, "rules.yaml"), []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	g := "false"
	if guard {
		g = "true"
	}
	if err := os.WriteFile(filepath.Join(conf, "config.yaml"), []byte("agent:\n  delete_requires_tty: "+g+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

type envelopeOut struct {
	OK   bool `json:"ok"`
	Data struct {
		Results []cleanup.Result `json:"results"`
		Total   int64            `json:"total"`
	} `json:"data"`
	Error *struct {
		Code string `json:"code"`
	} `json:"error"`
}

func decodeOne(t *testing.T, out string) envelopeOut {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(out))
	var e envelopeOut
	if err := dec.Decode(&e); err != nil {
		t.Fatalf("stdout is not an envelope: %q (%v)", out, err)
	}
	if dec.More() {
		t.Errorf("stdout has more than one JSON value: %q", out)
	}
	return e
}

func TestCleanYesJSONDeletesAndReportsEnvelope(t *testing.T) {
	dir := unattendedEnv(t, false)
	code, out := exitCodeOf(t, "clean", "--yes", "--only", "t-cache", "--format", "json")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	e := decodeOne(t, out)
	if !e.OK || len(e.Data.Results) != 1 {
		t.Fatalf("envelope = %+v", e)
	}
	r := e.Data.Results[0]
	if r.ID != "t-cache" || r.Outcome != "ok" || r.Freed < 64*1024 || e.Data.Total != r.Freed {
		t.Errorf("result = %+v total %d", r, e.Data.Total)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("%d entries left in %s", len(entries), dir)
	}
}

func TestCleanYesJSONGuardedWithoutTerminalIsRefused(t *testing.T) {
	dir := unattendedEnv(t, true)
	code, out := exitCodeOf(t, "clean", "--yes", "--only", "t-cache", "--format", "json")
	if code != cliutil.ExitRefused {
		t.Fatalf("exit code = %d, want %d", code, cliutil.ExitRefused)
	}
	if e := decodeOne(t, out); e.OK || e.Error == nil || e.Error.Code != "refused" {
		t.Errorf("envelope = %+v, want refused", e)
	}
	if _, err := os.Stat(filepath.Join(dir, "blob")); err != nil {
		t.Errorf("guarded run deleted the file: %v", err)
	}
}

func TestCleanYesJSONUnknownIDIsUsage(t *testing.T) {
	dir := unattendedEnv(t, false)
	code, out := exitCodeOf(t, "clean", "--yes", "--only", "t-cache,no-such-rule", "--format", "json")
	if code != cliutil.ExitUsage {
		t.Fatalf("exit code = %d, want %d", code, cliutil.ExitUsage)
	}
	if e := decodeOne(t, out); e.OK || e.Error == nil || e.Error.Code != "usage" {
		t.Errorf("envelope = %+v, want usage", e)
	}
	if _, err := os.Stat(filepath.Join(dir, "blob")); err != nil {
		t.Errorf("nothing may be deleted when an id is unknown: %v", err)
	}
}

func TestCleanYesJSONAgentIsRefused(t *testing.T) {
	dir := unattendedEnv(t, false)
	code, out := exitCodeOf(t, "--agent", "clean", "--yes", "--only", "t-cache", "--format", "json")
	if code != cliutil.ExitRefused {
		t.Fatalf("exit code = %d, want %d", code, cliutil.ExitRefused)
	}
	if e := decodeOne(t, out); e.OK || e.Error == nil || e.Error.Code != "refused" {
		t.Errorf("envelope = %+v, want refused", e)
	}
	if _, err := os.Stat(filepath.Join(dir, "blob")); err != nil {
		t.Errorf("agent mode deleted the file: %v", err)
	}
}

type failingProvider struct{}

func (failingProvider) Collect(*cleanup.Rule, cleanup.Env) ([]cleanup.Item, error) { return nil, nil }
func (failingProvider) Delete(cleanup.Item, cleanup.Env) (int64, error) {
	return 0, errors.New("boom")
}

func TestDeleteItemsErrorResultIsPartial(t *testing.T) {
	home := t.TempDir()
	env := cleanup.Env{Home: home, TmpDir: home, ConfigDir: filepath.Join(home, "c"), StateDir: filepath.Join(home, "s")}
	item := cleanup.Item{Rule: &cleanup.Rule{ID: "bad", Name: "bad", Provider: "fail"}, Status: cleanup.StatusReady}
	var buf bytes.Buffer
	run, err := deleteItems(&buf, []cleanup.Item{item}, env, map[string]cleanup.Provider{"fail": failingProvider{}}, false, true, nil)
	if buf.Len() != 0 {
		t.Errorf("quiet mode wrote %q", buf.String())
	}
	if len(run.Results) != 1 || run.Results[0].Outcome != "error" {
		t.Fatalf("run = %+v", run)
	}
	if cliutil.ExitCode(err) != cliutil.ExitPartial {
		t.Errorf("exit code %d (err %v), want partial", cliutil.ExitCode(err), err)
	}
	e, _ := errors.AsType[*cliutil.Error](err)
	if e == nil || e.Data == nil {
		t.Error("partial error must carry the run so the envelope has data")
	}
}

// countingProvider records which rules Collect was asked to measure.
type countingProvider struct {
	mu   sync.Mutex
	seen []string
}

func (p *countingProvider) Collect(rule *cleanup.Rule, env cleanup.Env) ([]cleanup.Item, error) {
	p.mu.Lock()
	p.seen = append(p.seen, rule.ID)
	p.mu.Unlock()
	return []cleanup.Item{{Rule: rule, Label: rule.ID, Size: 1}}, nil
}

func (p *countingProvider) Delete(cleanup.Item, cleanup.Env) (int64, error) { return 0, nil }

func countingEnv(t *testing.T) *countingProvider {
	t.Helper()
	unattendedEnv(t, false)
	cp := &countingProvider{}
	newProviders = func() map[string]cleanup.Provider { return map[string]cleanup.Provider{"fake": cp} }
	rules := "- id: p-a\n  name: A\n  group: safe\n  provider: fake\n  action: contents\n  reason: 테스트\n  regen: 없음\n" +
		"- id: p-b\n  name: B\n  group: safe\n  provider: fake\n  action: contents\n  reason: 테스트\n  regen: 없음\n"
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "diskman", "rules.yaml")
	if err := os.WriteFile(conf, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	return cp
}

func TestCleanOnlyMeasuresOnlyChosenRule(t *testing.T) {
	cp := countingEnv(t)
	code, out := exitCodeOf(t, "clean", "--dry-run", "--only", "p-a", "--format", "json")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	if len(cp.seen) != 1 || cp.seen[0] != "p-a" {
		t.Errorf("measured rules = %v, want only [p-a]", cp.seen)
	}
}

func TestCleanWithoutOnlyMeasuresAllRules(t *testing.T) {
	cp := countingEnv(t)
	if code, out := exitCodeOf(t, "clean", "--dry-run", "--format", "json"); code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	sort.Strings(cp.seen)
	if strings.Join(cp.seen, ",") != "p-a,p-b" {
		t.Errorf("measured rules = %v, want p-a and p-b", cp.seen)
	}
}

func TestCleanOnlyUnknownIDFailsBeforeMeasuring(t *testing.T) {
	cp := countingEnv(t)
	code, _ := exitCodeOf(t, "clean", "--dry-run", "--only", "p-a,nope", "--format", "json")
	if code != cliutil.ExitUsage {
		t.Fatalf("exit code = %d, want %d", code, cliutil.ExitUsage)
	}
	if len(cp.seen) != 0 {
		t.Errorf("measured %v before rejecting the unknown id", cp.seen)
	}
}

// manualRuleEnv adds an action: manual rule over a readable temp directory.
func manualRuleEnv(t *testing.T) string {
	t.Helper()
	keep := unattendedEnv(t, false)
	target := filepath.Join(t.TempDir(), "sysarea")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "blob"), make([]byte, 64*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "diskman", "rules.yaml")
	rules := "- id: m-sys\n  name: 시스템 영역\n  action: manual\n  paths: [" + target + "]\n" +
		"  manual_command: sudo rm -rf " + target + "\n  reason: 테스트\n"
	if err := os.WriteFile(conf, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = keep
	return target
}

func TestCleanYesSkipsManualItem(t *testing.T) {
	target := manualRuleEnv(t)
	code, out := exitCodeOf(t, "clean", "--yes", "--only", "m-sys", "--format", "json")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	e := decodeOne(t, out)
	if !e.OK || len(e.Data.Results) != 1 {
		t.Fatalf("envelope = %+v", e)
	}
	r := e.Data.Results[0]
	if r.Outcome != "skipped" || r.Freed != 0 || !strings.Contains(r.Reason, "사람 명령 항목은 실행하지 않는다") {
		t.Errorf("result = %+v", r)
	}
	if _, err := os.Stat(filepath.Join(target, "blob")); err != nil {
		t.Errorf("manual item deleted something: %v", err)
	}
}

func TestCleanListJSONCarriesManualKindAndCommand(t *testing.T) {
	target := manualRuleEnv(t)
	code, out := exitCodeOf(t, "clean", "--only", "m-sys", "--format", "json")
	if code != cliutil.ExitOK {
		t.Fatalf("exit code = %d, out %q", code, out)
	}
	var data struct {
		Items []struct {
			ID      string `json:"id"`
			Kind    string `json:"kind"`
			Command string `json:"command"`
			Status  string `json:"status"`
			Size    int64  `json:"size"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &data); err != nil || len(data.Items) != 1 {
		t.Fatalf("out %q err %v", out, err)
	}
	it := data.Items[0]
	if it.Kind != "manual" || it.Status != "manual" || it.Command != "sudo rm -rf "+target || it.Size < 64*1024 {
		t.Errorf("item = %+v", it)
	}
}
