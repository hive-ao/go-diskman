// @author Seok Kyun. Choi.
// @since 2026-12-04

//go:build !windows

package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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

var browseNow = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

// rescanModel is browseTestModel opened from a snapshot taken five minutes
// ago, with r and R answered by dir and all.
func rescanModel(dir func(path string, root bool) (*diskusage.Node, error), all func() ([]*diskusage.Node, int64, error)) (browseModel, *diskusage.Node) {
	tree := browseTree()
	m := newBrowseModel([]*diskusage.Node{tree}, tree.Size, BrowseOptions{
		Home:      "/home/u",
		Trash:     (&fakeTrash{}).trash,
		ScannedAt: browseNow.Add(-5 * time.Minute), FromSnapshot: true,
		Now:       func() time.Time { return browseNow },
		RescanDir: dir, RescanAll: all,
	})
	m.height, m.width = 30, 100
	return m, tree
}

// freshProj is /home/u/proj as BuildTree returns it for a rescan: named by
// its whole path, 50 bytes now, big.bin gone and new.bin there.
func freshProj() *diskusage.Node {
	return &diskusage.Node{Name: "/home/u/proj", Path: "/home/u/proj", IsDir: true, Size: 50, PermissionDenied: 2,
		Children: []*diskusage.Node{
			{Name: "src", Path: "/home/u/proj/src", IsDir: true, Size: 30},
			{Name: "new.bin", Path: "/home/u/proj/new.bin", Size: 20},
		}}
}

func TestBrowseAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second: "방금", 5 * time.Minute: "5분 전", 59 * time.Minute: "59분 전",
		3 * time.Hour: "3시간 전", 50 * time.Hour: "2일 전",
	} {
		if got := age(browseNow.Add(-d), browseNow); got != want {
			t.Errorf("age(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestBrowseShowsScanAge(t *testing.T) {
	m, _ := rescanModel(nil, nil)
	v := m.View()
	if !strings.Contains(v, "전체 5분 전 스캔") || !strings.Contains(v, "r 다시 스캔 · R 전체") {
		t.Errorf("first screen:\n%s", v)
	}
	if strings.Contains(v, "공유 몫은") || strings.Contains(v, "다시 스캔함") {
		t.Errorf("nothing was rescanned yet:\n%s", v)
	}
	if m = pressBrowse(t, m, "r"); m.view != viewList || m.changed || !strings.Contains(m.status, "다시 스캔할 수 없음") {
		t.Errorf("r without a scanner: view %v, status %q", m.view, m.status)
	}
}

func TestBrowseRescanFolder(t *testing.T) {
	var asked []string
	m, tree := rescanModel(func(path string, root bool) (*diskusage.Node, error) {
		asked = append(asked, fmt.Sprintf("%s root=%v", path, root))
		return freshProj(), nil
	}, nil)
	// Pick note.txt at the top and big.bin inside proj, then rescan proj.
	m = pressBrowse(t, m, "down", "down", " ", "up", "up", "enter", "down", " ", "r")

	if len(asked) != 1 || asked[0] != "/home/u/proj root=false" {
		t.Fatalf("rescans asked: %v", asked)
	}
	proj := m.current()
	if proj.Path != "/home/u/proj" || proj.Name != "proj" || proj.Size != 50 || proj.PermissionDenied != 0 {
		t.Errorf("folder on screen = %+v", proj)
	}
	if tree.Size != 150 || m.result().Total != 150 {
		t.Errorf("root size = %d, total = %d, want 150 (600 - 500 + 50)", tree.Size, m.result().Total)
	}
	// proj shrank below Library: the parent is back in size order and the
	// way back up lands on proj.
	if got := []string{tree.Children[0].Name, tree.Children[1].Name, tree.Children[2].Name}; strings.Join(got, ",") != "Library,proj,note.txt" {
		t.Errorf("parent order = %v", got)
	}
	if up := pressBrowse(t, m, "left"); up.current() != tree || tree.Children[up.cursor] != proj {
		t.Errorf("going up: cursor %d", up.cursor)
	}
	if pickedPaths(m) != "/home/u/note.txt" || !strings.Contains(m.status, "없어져 뺀 것 1개") {
		t.Errorf("picked %q, status %q", pickedPaths(m), m.status)
	}
	v := m.View()
	for _, want := range []string{"전체 5분 전 스캔", "이 폴더 방금 다시 스캔", "공유 몫은 R(전체 재스캔) 때 정확", "new.bin"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen lacks %q:\n%s", want, v)
		}
	}
	// The note follows the folder down, and is gone above it.
	if v := pressBrowse(t, m, "enter").View(); !strings.Contains(v, "이 폴더 방금 다시 스캔") {
		t.Errorf("inside the rescanned folder:\n%s", v)
	}
	if v := pressBrowse(t, m, "left").View(); strings.Contains(v, "이 폴더") || !strings.Contains(v, "공유 몫은 R") {
		t.Errorf("above the rescanned folder:\n%s", v)
	}
	res := m.result()
	if !res.Changed || !res.SharedPartial || !res.Rescans["/home/u/proj"].Equal(browseNow) || res.Trees[0] != tree {
		t.Errorf("result = %+v", res)
	}
	// Still a snapshot's sizes as far as the confirmation is concerned.
	if v := pressBrowse(t, m, "t").View(); !strings.Contains(v, "(저장본 기준, 5분 전)") {
		t.Errorf("confirmation:\n%s", v)
	}
}

func TestBrowseRescanFolderDropsNotesBelowIt(t *testing.T) {
	m, _ := rescanModel(func(string, bool) (*diskusage.Node, error) { return freshProj(), nil }, nil)
	m.rescans["/home/u/proj/src"] = browseNow.Add(-time.Hour)
	m.rescans["/home/u/projects"] = browseNow.Add(-time.Hour)
	m = pressBrowse(t, m, "enter", "r")
	if _, ok := m.rescans["/home/u/proj/src"]; ok {
		t.Error("a rescan of proj replaces the older one of proj/src")
	}
	if _, ok := m.rescans["/home/u/projects"]; !ok {
		t.Error("projects only shares a prefix with proj and must stay")
	}
}

func TestBrowseRescanFolderFailureKeepsTree(t *testing.T) {
	m, tree := rescanModel(func(string, bool) (*diskusage.Node, error) { return nil, errors.New("사라짐") }, nil)
	m = pressBrowse(t, m, "enter", "r")
	if m.view != viewList || m.changed || tree.Size != 600 || m.current().Size != 500 || !strings.Contains(m.status, "다시 스캔 실패: 사라짐") {
		t.Errorf("view %v, changed %v, status %q", m.view, m.changed, m.status)
	}
}

// While a rescan runs only quitting is taken.
func TestBrowseRescanBlocksKeys(t *testing.T) {
	m, _ := rescanModel(func(string, bool) (*diskusage.Node, error) { return freshProj(), nil }, nil)
	m = pressBrowse(t, m, "enter")
	next, cmd := m.Update(browseKey("r"))
	m = next.(browseModel)
	if cmd == nil || m.view != viewScanning || !strings.Contains(m.View(), "다시 스캔 중") {
		t.Fatalf("view %v:\n%s", m.view, m.View())
	}
	for _, k := range []string{"down", " ", "left", "t", "R", "c"} {
		next, again := m.Update(browseKey(k))
		m = next.(browseModel)
		if again != nil || m.view != viewScanning || m.cursor != 0 || len(m.stack) != 2 || len(m.picked) != 0 {
			t.Fatalf("%q must wait for the scan: view %v cursor %d", k, m.view, m.cursor)
		}
	}
	_, quit := m.Update(browseKey("q"))
	if quit == nil {
		t.Fatal("q must quit during a rescan")
	}
	if _, ok := quit().(tea.QuitMsg); !ok {
		t.Error("q must quit during a rescan")
	}
}

func TestBrowseRescanAll(t *testing.T) {
	// The new scan no longer has proj/src; proj grew.
	fresh := browseTree()
	fresh.Size = 700
	fresh.Children[0].Size = 600
	fresh.Children[0].Children = fresh.Children[0].Children[1:]
	calls := 0
	m, _ := rescanModel(nil, func() ([]*diskusage.Node, int64, error) {
		calls++
		return []*diskusage.Node{fresh}, 650, nil
	})
	// As after an earlier r of proj.
	m.sharedPartial = true
	m.rescans["/home/u/proj"] = browseNow.Add(-time.Minute)
	// In proj pick big.bin, go down into src and pick a.go, then R.
	m = pressBrowse(t, m, "enter", "down", " ", "up", "enter", " ", "R")

	if calls != 1 {
		t.Fatalf("RescanAll calls = %d", calls)
	}
	if m.current() != fresh.Children[0] || len(m.stack) != 2 || m.stack[0] != fresh {
		t.Errorf("screen at %s, want the nearest folder still there (proj)", m.current().Path)
	}
	if pickedPaths(m) != "/home/u/proj/big.bin" || !strings.Contains(m.status, "없어져 뺀 것 1개") {
		t.Errorf("picked %q, status %q", pickedPaths(m), m.status)
	}
	if p := m.picked[0]; p.node != fresh.Children[0].Children[0] || len(p.chain) != 2 || p.chain[0] != fresh {
		t.Errorf("pick must point into the new tree: %+v", p)
	}
	res := m.result()
	if !res.Changed || res.SharedPartial || len(res.Rescans) != 0 || !res.ScannedAt.Equal(browseNow) || res.Total != 650 || res.Trees[0] != fresh {
		t.Errorf("result = %+v", res)
	}
	v := m.View()
	if !strings.Contains(v, "전체 방금 스캔") || strings.Contains(v, "공유 몫은") || strings.Contains(v, "이 폴더") {
		t.Errorf("after R:\n%s", v)
	}
	if v := pressBrowse(t, m, "t").View(); strings.Contains(v, "저장본 기준") {
		t.Errorf("after R the sizes are fresh:\n%s", v)
	}
}

// r on the root of a single scanned path is R.
func TestBrowseRescanAtRootIsAll(t *testing.T) {
	fresh := browseTree()
	dirs, alls := 0, 0
	m, _ := rescanModel(func(string, bool) (*diskusage.Node, error) { dirs++; return nil, nil },
		func() ([]*diskusage.Node, int64, error) { alls++; return []*diskusage.Node{fresh}, fresh.Size, nil })
	m = pressBrowse(t, m, "down", "r")
	if dirs != 0 || alls != 1 || m.current() != fresh || m.sharedPartial || m.cursor != 1 {
		t.Errorf("dirs %d, alls %d, cursor %d", dirs, alls, m.cursor)
	}
}

func TestBrowseRescanSeveralPaths(t *testing.T) {
	a, b := browseTree(), browseTree()
	b.Path, b.Name = "/data", "/data"
	freshA := browseTree()
	// A scanned path is named by its whole path and keeps its own count of
	// unreadable entries.
	freshA.Name, freshA.Size, freshA.PermissionDenied = "/home/u", 900, 4
	var asked []string
	alls := 0
	m := newBrowseModel([]*diskusage.Node{a, b}, 1200, BrowseOptions{
		ScannedAt: browseNow, Now: func() time.Time { return browseNow },
		RescanDir: func(path string, root bool) (*diskusage.Node, error) {
			asked = append(asked, fmt.Sprintf("%s root=%v", path, root))
			return freshA, nil
		},
		RescanAll: func() ([]*diskusage.Node, int64, error) {
			alls++
			return []*diskusage.Node{browseTree(), b}, 1000, nil
		},
	})
	// On one of several scanned paths r scans that path alone.
	m = pressBrowse(t, m, "enter", "r")
	if len(asked) != 1 || asked[0] != "/home/u root=true" || alls != 0 {
		t.Fatalf("asked %v, alls %d", asked, alls)
	}
	top := m.stack[0]
	if m.current() != freshA || freshA.Name != "/home/u" || freshA.PermissionDenied != 4 {
		t.Errorf("root on screen = %+v", m.current())
	}
	if top.Children[0] != freshA || top.Children[1] != b || top.Size != 1500 || m.result().Total != 1500 {
		t.Errorf("list of paths: size %d, total %d", top.Size, m.result().Total)
	}
	if !m.sharedPartial || !m.rescans["/home/u"].Equal(browseNow) {
		t.Errorf("sharedPartial %v, rescans %v", m.sharedPartial, m.rescans)
	}
	// On the list of scanned paths r scans everything.
	m = pressBrowse(t, m, "left", "r")
	if alls != 1 || len(m.stack) != 1 || m.stack[0].Size != 1000 || m.sharedPartial || len(m.result().Trees) != 2 {
		t.Errorf("alls %d, top size %d", alls, m.stack[0].Size)
	}
}

// What the screen hands back after a move is the tree without the moved entry.
func TestBrowseResultAfterTrash(t *testing.T) {
	tr := &fakeTrash{sizes: map[string]int64{"/home/u/proj": 500}}
	m, tree := browseTestModel(tr)
	m.rescans["/home/u/proj/src"] = browseNow
	if m.result().Changed {
		t.Fatal("nothing changed yet")
	}
	m = pressBrowse(t, m, " ", "t", "y")
	res := m.result()
	if !res.Changed || res.Trees[0] != tree || tree.Size != 100 || res.Total != 100 || len(tree.Children) != 2 || len(res.Results) != 1 {
		t.Errorf("result = %+v, tree size %d", res, tree.Size)
	}
	if len(res.Rescans) != 0 {
		t.Errorf("rescan notes of moved folders must go: %v", res.Rescans)
	}
}
