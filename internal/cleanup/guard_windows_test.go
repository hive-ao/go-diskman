// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// Records what Go reports for a junction on this machine, and that isLink
// sees it whatever the mode bits say: deleting through a junction that looks
// like a folder would empty the folder it points to.
func TestIsLinkSeesAJunctionButNotAFolder(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	mkJunction(t, target, link)

	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("junction: Mode=%v IsDir=%v", info.Mode(), info.IsDir())
	if !isLink(info) {
		t.Errorf("a junction must count as a link (mode %v)", info.Mode())
	}
	plain, err := os.Lstat(target)
	if err != nil {
		t.Fatal(err)
	}
	if isLink(plain) {
		t.Error("a plain folder is not a link")
	}
}

func TestCheckPathRefusesAJunction(t *testing.T) {
	env := testEnv(t)
	mkfile(t, filepath.Join(env.Home, "Documents", "keep.txt"), 100)
	link := filepath.Join(env.Home, ".cache", "tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	mkJunction(t, filepath.Join(env.Home, "Documents"), link)

	if err := checkPath(link, env); err == nil {
		t.Error("a junction must not be a target")
	}
}

// EvalSymlinks does not resolve a junction, so a path behind one looks like it
// lies below Home. checkAncestors is what sees through it.
func TestCheckPathRefusesAPathBehindAJunction(t *testing.T) {
	env := testEnv(t)
	outside := t.TempDir()
	mkfile(t, filepath.Join(outside, "cache", "f"), 100)
	if err := os.MkdirAll(env.Home, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(env.Home, "AppData")
	mkJunction(t, outside, link)

	err := checkPath(filepath.Join(link, "cache"), env)
	if err == nil || !strings.Contains(err.Error(), "junction") {
		t.Errorf("err = %v, want a refusal naming the junction above the path", err)
	}
}

// shortPath is the 8.3 name of an existing path, or p when the volume makes none.
func shortPath(t *testing.T, p string) string {
	t.Helper()
	in, err := windows.UTF16PtrFromString(p)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) >= len(buf) {
		return p
	}
	return windows.UTF16ToString(buf[:n])
}

// The same Home spelled in its 8.3 form (one environment variable short, another
// long) must not turn the junction check off: the path below it is judged by
// where it really lies.
func TestCheckPathRefusesAJunctionWhenHomeIsSpelledInShortForm(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "AVeryLongHomeDirectoryNameForTheShortFormTest")
	outside := t.TempDir()
	mkfile(t, filepath.Join(outside, "cache", "f"), 100)
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "Linky")
	mkJunction(t, outside, link)
	short := shortPath(t, home)
	if short == home {
		t.Skip("this volume makes no 8.3 names, so there is no short spelling to test")
	}

	if within(filepath.Join(link, "cache"), short) {
		t.Fatal("test setup: the long path must not lie below the short Home by a plain string compare")
	}
	env := Env{Home: short, TmpDir: filepath.Join(short, "tmp")}
	err := checkPath(filepath.Join(link, "cache"), env) // the path in its long spelling
	if err == nil || !strings.Contains(err.Error(), "junction") {
		t.Errorf("err = %v, want a refusal naming the junction (Home %q, path %q)", err, short, filepath.Join(link, "cache"))
	}
}

// A path in Temp still lies below Home: a junction at AppData\Local (a PC with
// its AppData moved to another drive) must be seen, not skipped because the
// walk upward would otherwise stop at Temp.
func TestCheckPathRefusesAJunctionAboveTemp(t *testing.T) {
	env := testEnv(t)
	elsewhere := t.TempDir()
	mkfile(t, filepath.Join(elsewhere, "Temp", "old", "f"), 100)
	if err := os.MkdirAll(filepath.Join(env.Home, "AppData"), 0o755); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(env.Home, "AppData", "Local")
	mkJunction(t, elsewhere, local)
	env.LocalAppData = local
	env.TmpDir = filepath.Join(local, "Temp")

	err := checkPath(filepath.Join(env.TmpDir, "old"), env)
	if err == nil || !strings.Contains(err.Error(), "junction") {
		t.Errorf("err = %v, want a refusal naming the junction at AppData\\Local", err)
	}
}

func TestCheckPathAcceptsAPlainPathBelowTemp(t *testing.T) {
	env := testEnv(t)
	env.LocalAppData = filepath.Join(env.Home, "AppData", "Local")
	env.TmpDir = filepath.Join(env.LocalAppData, "Temp")
	mkfile(t, filepath.Join(env.TmpDir, "old", "f"), 100)

	if err := checkPath(filepath.Join(env.TmpDir, "old"), env); err != nil {
		t.Errorf("a plain Temp entry was refused: %v", err)
	}
}

