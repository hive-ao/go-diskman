// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestDefaultRulesValid(t *testing.T) {
	for goos, data := range map[string][]byte{"darwin": darwinRules, "linux": linuxRules} {
		t.Run(goos, func(t *testing.T) { checkDefaultRules(t, data) })
	}
}

func checkDefaultRules(t *testing.T, data []byte) {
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
		if r.Group != GroupSafe && r.Group != GroupReview {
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
