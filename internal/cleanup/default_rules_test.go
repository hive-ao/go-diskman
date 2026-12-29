// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestDefaultRulesValid(t *testing.T) {
	for goos, data := range map[string][]byte{"darwin": darwinRules, "linux": linuxRules, "windows": windowsRules} {
		t.Run(goos, func(t *testing.T) { checkDefaultRules(t, goos, data) })
	}
}

func checkDefaultRules(t *testing.T, goos string, data []byte) {
	var rules []Rule
	if err := yaml.Unmarshal(data, &rules); err != nil {
		t.Fatal(err)
	}
	if len(rules) == 0 {
		t.Fatal("builtin catalog is empty")
	}
	providers := DefaultProviders()
	home := "/h"
	forbidden := map[string]bool{"/private/tmp": true, "/tmp": true}
	for _, rel := range forbiddenRel {
		forbidden[filepath.Join(home, rel)] = true
	}

	seen := map[string]bool{}
	for _, r := range rules {
		if r.ID == "" || seen[r.ID] {
			t.Errorf("rule id %q is empty or duplicated", r.ID)
		}
		seen[r.ID] = true
		if r.Group != GroupSafe && r.Group != GroupReview && !(r.Action == ActionManual && (r.Group == "" || r.Group == GroupManual)) {
			t.Errorf("%s: group %q", r.ID, r.Group)
		}
		if r.Name == "" || r.Reason == "" || r.Regen == "" {
			t.Errorf("%s: name, reason and regen are required", r.ID)
		}
		switch {
		case r.Provider != "":
			if _, ok := providers[r.Provider]; !ok || r.Action != "" {
				t.Errorf("%s: unknown provider or provider with action", r.ID)
			}
		case r.Action == ActionCommand:
			if len(r.Command) == 0 || len(r.Paths) == 0 {
				t.Errorf("%s: command rules need command and paths", r.ID)
			}
		case r.Action == ActionFiles:
			if len(r.Paths) == 0 || len(r.NameGlob) == 0 || r.OlderThan <= 0 {
				t.Errorf("%s: files rules need paths, name_glob and older_than", r.ID)
			}
		case r.Action == ActionManual:
			// Unix hands over a sudo command; Windows has no sudo, its commands
			// are for an elevated PowerShell.
			if len(r.Paths) == 0 || r.ManualCommand == "" || (goos != "windows" && !strings.HasPrefix(r.ManualCommand, "sudo ")) {
				t.Errorf("%s: manual rules need paths and a sudo manual_command (a PowerShell one on windows)", r.ID)
			}
		case r.Action == ActionContents || r.Action == ActionRemove:
			if len(r.Paths) == 0 {
				t.Errorf("%s: no paths", r.ID)
			}
		default:
			t.Errorf("%s: action %q", r.ID, r.Action)
		}
		for _, p := range r.Paths {
			full := Env{Home: home}.expandHome(p)
			if forbidden[full] && r.OlderThan == 0 {
				t.Errorf("%s: targets forbidden path %s", r.ID, p)
			}
		}
	}
}

func TestCollectDropsDuplicatePaths(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, ".cache", "uv", "x"), 4096)
	rules := []Rule{
		{ID: "first", Group: GroupSafe, Action: ActionContents, Paths: []string{"~/.cache/uv"}},
		{ID: "second", Group: GroupReview, Action: ActionContents, Paths: []string{"~/.cache/uv"}},
	}

	items, _ := Collect(rules, env, nil)

	if len(items) != 1 || items[0].Rule.ID != "first" {
		t.Errorf("items = %+v, want only the first rule's item", items)
	}
}

