// @author Seok Kyun. Choi.
// @since 2026-12-29
package cleanup

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// windowsEnv is a profile laid out the way Windows does it, under a temp
// folder. The tests below run it on every system: the catalog and the way it
// is read do not depend on the one they run on.
func windowsEnv(t *testing.T) Env {
	t.Helper()
	env := testEnv(t)
	env.LocalAppData = filepath.Join(env.Home, "AppData", "Local")
	env.TmpDir = filepath.Join(env.LocalAppData, "Temp")
	env.SystemRoot = filepath.Join(env.Home, "FakeWindows")
	return env
}

func windowsItems(t *testing.T, env Env) ([]Item, []string) {
	t.Helper()
	rules, err := loadRules(windowsRules, env, lookAll)
	if err != nil {
		t.Fatal(err)
	}
	return Collect(rules, env, nil)
}

func TestWindowsCatalogFindsAndClearsTheCaches(t *testing.T) {
	env := windowsEnv(t)
	local := env.LocalAppData
	chrome := filepath.Join(local, "Google", "Chrome", "User Data")
	caches := map[string][]string{
		"npm-cache":           {filepath.Join(local, "npm-cache", "_cacache", "a")},
		"npx-cache":           {filepath.Join(local, "npm-cache", "_npx", "b")},
		"gradle-caches":       {filepath.Join(env.Home, ".gradle", "caches", "c")},
		"pnpm-metadata-cache": {filepath.Join(local, "pnpm-cache", "d")},
		"chrome-cache": {
			filepath.Join(chrome, "Default", "Cache", "e"),
			filepath.Join(chrome, "Profile 1", "Code Cache", "f"),
		},
		"edge-cache": {filepath.Join(local, "Microsoft", "Edge", "User Data", "Default", "GPUCache", "g")},
	}
	for _, files := range caches {
		for _, f := range files {
			mkfile(t, f, 4096)
		}
	}
	cookies := filepath.Join(chrome, "Default", "Network", "Cookies")
	mkfile(t, cookies, 4096)

	items, skipped := windowsItems(t, env)

	for _, s := range skipped {
		for _, refused := range []string{"허용 범위", "금지 경로", "심볼릭", "junction", "마운트"} {
			if strings.Contains(s, refused) {
				t.Errorf("the guard refused a path of the catalog: %s", s)
			}
		}
	}
	byID := map[string]Item{}
	for _, it := range items {
		byID[it.Rule.ID] = it
	}
	for id, files := range caches {
		it, ok := byID[id]
		if !ok {
			t.Errorf("%s: not listed, want its cache found", id)
			continue
		}
		if it.Rule.Group != GroupSafe {
			t.Errorf("%s: group = %q, want safe", id, it.Rule.Group)
		}
		res := Delete(it, env, nil)
		if res.Outcome != "ok" || res.Freed <= 0 {
			t.Errorf("%s: result = %+v, want ok with freed bytes", id, res)
		}
		for _, f := range files {
			if exists(f) {
				t.Errorf("%s: %s is still there", id, f)
			}
		}
	}
	if !exists(cookies) {
		t.Error("Chrome's cookies are not cache and must survive")
	}
	if !exists(filepath.Join(local, "npm-cache", "_cacache")) {
		t.Error("a contents rule keeps the cache folder itself")
	}
}