func TestDeleteContentsDoesNotFollowAJunction(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".cache", "tool")
	target := filepath.Join(env.Home, "Documents", "keep.txt")
	mkfile(t, target, 4096)
	mkfile(t, filepath.Join(dir, "junk"), 4096)
	mkJunction(t, filepath.Dir(target), filepath.Join(dir, "docs"))

	res := Delete(Item{Rule: &Rule{ID: "tool", Action: ActionContents}, Paths: []string{dir}}, env, nil)

	if !exists(target) {
		t.Error("a file behind a junction must survive")
	}
	if exists(filepath.Join(dir, "docs")) {
		t.Error("the junction itself should be removed")
	}
	if exists(filepath.Join(dir, "junk")) {
		t.Error("plain content should be deleted")
	}
	if res.Outcome != "ok" || res.Freed != 4096 {
		t.Errorf("result = %+v, want ok freeing only the junk (4096): the junction's target must not be measured", res)
	}
}

func TestDeleteLeavesAFileAnotherProcessHoldsAndDeletesTheRest(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".cache", "tool")
	held := filepath.Join(dir, "sub", "held.bin")
	mkfile(t, held, 4096)
	mkfile(t, filepath.Join(dir, "sub", "other.bin"), 4096)
	mkfile(t, filepath.Join(dir, "free.bin"), 4096)
	f, err := os.Open(held) // Go opens without FILE_SHARE_DELETE: nobody can delete it now
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	res := Delete(Item{Rule: &Rule{ID: "tool", Action: ActionContents}, Paths: []string{dir}}, env, nil)

	if res.Outcome != "ok" {
		t.Errorf("result = %+v, want ok: a held file is left alone, it is not an error", res)
	}
	if !exists(held) {
		t.Error("the held file must stay")
	}
	for _, gone := range []string{filepath.Join("sub", "other.bin"), "free.bin"} {
		if exists(filepath.Join(dir, gone)) {
			t.Errorf("%s should have been deleted although a sibling is held", gone)
		}
	}
	if res.Freed != 8192 {
		t.Errorf("Freed = %d, want 8192 (the two files that could go)", res.Freed)
	}
}

// The Go module cache is read-only on purpose; clearing it must work.
func TestDeleteRemovesReadOnlyFiles(t *testing.T) {
	env := testEnv(t)
	root := filepath.Join(env.Home, "go", "pkg", "mod")
	f := filepath.Join(root, "x@v1", "f.go")
	mkfile(t, f, 100)
	if err := os.Chmod(f, 0o444); err != nil {
		t.Fatal(err)
	}

	res := Delete(Item{Rule: &Rule{ID: "mod", Action: ActionContents}, Paths: []string{root}}, env, nil)

	if res.Outcome != "ok" || exists(f) || exists(filepath.Dir(f)) {
		t.Errorf("result = %+v, want the read-only file and its folder gone", res)
	}
}

func TestDeleteReachesPathsLongerThan260Characters(t *testing.T) {
	env := testEnv(t)
	dir := filepath.Join(env.Home, ".cache", "tool")
	deep := dir
	for range 8 {
		deep = filepath.Join(deep, strings.Repeat("d", 40))
	}
	if len(deep) < 300 {
		t.Fatalf("path is only %d characters, too short for this test", len(deep))
	}
	mkfile(t, filepath.Join(deep, "f"), 100)

	res := Delete(Item{Rule: &Rule{ID: "tool", Action: ActionContents}, Paths: []string{dir}}, env, nil)

	entries, _ := os.ReadDir(dir)
	if res.Outcome != "ok" || len(entries) != 0 {
		t.Errorf("result = %+v, entries left = %v, want the deep tree gone", res, entries)
	}
}

func TestOwnedByMe(t *testing.T) {
	if windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("관리자 권한으로 만든 파일은 Administrators 소유라 이 시험이 맞지 않는다")
	}
	mine := filepath.Join(t.TempDir(), "mine")
	if err := os.WriteFile(mine, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !ownedByMe(mine) {
		t.Error("a file I just made must be mine")
	}
	if ownedByMe(filepath.Join(t.TempDir(), "missing")) {
		t.Error("a path that does not exist is not mine")
	}
	system := filepath.Join(os.Getenv("SystemRoot"), "System32", "kernel32.dll")
	if _, err := os.Stat(system); err == nil && ownedByMe(system) {
		t.Error("a system file must not be mine")
	}
}

