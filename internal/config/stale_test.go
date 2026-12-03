// @author Seok Kyun. Choi.
// @since 2026-12-03
package config

import (
	"reflect"
	"testing"
	"time"
)

func TestLoadStaleDefaults(t *testing.T) {
	want := Stale{
		Enabled:   true,
		Paths:     []string{"~/Downloads", "~/Desktop", "~/Documents"},
		OlderThan: 180 * 24 * time.Hour,
		MinSize:   500 << 20,
	}
	for name, dir := range map[string]string{
		"missing file":     t.TempDir(),
		"no stale section": writeConfig(t, "agent:\n  delete_requires_tty: true\n"),
		"empty section":    writeConfig(t, "stale: {}\n"),
	} {
		got, err := LoadStale(dir)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: LoadStale = %+v, %v; want %+v", name, got, err, want)
		}
	}
}

func TestLoadStaleOverrides(t *testing.T) {
	dir := writeConfig(t, "stale:\n  enabled: false\n  paths: [/Volumes/Develop/archive, ~/work]\n"+
		"  older_than: 30d\n  min_size: 1.5GB\n  exclude: [\"*.keep\", ~/work/now]\n")
	got, err := LoadStale(dir)
	want := Stale{
		Enabled:   false,
		Paths:     []string{"/Volumes/Develop/archive", "~/work"},
		OlderThan: 30 * 24 * time.Hour,
		MinSize:   3 << 29,
		Exclude:   []string{"*.keep", "~/work/now"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("LoadStale = %+v, %v; want %+v", got, err, want)
	}

	// An explicit empty list replaces the default paths too.
	got, err = LoadStale(writeConfig(t, "stale:\n  paths: []\n"))
	if err != nil || len(got.Paths) != 0 {
		t.Errorf("paths: [] gave %v, %v", got.Paths, err)
	}
}

func TestLoadStaleRejectsUnknownKey(t *testing.T) {
	got, err := LoadStale(writeConfig(t, "stale:\n  path: [~/Downloads]\n"))
	if err == nil || got.Enabled || len(got.Paths) != 0 {
		t.Errorf("LoadStale = %+v, %v; want an error and a disabled Stale", got, err)
	}
}

func TestLoadStaleBadDuration(t *testing.T) {
	for _, content := range []string{
		"stale:\n  older_than: 6months\n",
		"stale:\n  older_than: -3d\n",
		"stale:\n  min_size: 500XB\n",
		"stale:\n  min_size: big\n",
		"stale:\n  min_size: -1MB\n",
		"stale:\n  paths: [Downloads]\n",
		"stale:\n  paths: [\"~/Down*\"]\n",
		"stale:\n  paths: [\"\"]\n",
	} {
		if got, err := LoadStale(writeConfig(t, content)); err == nil || got.Enabled {
			t.Errorf("%q: LoadStale = %+v, %v; want an error", content, got, err)
		}
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"0": 0, "4096": 4096, "1KB": 1024, "1kb": 1024, "500MB": 500 << 20, "2 GB": 2 << 30, "1TB": 1 << 40, "10B": 10, "0.5KB": 512,
	} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "MB", "1K", "1 M B", "-1", "1e30TB"} {
		if got, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) = %d; want an error", in, got)
		}
	}
}
