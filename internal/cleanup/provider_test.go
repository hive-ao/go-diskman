// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"path/filepath"
	"testing"
)

func TestParseDockerDF(t *testing.T) {
	out := []byte(`{"Active":"13","Reclaimable":"21.55GB (45%)","Size":"47.25GB","TotalCount":"60","Type":"Images"}
{"Active":"0","Reclaimable":"491.7MB","Size":"22.81GB","TotalCount":"185","Type":"Build Cache"}
{"Active":"0","Reclaimable":"0B","Size":"0B","TotalCount":"0","Type":"Containers"}
`)
	cases := map[string]int64{"Images": 21_550_000_000, "Build Cache": 491_700_000, "Containers": 0}
	for typ, want := range cases {
		got, err := parseDockerDF(out, typ)
		if err != nil || got != want {
			t.Errorf("parseDockerDF(%q) = %d, %v; want %d", typ, got, err, want)
		}
	}
	if _, err := parseDockerDF(out, "Nope"); err == nil {
		t.Error("unknown type must fail")
	}
}

func TestParseDockerReclaimed(t *testing.T) {
	got := parseDockerReclaimed([]byte("Deleted build cache objects:\nabc\n\nTotal reclaimed space: 21.03GB\n"))
	if got != 21_030_000_000 {
		t.Errorf("parseDockerReclaimed = %d, want 21030000000", got)
	}
}

func TestJetBrainsOldVersions(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "Library", "Application Support", "JetBrains")
	for _, v := range []string{"IntelliJIdea2025.3", "IntelliJIdea2026.1", "GoLand2025.2", "Toolbox"} {
		mkfile(t, filepath.Join(root, v, "f"), 4096)
	}
	r := &Rule{ID: "jetbrains-old-versions", Group: GroupReview, Provider: "jetbrains-old-versions"}

	items, err := jetbrainsProvider{}.Collect(r, env)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Paths[0] != filepath.Join(root, "IntelliJIdea2025.3") || items[0].Size == 0 {
		t.Errorf("items = %+v, want only IntelliJIdea2025.3 with size", items)
	}
}
