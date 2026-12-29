// @author Seok Kyun. Choi.
// @since 2026-12-29
package cleanup

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Rule paths reach the Windows folders with $LOCALAPPDATA, $TEMP and
// $SYSTEMROOT, which Env resolves.
func TestExpandHomeKnowsTheWindowsFolders(t *testing.T) {
	env := Env{
		Home:         filepath.Join("h"),
		LocalAppData: filepath.Join("h", "AppData", "Local"),
		TmpDir:       filepath.Join("h", "AppData", "Local", "Temp"),
		SystemRoot:   filepath.Join("w"),
	}
	for in, want := range map[string]string{
		"$LOCALAPPDATA/go-build": filepath.Join(env.LocalAppData, "go-build"),
		"$LOCALAPPDATA":          env.LocalAppData,
		"$TEMP":                  env.TmpDir,
		"$TEMP/x/*":              filepath.Join(env.TmpDir, "x", "*"),
		"$SYSTEMROOT/Temp":       filepath.Join(env.SystemRoot, "Temp"),
		"~/x":                    filepath.Join(env.Home, "x"),
		"$TEMPLATES/x":           "$TEMPLATES/x", // only a whole component is a variable
	} {
		if got := env.expandHome(in); got != want {
			t.Errorf("expandHome(%q) = %q, want %q", in, got, want)
		}
	}
}

// Docker Desktop's wording must be true where it is shown: the macOS note stays
// on the systems that had it, and Windows does not talk about macOS.
func TestDockerNoteNamesTheSystemItIsShownOn(t *testing.T) {
	if got := dockerNoteFor("windows"); strings.Contains(got, "macOS") || !strings.Contains(got, "Docker") {
		t.Errorf("windows note = %q, want a Docker note that does not mention macOS", got)
	}
	for _, goos := range []string{"darwin", "linux"} {
		if got := dockerNoteFor(goos); got != "Docker 회수분은 macOS 여유 공간에 늦게 반영될 수 있음" {
			t.Errorf("%s note = %q, want the unchanged wording", goos, got)
		}
	}
}

// A Windows folder that is not known must not turn into a path that exists,
// such as the current directory or a drive root.
func TestExpandHomeOfAnUnknownWindowsFolderMatchesNothing(t *testing.T) {
	env := Env{Home: "h", LocalAppData: "x"} // Windows folders are on, TmpDir and SystemRoot unknown
	for _, in := range []string{"$TEMP/x", "$SYSTEMROOT/x"} {
		if got := env.expandHome(in); !strings.Contains(got, "nonexistent") {
			t.Errorf("expandHome(%q) = %q, want a path that cannot exist", in, got)
		}
	}
	if runtime.GOOS == "windows" {
		if got := (Env{Home: "h"}).expandHome("$LOCALAPPDATA/x"); !strings.Contains(got, "nonexistent") {
			t.Errorf("expandHome($LOCALAPPDATA/x) = %q, want a path that cannot exist", got)
		}
	}
}

// Where Env has no Windows folders (every real macOS and Linux run) a rule path
// that starts with one of these names is the literal path it was before they
// existed: the user's own rules.yaml must mean the same thing as ever.
func TestWindowsPrefixesStayLiteralWhereThereAreNoWindowsFolders(t *testing.T) {
	skipOnWindows(t, "Windows는 이 이름들을 늘 폴더로 푼다")
	env := Env{Home: "/h", TmpDir: "/tmp"}
	for _, in := range []string{"$TEMP/x", "$LOCALAPPDATA/x", "$SYSTEMROOT/Temp"} {
		if got := env.expandHome(in); got != in {
			t.Errorf("expandHome(%q) = %q, want it left alone", in, got)
		}
	}
}
