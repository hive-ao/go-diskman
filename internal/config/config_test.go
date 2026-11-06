// @author Seok Kyun. Choi.
// @since 2026-10-26
package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadAgent(t *testing.T) {
	tests := []struct {
		name    string
		content string // empty: no file
		want    Agent
		wantErr bool
	}{
		{name: "missing file", want: DefaultAgent()},
		{name: "no agent section", content: "stale:\n  enabled: true\n", want: DefaultAgent()},
		{
			name:    "override both",
			content: "agent:\n  detect_env: [MY_AGENT]\n  delete_requires_tty: false\n",
			want:    Agent{DetectEnv: []string{"MY_AGENT"}, DeleteRequiresTTY: false},
		},
		{
			name:    "partial keeps default for the rest",
			content: "agent:\n  delete_requires_tty: false\n",
			want:    Agent{DetectEnv: DefaultAgent().DetectEnv, DeleteRequiresTTY: false},
		},
		{
			name:    "explicit empty detect_env disables detection",
			content: "agent:\n  detect_env: []\n",
			want:    Agent{DetectEnv: []string{}, DeleteRequiresTTY: true},
		},
		{name: "unknown key falls back to safe default", content: "agent:\n  delete_require_tty: false\n", want: DefaultAgent(), wantErr: true},
		{name: "wrong type falls back to safe default", content: "agent:\n  delete_requires_tty: maybe\n", want: DefaultAgent(), wantErr: true},
		{name: "broken yaml falls back to safe default", content: "agent: [\n", want: DefaultAgent(), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.content != "" {
				dir = writeConfig(t, tt.content)
			}
			got, err := LoadAgent(dir)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestDetected(t *testing.T) {
	a := Agent{DetectEnv: []string{"A", "B"}}
	env := map[string]string{"B": "1"}
	get := func(k string) string { return env[k] }
	if !a.Detected(get) {
		t.Error("B is set, want detected")
	}
	env["B"] = ""
	if a.Detected(get) {
		t.Error("empty value must not count")
	}
}

func TestLoadClean(t *testing.T) {
	tests := []struct {
		name    string
		content string // empty: no file
		want    []string
		wantErr bool
	}{
		{name: "missing file"},
		{name: "no clean section", content: "agent:\n  delete_requires_tty: true\n"},
		{name: "patterns", content: "clean:\n  exclude:\n    - ~/Library/Caches/Google\n    - \"**/node_modules\"\n    - .git\n", want: []string{"~/Library/Caches/Google", "**/node_modules", ".git"}},
		{name: "unknown key", content: "clean:\n  exclud: [a]\n", wantErr: true},
		{name: "wrong type", content: "clean:\n  exclude: notalist\n", wantErr: true},
		{name: "broken yaml", content: "clean: [\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.content != "" {
				dir = writeConfig(t, tt.content)
			}
			got, err := LoadClean(dir)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got.Exclude, tt.want) {
				t.Errorf("exclude = %v, want %v", got.Exclude, tt.want)
			}
		})
	}
}

func TestCleanTimeout(t *testing.T) {
	for _, tt := range []struct {
		in      string
		want    time.Duration
		wantErr bool
	}{{"", 0, false}, {"10s", 10 * time.Second, false}, {"1m", time.Minute, false}, {"x", 0, true}, {"0s", 0, true}, {"-1s", 0, true}} {
		got, err := Clean{CommandTimeout: tt.in}.Timeout()
		if got != tt.want || (err != nil) != tt.wantErr {
			t.Errorf("%q: got %v, %v", tt.in, got, err)
		}
	}
	c, err := LoadClean(writeConfig(t, "clean:\n  command_timeout: 30s\n"))
	if err != nil || c.CommandTimeout != "30s" {
		t.Errorf("load: %+v %v", c, err)
	}
}

func TestAgentAndCleanSectionsAreIndependent(t *testing.T) {
	dir := writeConfig(t, "agent:\n  delete_requires_tty: false\nclean:\n  exclude: [.git]\n")
	if a, err := LoadAgent(dir); err != nil || a.DeleteRequiresTTY {
		t.Errorf("agent = %+v err %v", a, err)
	}
	if c, err := LoadClean(dir); err != nil || len(c.Exclude) != 1 {
		t.Errorf("clean = %+v err %v", c, err)
	}
}
