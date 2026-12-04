// @author Seok Kyun. Choi.
// @since 2026-12-04
package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/diskusage"
)

func browseKey(s string) tea.KeyMsg {
	switch s {
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	}
	return key(s)
}

// pressBrowse feeds keys to the model. A command a key returns (the move to
// the trash) is run and its message fed back, as the program would.
func pressBrowse(t *testing.T, m browseModel, keys ...string) browseModel {
	t.Helper()
	for _, k := range keys {
		next, cmd := m.Update(browseKey(k))
		m = next.(browseModel)
		if cmd == nil {
			continue
		}
		msg := cmd()
		if _, quit := msg.(tea.QuitMsg); quit {
			continue
		}
		next, _ = m.Update(msg)
		m = next.(browseModel)
	}
	return m
}

// browseTree is /home/u (600) holding proj (500: src 300 with a.go 200,
// big.bin 200), Library (60) and note.txt (40).
func browseTree() *diskusage.Node {
	file := func(path string, size int64) *diskusage.Node {
		return &diskusage.Node{Name: path[strings.LastIndex(path, "/")+1:], Path: path, Size: size}
	}
	dir := func(path string, size int64, children ...*diskusage.Node) *diskusage.Node {
		n := file(path, size)
		n.IsDir, n.Children = true, children
		return n
	}
	src := dir("/home/u/proj/src", 300, file("/home/u/proj/src/a.go", 200))
	src.TruncatedN, src.TruncatedSize = 4, 100
	return dir("/home/u", 600,
		dir("/home/u/proj", 500, src, file("/home/u/proj/big.bin", 200)),
		dir("/home/u/Library", 60),
		file("/home/u/note.txt", 40),
	)
}

// fakeTrash records the paths it was given and reports each as moved, except
// the ones listed in fail.
type fakeTrash struct {
	calls [][]string
	fail  map[string]string
	err   error
	sizes map[string]int64
}

func (f *fakeTrash) trash(paths []string) ([]cleanup.Result, error) {
	f.calls = append(f.calls, paths)
	if f.err != nil {
		return nil, f.err
	}
	var out []cleanup.Result
	for _, p := range paths {
		r := cleanup.Result{ID: cleanup.BrowseID, Paths: []string{p}, Outcome: cleanup.OutcomeTrashed, Trashed: f.sizes[p]}
		if why, bad := f.fail[p]; bad {
			r.Outcome, r.Reason, r.Trashed = "skipped", why, 0
		}
		out = append(out, r)
	}
	return out, nil
}

func browseTestModel(tr *fakeTrash) (browseModel, *diskusage.Node) {
	tree := browseTree()
	m := newBrowseModel([]*diskusage.Node{tree}, tree.Size, BrowseOptions{
		Home: "/home/u",
		Blocked: func(p string) string {
			if p == "/home/u/Library" {
				return "~/Library와 그 아래"
			}
			return ""
		},
		Trash: tr.trash,
	})
	m.height, m.width = 30, 100
	return m, tree
}

func pickedPaths(m browseModel) string {
	var out []string
	for _, p := range m.picked {
		out = append(out, p.node.Path)
	}
	return strings.Join(out, ",")
}

func TestBrowseDrillDownAndBack(t *testing.T) {
	m, tree := browseTestModel(&fakeTrash{})
	if v := m.View(); !strings.Contains(v, "  600B") || !strings.Contains(v, "proj/") {
		t.Fatalf("first screen:\n%s", v)
	}

	m = pressBrowse(t, m, "enter")
	if m.current() != tree.Children[0] {
		t.Fatalf("enter must open proj, at %s", m.current().Path)
	}
	m = pressBrowse(t, m, "right")
	if m.current().Path != "/home/u/proj/src" {
		t.Fatalf("→ must open src, at %s", m.current().Path)
	}
	if v := m.View(); !strings.Contains(v, "그 밖 파일 4개 · 합계 100B") || !strings.Contains(v, "~/proj/src") {
		t.Errorf("folded files line or path missing:\n%s", v)
	}
	// A file cannot be entered.
	m = pressBrowse(t, m, "enter")
	if m.current().Path != "/home/u/proj/src" || !strings.Contains(m.status, "파일") {
		t.Errorf("enter on a file moved to %s (status %q)", m.current().Path, m.status)
	}

	m = pressBrowse(t, m, "left", "down", "backspace")
	if m.current() != tree || m.cursor != 0 {
		t.Errorf("back at %s cursor %d, want the root with the cursor on proj", m.current().Path, m.cursor)
	}
	// At the top there is nowhere further up.
	if m = pressBrowse(t, m, "left"); m.current() != tree {
		t.Error("← at the root must stay")
	}
}

