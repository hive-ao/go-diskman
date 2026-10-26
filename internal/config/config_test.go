// @author Seok Kyun. Choi.
// @since 2026-10-26
package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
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
