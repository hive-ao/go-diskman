// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const testBuiltin = `
- id: go-build-cache
  name: Go 빌드 캐시
  group: safe
  paths: [~/Library/Caches/go-build]
  action: contents
  reason: 컴파일 캐시
- id: npm-cache
  name: npm 캐시
  group: safe
  paths: [~/.npm/_cacache]
  action: contents
  reason: 다운로드 캐시
- id: needs-tool
  name: 도구 필요
  group: safe
  paths: [~/x]
  action: contents
  reason: r
  requires: no-such-tool
`

func testEnv(t *testing.T) Env {
	t.Helper()
	root := t.TempDir()
	return Env{
		Home:      filepath.Join(root, "home"),
		TmpDir:    filepath.Join(root, "tmp"),
		ConfigDir: filepath.Join(root, "config"),
		StateDir:  filepath.Join(root, "state"),
	}
}

func writeUserRules(t *testing.T, env Env, body string) {
	t.Helper()
	if err := os.MkdirAll(env.ConfigDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(env.ConfigDir, "rules.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lookAll(name string) bool { return name != "no-such-tool" }

func byID(rules []Rule) map[string]Rule {
	m := map[string]Rule{}
	for _, r := range rules {
		m[r.ID] = r
	}
	return m
}

func TestLoadRulesUserOverridesByID(t *testing.T) {
	env := testEnv(t)
	writeUserRules(t, env, `
- id: npm-cache
  name: 내 npm
  group: review
  paths: [~/.npm/_cacache]
  action: contents
  reason: 직접 확인
`)
	rules, err := loadRules([]byte(testBuiltin), env, lookAll)
	if err != nil {
		t.Fatal(err)
	}
	m := byID(rules)
	if got := m["npm-cache"]; got.Group != GroupReview || got.Source != "user" || got.Name != "내 npm" {
		t.Errorf("npm-cache = %+v, want user's review rule", got)
	}
	if got := m["go-build-cache"]; got.Source != "builtin" {
		t.Errorf("go-build-cache Source = %q, want builtin", got.Source)
	}
	if _, ok := m["needs-tool"]; ok {
		t.Error("rule whose requires tool is missing must be dropped")
	}
}

func TestLoadRulesUserDisables(t *testing.T) {
	env := testEnv(t)
	writeUserRules(t, env, "- id: go-build-cache\n  disabled: true\n")
	rules, _ := loadRules([]byte(testBuiltin), env, lookAll)
	if _, ok := byID(rules)["go-build-cache"]; ok {
		t.Error("disabled rule must be dropped")
	}
}

func TestLoadRulesUserFileInvalid(t *testing.T) {
	env := testEnv(t)
	writeUserRules(t, env, "- id: [broken\n")
	rules, err := loadRules([]byte(testBuiltin), env, lookAll)
	if err == nil {
		t.Error("an invalid user file must be reported as an error")
	}
	if _, ok := byID(rules)["go-build-cache"]; !ok {
		t.Error("builtin rules must still load when the user file is invalid")
	}
}

func TestLoadRulesUserUnknownKeyIsError(t *testing.T) {
	env := testEnv(t)
	writeUserRules(t, env, "- id: x\n  name: x\n  group: safe\n  paths: [~/x]\n  action: remove\n  older_tan: 7d\n  reason: r\n")
	if _, err := loadRules([]byte(testBuiltin), env, lookAll); err == nil {
		t.Error("a misspelled key (older_tan) must be an error, not silently ignored")
	}
}

func TestLoadRulesUserInvalidActionIsError(t *testing.T) {
	env := testEnv(t)
	writeUserRules(t, env, "- id: x\n  name: x\n  group: safe\n  paths: [~/x]\n  action: content\n  reason: r\n")
	if _, err := loadRules([]byte(testBuiltin), env, lookAll); err == nil {
		t.Error("an unknown action must be an error")
	}
}

func TestParseDuration(t *testing.T) {
	cases := map[string]time.Duration{"7d": 168 * time.Hour, "12h": 12 * time.Hour, "30m": 30 * time.Minute}
	for in, want := range cases {
		got, err := parseDuration(in)
		if err != nil || got != want {
			t.Errorf("parseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parseDuration("soon"); err == nil {
		t.Error("parseDuration(\"soon\") must fail")
	}
}

func TestEmptyOSMeansRunningOS(t *testing.T) {
	env := testEnv(t)
	other := "linux"
	if runtime.GOOS == "linux" {
		other = "darwin"
	}
	data := "- {id: mine, group: safe, action: contents, paths: [/x], reason: r}\n" +
		"- {id: theirs, group: safe, action: contents, paths: [/x], reason: r, os: " + other + "}\n"
	rules, err := loadRules([]byte(data), env, lookAll)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 1 || rules[0].ID != "mine" {
		t.Errorf("rules = %+v, want only the rule without os", rules)
	}
}

func TestBuiltinRulesForRunningOS(t *testing.T) {
	if len(builtinRulesFor(runtime.GOOS)) == 0 {
		t.Skipf("no builtin catalog for %s", runtime.GOOS)
	}
	rules, err := loadRules(builtinRulesFor(runtime.GOOS), testEnv(t), lookAll)
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) == 0 {
		t.Errorf("builtin catalog for %s yields no rules", runtime.GOOS)
	}
}