func TestBrowsePickAndRefuse(t *testing.T) {
	m, _ := browseTestModel(&fakeTrash{})

	// Library is blocked: shown dimmed with " - " and refused.
	m = pressBrowse(t, m, "down", " ")
	if len(m.picked) != 0 || !strings.Contains(m.status, "담을 수 없음") {
		t.Errorf("picked %q, status %q — a blocked row must be refused", pickedPaths(m), m.status)
	}
	if v := m.View(); !strings.Contains(v, dim+"▸  - ") {
		t.Errorf("blocked row is not dimmed:\n%s", v)
	}

	// space picks and takes back.
	m = pressBrowse(t, m, "down", " ")
	if pickedPaths(m) != "/home/u/note.txt" || m.pickedSize() != 40 {
		t.Errorf("picked %q (%d)", pickedPaths(m), m.pickedSize())
	}
	if v := m.View(); !strings.Contains(v, "모아 둔 것 1개 · 40B") {
		t.Errorf("summary line missing:\n%s", v)
	}
	if m = pressBrowse(t, m, " "); len(m.picked) != 0 {
		t.Errorf("second space must take it back, picked %q", pickedPaths(m))
	}

	// Picking a folder drops the picks inside it, and nothing inside a
	// picked folder can be picked.
	m = pressBrowse(t, m, "up", "up", "enter", "down", " ")
	if pickedPaths(m) != "/home/u/proj/big.bin" {
		t.Fatalf("picked %q", pickedPaths(m))
	}
	m = pressBrowse(t, m, "left", " ")
	if pickedPaths(m) != "/home/u/proj" {
		t.Errorf("picked %q, want only the folder", pickedPaths(m))
	}
	m = pressBrowse(t, m, "enter", " ")
	if pickedPaths(m) != "/home/u/proj" || !strings.Contains(m.status, "이미 담은") {
		t.Errorf("picked %q, status %q", pickedPaths(m), m.status)
	}
}

func TestBrowsePickedScreen(t *testing.T) {
	m, _ := browseTestModel(&fakeTrash{})
	m = pressBrowse(t, m, " ", "down", "down", " ", "c")
	if m.view != viewPicked {
		t.Fatal("c must switch to the picked screen")
	}
	if v := m.View(); !strings.Contains(v, "~/proj") || !strings.Contains(v, "~/note.txt") || !strings.Contains(v, "모아 둔 것 2개") {
		t.Errorf("picked screen:\n%s", v)
	}
	m = pressBrowse(t, m, " ")
	if pickedPaths(m) != "/home/u/note.txt" {
		t.Errorf("space on the picked screen must take the row out, left %q", pickedPaths(m))
	}
	if m = pressBrowse(t, m, "c"); m.view != viewList {
		t.Error("c must switch back to the list")
	}
}