func TestPathComparisonIgnoresCaseAndSlashDirection(t *testing.T) {
	if !samePath(`C:\Users\Me`, `c:/users/me`) {
		t.Error("samePath must ignore case and slash direction")
	}
	if !within(`C:/Users/Me/x`, `c:\users\me`) {
		t.Error("within must ignore case and slash direction")
	}
	if within(`C:\Users\Me`, `c:\users\me`) {
		t.Error("a path is not strictly below itself")
	}
	if within(`C:\Users\Merge`, `C:\Users\Me`) {
		t.Error("a longer folder name is not below a shorter one")
	}
}

func TestIsTopPathEndsAtTheDriveRoot(t *testing.T) {
	for _, p := range []string{`C:\`, `\`, `.`, `/`} {
		if !isTopPath(p) {
			t.Errorf("isTopPath(%q) = false, want true", p)
		}
	}
	for _, p := range []string{`C:\Users`, `C:\Users\me`} {
		if isTopPath(p) {
			t.Errorf("isTopPath(%q) = true, want false", p)
		}
	}
	// A climb with filepath.Dir must end; before isTopPath it never did here.
	n := 0
	for q := `C:\a\b\c`; !isTopPath(q); q = filepath.Dir(q) {
		if n++; n > 10 {
			t.Fatal("climbing to the drive root did not end")
		}
	}
}

func TestPlatformEnvUsesTheStandardTempFolder(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("TEMP", `C:\`)
	t.Setenv("TMP", `C:\`)

	env := DefaultEnv()

	if want := filepath.Join(local, "Temp"); env.TmpDir != want {
		t.Errorf("TmpDir = %q, want %q whatever TEMP says: a temp rule must never walk C:\\", env.TmpDir, want)
	}
	if env.LocalAppData != local {
		t.Errorf("LocalAppData = %q, want %q", env.LocalAppData, local)
	}
	if env.SystemRoot == "" {
		t.Error("SystemRoot is empty")
	}
}

// A pattern that can never match must be an error, not a silent no-op: the
// thing it was meant to keep would be deleted without a word.
func TestExcluderRefusesPatternsThatCouldNeverMatch(t *testing.T) {
	home := t.TempDir()
	for _, pattern := range []string{
		"~\temp\new",            // a YAML double-quoted "~\temp\new": tab and newline
		`\\?\C:\Users\me\Keep`,  // the extended prefix never appears in a walked path
		`\Users\me\Keep`,        // rooted, with no drive letter
		`/c/Users/me/Keep`,      // the Git Bash spelling of C:\Users\me\Keep
		`Keep.`,                 // Windows drops the dot: it names Keep
		`~\Documents\Keep \sub`, // a space before the separator is dropped the same way
		`~\x\..\y`,              // a walked path has no ".." component: never matches
		`~\Documents\.`,         // ... nor a "." one
		`..`,
	} {
		if _, err := NewExcluder([]string{pattern}, home); err == nil {
			t.Errorf("pattern %q was accepted, want an error", pattern)
		}
	}
	for _, ok := range []string{
		`C:\Users\me\Keep`, `~\Documents\Keep`, "~/Documents/Keep", `**\build`, `/**/node_modules`, `\\server\share\x`, "node_modules", ".git",
		`~\.config`, `C:\Users\me\My Docs`, `~\OneDrive - Company\Docs`, `~\*.log`, `~\[abc]*`, `Thumbs.db`, "~",
		// the whitespace around a pattern is not part of it: a YAML block scalar (|) ends in a newline
		".git\n", ".git\r\n", "\t.git", "  node_modules  ",
	} {
		if _, err := NewExcluder([]string{ok}, home); err != nil {
			t.Errorf("pattern %q was refused: %v", ok, err)
		}
	}
}

func TestExcluderMatchesWindowsPaths(t *testing.T) {
	home := t.TempDir()
	e, err := NewExcluder([]string{
		`~\Documents\Keep`, filepath.ToSlash(filepath.Join(home, "Videos")), filepath.Join(home, "Pictures"),
		"node_modules", `**\build`,
	}, home)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]bool{
		filepath.Join(home, "documents", "keep", "a.txt"):     true,
		filepath.Join(home, "Documents", "Keep"):              true,
		filepath.Join(home, "Documents", "other"):             false,
		filepath.Join(home, "Videos", "x"):                    true,
		filepath.Join(home, "Pictures", "x"):                  true,
		strings.ToUpper(filepath.Join(home, "Pictures", "x")): true,
		filepath.Join(home, "proj", "NODE_MODULES", "x"):      true,
		filepath.Join(home, "a", "Build", "out"):              true,
		filepath.Join(home, "other", "x"):                     false,
		home:                                                  false,
	} {
		if got := e.Match(path); got != want {
			t.Errorf("Match(%q) = %v, want %v", path, got, want)
		}
	}
}