// Playwright MCP keeps a browser profile (logins) beside the browser builds:
// the rule takes the builds and leaves everything else in the folder.
func TestWindowsCatalogPlaywrightRuleLeavesTheBrowserProfiles(t *testing.T) {
	env := windowsEnv(t)
	root := filepath.Join(env.LocalAppData, "ms-playwright")
	builds := []string{"chromium-1148", "chromium_headless_shell-1148", "ffmpeg-1011", "firefox-1488", "webkit-2140"}
	keep := []string{filepath.Join(root, "mcp-chrome-8f3a", "Default", "Cookies"), filepath.Join(root, ".links", "x")}
	for _, b := range builds {
		mkfile(t, filepath.Join(root, b, "bin", "f"), 4096)
	}
	for _, k := range keep {
		mkfile(t, k, 4096)
	}

	items, _ := windowsItems(t, env)

	var it *Item
	for i := range items {
		if items[i].Rule.ID == "playwright-browsers" {
			it = &items[i]
		}
	}
	if it == nil || it.Rule.Group != GroupReview || len(it.Paths) != len(builds) {
		t.Fatalf("playwright item = %+v, want one review item with the %d browser builds", it, len(builds))
	}
	if res := Delete(*it, env, nil); res.Outcome != "ok" {
		t.Fatalf("result = %+v, want ok", res)
	}
	for _, b := range builds {
		if exists(filepath.Join(root, b)) {
			t.Errorf("browser build %s should be gone", b)
		}
	}
	for _, k := range keep {
		if !exists(k) {
			t.Errorf("%s is not a browser build and must survive", k)
		}
	}
}

func TestWindowsCatalogTmpOldTakesOnlyOldEntries(t *testing.T) {
	env := windowsEnv(t)
	oldEntry := filepath.Join(env.TmpDir, "old-install")
	freshEntry := filepath.Join(env.TmpDir, "fresh-install")
	mkfile(t, filepath.Join(oldEntry, "setup.log"), 4096)
	mkfile(t, filepath.Join(freshEntry, "setup.log"), 4096)
	touchTree(t, oldEntry, time.Now().Add(-14*24*time.Hour))
	if !ownedByMe(oldEntry) {
		t.Skip("this process does not own what it creates (an elevated shell?)")
	}

	items, _ := windowsItems(t, env)

	var tmp *Item
	for i := range items {
		if items[i].Rule.ID == "tmp-old" {
			tmp = &items[i]
		}
	}
	if tmp == nil || tmp.Rule.Group != GroupReview {
		t.Fatalf("tmp-old item = %+v, want a review item", tmp)
	}
	if len(tmp.Paths) != 1 || tmp.Paths[0] != oldEntry {
		t.Fatalf("paths = %v, want only the old entry", tmp.Paths)
	}
	if res := Delete(*tmp, env, nil); res.Outcome != "ok" {
		t.Errorf("result = %+v, want ok", res)
	}
	if exists(oldEntry) || !exists(freshEntry) {
		t.Errorf("old entry exists = %v, fresh entry exists = %v; want old gone, fresh kept", exists(oldEntry), exists(freshEntry))
	}
}

func TestWindowsCatalogManualItemsAreShownNotDeleted(t *testing.T) {
	env := windowsEnv(t)
	files := []string{
		filepath.Join(env.SystemRoot, "Temp", "x"),
		filepath.Join(env.SystemRoot, "SoftwareDistribution", "Download", "y"),
		filepath.Join(env.TmpDir, "95A13DC4-3A3E-4E33-B1A7-048AAE379477", "swap.vhdx"),
	}
	for _, f := range files {
		mkfile(t, f, 4096)
	}

	items, _ := windowsItems(t, env)

	want := map[string]string{"windows-temp": "Remove-Item", "windows-update-download": "Stop-Service", "wsl-swap": "wsl --shutdown"}
	for _, it := range items {
		cmd, ok := want[it.Rule.ID]
		if !ok {
			continue
		}
		if it.Status != StatusManual || !strings.Contains(it.Command, cmd) {
			t.Errorf("%s: status %q, command %q, want a manual item carrying %q", it.Rule.ID, it.Status, it.Command, cmd)
		}
		if res := Delete(it, env, nil); res.Outcome != "skipped" {
			t.Errorf("%s: result = %+v, a manual item is never run or deleted", it.Rule.ID, res)
		}
		delete(want, it.Rule.ID)
	}
	if len(want) != 0 {
		t.Errorf("not listed as manual items: %v", want)
	}
	for _, f := range files {
		if !exists(f) {
			t.Errorf("%s must still exist", f)
		}
	}
}