func TestBrowseTrashConfirmAndShrink(t *testing.T) {
	tr := &fakeTrash{sizes: map[string]int64{"/home/u/proj/src": 300}}
	m, tree := browseTestModel(tr)

	// t with nothing picked does not open the confirmation.
	if m = pressBrowse(t, m, "t"); m.view != viewList || len(tr.calls) != 0 {
		t.Fatal("t without picks must do nothing")
	}

	m = pressBrowse(t, m, "enter", " ", "t")
	if m.view != viewConfirm || len(tr.calls) != 0 {
		t.Fatal("t must ask first, not move")
	}
	if v := m.View(); !strings.Contains(v, "휴지통으로 옮깁니다") || !strings.Contains(v, "영구 삭제 아님") || !strings.Contains(v, "~/proj/src") {
		t.Errorf("confirmation:\n%s", v)
	}
	// Any key but y goes back with the picks kept.
	m = pressBrowse(t, m, "n")
	if m.view != viewList || len(tr.calls) != 0 || len(m.picked) != 1 {
		t.Fatalf("view %d, calls %d, picked %q", m.view, len(tr.calls), pickedPaths(m))
	}

	m = pressBrowse(t, m, "t", "y")
	if len(tr.calls) != 1 || strings.Join(tr.calls[0], ",") != "/home/u/proj/src" {
		t.Fatalf("trash calls = %v", tr.calls)
	}
	proj := tree.Children[0]
	if len(proj.Children) != 1 || proj.Children[0].Name != "big.bin" {
		t.Errorf("src must be gone from proj, children = %d", len(proj.Children))
	}
	if proj.Size != 200 || tree.Size != 300 {
		t.Errorf("sizes proj=%d root=%d, want 200 and 300 without a rescan", proj.Size, tree.Size)
	}
	if len(m.picked) != 0 || len(m.results) != 1 || m.view != viewList {
		t.Errorf("picked %q, results %d, view %d", pickedPaths(m), len(m.results), m.view)
	}
	if !strings.Contains(m.status, "휴지통으로 1개 옮김 (300B)") || !strings.Contains(m.status, "비워야 공간이 생김") {
		t.Errorf("status = %q", m.status)
	}
}

// A folder that is on screen when it goes to the trash drops the screen back
// to its parent.
func TestBrowseTrashFolderOnScreen(t *testing.T) {
	tr := &fakeTrash{}
	m, tree := browseTestModel(tr)
	m = pressBrowse(t, m, " ", "enter", "enter", "t", "y")
	if m.current() != tree {
		t.Errorf("at %s, want the root after proj was moved", m.current().Path)
	}
	if len(tree.Children) != 2 || tree.Size != 100 {
		t.Errorf("root children %d size %d", len(tree.Children), tree.Size)
	}
	if v := m.View(); strings.Contains(v, "proj/") {
		t.Errorf("proj still listed:\n%s", v)
	}
}

func TestBrowseTrashFailureKeepsPick(t *testing.T) {
	tr := &fakeTrash{fail: map[string]string{"/home/u/note.txt": "/home/u/note.txt: 제외 설정에 해당"}}
	m, tree := browseTestModel(tr)
	m = pressBrowse(t, m, "down", "down", " ", "t", "y")
	if pickedPaths(m) != "/home/u/note.txt" || tree.Size != 600 || len(tree.Children) != 3 {
		t.Errorf("picked %q, root %d/%d — a refused path must stay", pickedPaths(m), tree.Size, len(tree.Children))
	}
	if !strings.Contains(m.status, "못 옮김 1개") {
		t.Errorf("status = %q", m.status)
	}
	if v := pressBrowse(t, m, "c").View(); !strings.Contains(v, "못 옮김: /home/u/note.txt: 제외 설정에 해당") {
		t.Errorf("picked screen must show the reason:\n%s", v)
	}

	// The whole move refused (e.g. the invocation may not delete).
	tr.err = errors.New("삭제는 터미널(TTY)에서만 실행합니다")
	m = pressBrowse(t, m, "t", "y")
	if len(m.picked) != 1 || !strings.Contains(m.status, "터미널(TTY)에서만") {
		t.Errorf("picked %q, status %q", pickedPaths(m), m.status)
	}
}

func TestBrowseSeveralPaths(t *testing.T) {
	a, b := browseTree(), browseTree()
	b.Path, b.Name = "/data", "/data"
	m := newBrowseModel([]*diskusage.Node{a, b}, 1200, BrowseOptions{Home: "/home/u"})
	if v := m.View(); !strings.Contains(v, "스캔한 경로") || !strings.Contains(v, "1.2KB") {
		t.Errorf("first screen:\n%s", v)
	}
	a.PermissionDenied = 3
	m = pressBrowse(t, m, "enter")
	if v := m.View(); m.current() != a || !strings.Contains(v, "권한 때문에 못 읽음 3개") {
		t.Errorf("at %s:\n%s", m.current().Path, v)
	}
}

func TestBrowseQuit(t *testing.T) {
	m, _ := browseTestModel(&fakeTrash{})
	_, cmd := m.Update(browseKey("q"))
	if cmd == nil {
		t.Fatal("q must quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q must quit")
	}
}