// go-build-cache-stale: 3시간 넘게 안 쓰인 캐시 파일만 후보·삭제, 최근 파일과 맨 위 관리 파일은 남는다.
func TestGoBuildCacheStaleRule(t *testing.T) {
	for goos, data := range map[string][]byte{"darwin": darwinRules, "linux": linuxRules, "windows": windowsRules} {
		t.Run(goos, func(t *testing.T) {
			var rules []Rule
			if err := yaml.Unmarshal(data, &rules); err != nil {
				t.Fatal(err)
			}
			var rule *Rule
			for i := range rules {
				if rules[i].ID == "go-build-cache-stale" {
					rule = &rules[i]
				}
			}
			if rule == nil {
				t.Fatal("go-build-cache-stale rule is missing")
			}
			r := *rule
			r.Requires = "" // 이 기계에 go가 없어도 규칙 모양만 시험한다
			env := testEnv(t)
			env.LocalAppData = filepath.Join(env.Home, "AppData", "Local")
			dir := env.expandHome(r.Paths[0])
			old := time.Now().Add(-4 * time.Hour)
			recent := time.Now().Add(-10 * time.Minute)
			files := map[string]time.Time{
				"ab/abc123-a": old, "ab/abc123-d": old, "ab/new-a": recent,
				"trim.txt": old, "README": old, "testexpire.txt": old,
			}
			for f, mt := range files {
				p := filepath.Join(dir, f)
				mkfile(t, p, 8192)
				if err := chtimes(p, mt, mt); err != nil {
					t.Fatal(err)
				}
			}
			items, _ := Collect([]Rule{r}, env, nil)
			if len(items) != 1 || len(items[0].Paths) != 2 {
				t.Fatalf("items = %+v, want 2 stale cache files", items)
			}
			Delete(items[0], env, nil)
			for f, want := range map[string]bool{"ab/abc123-a": false, "ab/abc123-d": false, "ab/new-a": true,
				"trim.txt": true, "README": true, "testexpire.txt": true} {
				if exists(filepath.Join(dir, f)) != want {
					t.Errorf("%s exists=%v, want %v", f, !want, want)
				}
			}
		})
	}
}

// 같은 id는 OS가 달라도 같은 그룹이다 — safe는 전부 지워도 되는 것이고 review는 사람이 고르는 것이라,
// 한 OS에서만 느슨하게 분류하면 같은 도구가 OS마다 다르게 취급된다(docs/tasks/20261229-windows-clean.md).
func TestWindowsRulesKeepTheGroupOfTheSameIDElsewhere(t *testing.T) {
	groups := func(data []byte) map[string]Group {
		var rules []Rule
		if err := yaml.Unmarshal(data, &rules); err != nil {
			t.Fatal(err)
		}
		m := map[string]Group{}
		for _, r := range rules {
			m[r.ID] = r.Group
		}
		return m
	}
	win := groups(windowsRules)
	shared := 0
	for name, data := range map[string][]byte{"darwin": darwinRules, "linux": linuxRules} {
		for id, g := range groups(data) {
			wg, ok := win[id]
			if !ok || g == "" || wg == "" {
				continue
			}
			shared++
			if wg != g {
				t.Errorf("%s: group is %q on windows but %q on %s", id, wg, g, name)
			}
		}
	}
	if shared == 0 {
		t.Error("no rule id is shared with the other catalogs, so nothing was compared")
	}
}

func TestLinuxRulesHaveWSLDevCaches(t *testing.T) {
	var rules []Rule
	if err := yaml.Unmarshal(linuxRules, &rules); err != nil {
		t.Fatal(err)
	}
	groups := map[string]Group{}
	for _, r := range rules {
		groups[r.ID] = r.Group
	}
	want := map[string]Group{
		"pip-cache": GroupSafe, "yarn-cache": GroupSafe, "vscode-server-old": GroupSafe,
		"vscode-server-logs": GroupSafe, "maven-repo": GroupReview, "cargo-registry": GroupReview,
		"gradle-wrapper-old": GroupReview, "tmp-old": GroupReview,
	}
	for id, g := range want {
		if groups[id] != g {
			t.Errorf("%s group = %q, want %q", id, groups[id], g)
		}
	}
}

// 부분 정리 규칙(action: files)이 같은 경로(또는 그 아래)를 통째로 다루는 다른 규칙과 겹치면
// keep_nested가 켜져 있어야 한다(older_than이 있는 통째 규칙은 오래됐을 때만 후보라 제외). 없으면 dedupe가 파일을 전부 통째 규칙 몫으로 돌려 항목째 목록에서 빠진다.
func TestFilesRulesOverlappingWholeRulesKeepNested(t *testing.T) {
	for goos, data := range map[string][]byte{"darwin": darwinRules, "linux": linuxRules, "windows": windowsRules} {
		t.Run(goos, func(t *testing.T) {
			var rules []Rule
			if err := yaml.Unmarshal(data, &rules); err != nil {
				t.Fatal(err)
			}
			covers := func(root, p string) bool {
				root, p = filepath.Clean(root), filepath.Clean(p)
				return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
			}
			for _, f := range rules {
				if f.Action != ActionFiles || f.KeepNested {
					continue
				}
				for _, w := range rules {
					if w.ID == f.ID || w.Action == ActionFiles || w.Action == ActionManual || w.Action == "" || w.OlderThan > 0 {
						continue
					}
					for _, wp := range w.Paths {
						for _, fp := range f.Paths {
							if covers(wp, fp) {
								t.Errorf("%s (files) overlaps %s at %s — keep_nested: true is required", f.ID, w.ID, fp)
							}
						}
					}
				}
			}
		})
	}
}
