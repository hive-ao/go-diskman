// @author Seok Kyun. Choi.
// @since 2026-12-04
package cleanup

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

func browseEnv(t *testing.T) (Env, *fakeTrasher) {
	t.Helper()
	env := staleEnv(t)
	trasher := &fakeTrasher{}
	env.Trasher = trasher
	return env, trasher
}

func TestTrashBrowseMovesFileAndFolder(t *testing.T) {
	env, trasher := browseEnv(t)
	file := filepath.Join(env.Home, "work", "a.bin")
	dir := filepath.Join(env.Home, "work", "proj")
	mkfile(t, file, 64*1024)
	mkfile(t, filepath.Join(dir, "data.bin"), 64*1024)
	mkfile(t, filepath.Join(dir, "sub", "more.bin"), 64*1024)

	for _, p := range []string{file, dir} {
		if why := BrowseBlocked(p, nil, env); why != "" {
			t.Errorf("BrowseBlocked(%s) = %q, want pickable", p, why)
		}
		usage, err := diskusage.Measure(p)
		if err != nil {
			t.Fatal(err)
		}
		res := TrashBrowse(p, nil, env)
		if res.Outcome != OutcomeTrashed || res.Trashed != usage.Size || res.Freed != 0 || res.ID != BrowseID || res.Reason != "" {
			t.Errorf("%s: result = %+v, want trashed %d", p, res, usage.Size)
		}
	}
	if len(trasher.calls) != 2 || trasher.calls[0] != file || trasher.calls[1] != dir {
		t.Errorf("trashed %v", trasher.calls)
	}
}

func TestTrashBrowseRefusesGuardedPaths(t *testing.T) {
	skipOnWindows(t, "stale(오래되고 큰 항목)은 Windows에서 아직 지원하지 않는다")
	env, trasher := browseEnv(t)
	appData := filepath.Join(env.Home, staleHomeForbidden(runtime.GOOS)[0], "app", "state.db")
	mkfile(t, appData, 4096)
	mkfile(t, filepath.Join(env.Home, "Documents", "note.txt"), 4096)
	mkfile(t, filepath.Join(env.Home, "work", "keep", "secret.bin"), 4096)
	mkfile(t, filepath.Join(env.Home, "work", "holder", "node_modules", "x.js"), 4096)
	mkfile(t, filepath.Join(env.Home, "work", "real.bin"), 4096)
	link := filepath.Join(env.Home, "work", "link")
	if err := os.Symlink(filepath.Join(env.Home, "work", "real.bin"), link); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(realPath(t.TempDir()), "elsewhere.bin")
	mkfile(t, outside, 4096)

	clean, err := NewExcluder([]string{"~/work/keep"}, env.Home)
	if err != nil {
		t.Fatal(err)
	}
	env.Exclude = clean
	staleEx, err := NewExcluder([]string{"node_modules"}, env.Home)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, path, reason string
		quick              bool // BrowseBlocked already refuses it
	}{
		{"home itself", env.Home, "금지 경로", true},
		{"app data", appData, "담을 수 없는 경로", true},
		{"app data folder", filepath.Dir(appData), "담을 수 없는 경로", true},
		{"Documents itself", filepath.Join(env.Home, "Documents"), "금지 경로", true},
		{"outside home", outside, "허용 범위 밖", true},
		{"symlink", link, "심볼릭 링크", true},
		{"clean.exclude", filepath.Join(env.Home, "work", "keep"), "제외 설정", true},
		{"stale.exclude", filepath.Join(env.Home, "work", "holder", "node_modules"), "제외 설정", true},
		{"holds excluded", filepath.Join(env.Home, "work", "holder"), "제외 경로를 품어", false},
		{"holds excluded deeper", filepath.Join(env.Home, "work"), "제외 경로를 품어", false},
		{"missing", filepath.Join(env.Home, "work", "gone"), "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if blocked := BrowseBlocked(c.path, staleEx, env) != ""; blocked != c.quick {
				t.Errorf("BrowseBlocked = %v, want %v", blocked, c.quick)
			}
			wantSkipped(t, TrashBrowse(c.path, staleEx, env), trasher, c.reason)
		})
	}
}

func TestTrashBrowseRefusesMountInside(t *testing.T) {
	env, trasher := browseEnv(t)
	dir := filepath.Join(env.Home, "work")
	mkfile(t, filepath.Join(dir, "a.bin"), 4096)

	prev := isMountPoint
	isMountPoint = func(p string) bool { return p == dir }
	t.Cleanup(func() { isMountPoint = prev })
	wantSkipped(t, TrashBrowse(dir, nil, env), trasher, "마운트 지점")
}

// A failed move is reported and never replaced by a deletion.
func TestTrashBrowseNeverDeletes(t *testing.T) {
	env, trasher := browseEnv(t)
	file := filepath.Join(env.Home, "work", "a.bin")
	mkfile(t, file, 4096)

	trasher.err = errors.New("boom")
	if res := TrashBrowse(file, nil, env); res.Outcome != "error" || res.Trashed != 0 {
		t.Errorf("result = %+v, want error", res)
	}
	trasher.err = ErrTrashOtherDevice
	if res := TrashBrowse(file, nil, env); res.Outcome != "skipped" || res.Trashed != 0 {
		t.Errorf("result = %+v, want skipped", res)
	}
	if _, err := os.Lstat(file); err != nil {
		t.Errorf("the file must stay where it is: %v", err)
	}
}
