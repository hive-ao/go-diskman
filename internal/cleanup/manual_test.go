// @author Seok Kyun. Choi.
// @since 2026-11-27
package cleanup

import (
	"os"
	"path/filepath"
	"testing"
)

func manualRule(paths ...string) *Rule {
	return &Rule{ID: "m", Name: "m", Group: GroupManual, Action: ActionManual, Paths: paths,
		ManualCommand: "sudo true", Reason: "테스트"}
}

func TestCollectManualMeasuresAndKeepsCommand(t *testing.T) {
	dir := t.TempDir()
	mkfile(t, filepath.Join(dir, "a", "x"), 8192)
	items, _ := Collect([]Rule{*manualRule(dir)}, testEnv(t), nil)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Status != StatusManual || it.Command != "sudo true" || it.Size < 8192 || it.SizeMin || it.SizeUnknown {
		t.Errorf("item = %+v", it)
	}
}

func TestCollectManualOmitsEmptyAndMissing(t *testing.T) {
	empty := t.TempDir()
	items, _ := Collect([]Rule{*manualRule(empty, filepath.Join(empty, "nope"))}, testEnv(t), nil)
	if len(items) != 0 {
		t.Errorf("items = %+v, want none", items)
	}
}

func TestCollectManualNameGlobCountsOnlyMatches(t *testing.T) {
	dir := t.TempDir()
	mkfile(t, filepath.Join(dir, "sub", "old.gz"), 8192)
	mkfile(t, filepath.Join(dir, "syslog.1"), 8192)
	mkfile(t, filepath.Join(dir, "syslog"), 1<<20)
	r := manualRule(dir)
	r.NameGlob = []string{"*.gz", "*.[0-9]"}
	items, _ := Collect([]Rule{*r}, testEnv(t), nil)
	if len(items) != 1 || items[0].Size < 16384 || items[0].Size >= 1<<20 {
		t.Fatalf("items = %+v, want only the two rotated files", items)
	}
}

func TestCollectManualPermissionDeniedIsMinimum(t *testing.T) {
	skipOnWindows(t, "Windows에는 chmod 000이 없다")
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	mkfile(t, filepath.Join(dir, "readable"), 8192)
	locked := filepath.Join(dir, "locked")
	mkfile(t, filepath.Join(locked, "secret"), 8192)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	items, _ := Collect([]Rule{*manualRule(dir)}, testEnv(t), nil)
	if len(items) != 1 || !items[0].SizeMin || items[0].SizeUnknown || items[0].Size < 8192 {
		t.Fatalf("items = %+v, want a lower-bound size", items)
	}
}

func TestCollectManualUnreadableHasNoSize(t *testing.T) {
	skipOnWindows(t, "Windows에는 chmod 000이 없다")
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := t.TempDir()
	mkfile(t, filepath.Join(dir, "secret"), 8192)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

	items, _ := Collect([]Rule{*manualRule(dir)}, testEnv(t), nil)
	if len(items) != 1 || !items[0].SizeUnknown || items[0].Size != 0 || items[0].Command == "" {
		t.Fatalf("items = %+v, want command without size", items)
	}
}

func TestDeleteNeverRunsManualItem(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, "keep")
	mkfile(t, filepath.Join(dir, "x"), 4096)
	r := manualRule(dir)
	r.ManualCommand = "touch " + filepath.Join(env.Home, "ran")
	items, _ := Collect([]Rule{*r}, env, nil)
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	for _, it := range []Item{items[0], {Rule: r, Paths: []string{dir}, Status: StatusReady}} {
		res := Delete(it, env, nil)
		if res.Outcome != "skipped" || res.Reason != ManualSkipReason || res.Freed != 0 {
			t.Errorf("result = %+v", res)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "x")); err != nil {
		t.Errorf("file was deleted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(env.Home, "ran")); err == nil {
		t.Error("manual command was executed")
	}
}

func TestManualItemDoesNotHideOrEatOtherItems(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, "c")
	mkfile(t, filepath.Join(dir, "x"), 4096)
	rules := []Rule{*manualRule(dir),
		{ID: "real", Group: GroupSafe, Action: ActionContents, Paths: []string{dir}, Reason: "t"}}
	items, _ := Collect(rules, env, nil)
	if len(items) != 2 {
		t.Fatalf("items = %+v, want the manual and the real item", items)
	}
}

func TestLoadManualRuleValidation(t *testing.T) {
	ok := "- id: m\n  name: m\n  action: manual\n  paths: [/var/crash]\n  manual_command: sudo rm -f /var/crash/*\n  reason: r\n"
	rules, err := decodeRules([]byte(ok))
	if err != nil || len(rules) != 1 || rules[0].Group != GroupManual {
		t.Fatalf("rules = %+v err = %v", rules, err)
	}
	bad := map[string]string{
		"no command":     "- id: m\n  action: manual\n  paths: [/x]\n  reason: r\n",
		"has command":    ok + "  command: [rm, -rf, /]\n",
		"has older_than": ok + "  older_than: 7d\n",
		"has group":      ok + "  group: safe\n",
		"no paths":       "- id: m\n  action: manual\n  manual_command: sudo x\n  reason: r\n",
		"on other kind":  "- id: m\n  group: safe\n  action: contents\n  paths: [~/x]\n  manual_command: sudo x\n  reason: r\n",
	}
	for name, body := range bad {
		if _, err := decodeRules([]byte(body)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
