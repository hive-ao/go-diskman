// @author Seok Kyun. Choi.
// @since 2026-12-04
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/mattn/go-runewidth"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/diskusage"
	"github.com/syakuis/go-diskman/internal/output"
)

// BrowseOptions is what the `diskman -i` screen needs from its caller.
type BrowseOptions struct {
	// Home shortens paths to "~/…" on screen.
	Home string
	// Blocked returns why a path may not be picked for the trash, or "" when
	// it may. It is asked once per row that comes into view.
	Blocked func(path string) string
	// Trash moves the picked paths to the trash and returns one result per
	// path it tried. A non-nil error with no results means nothing was
	// attempted (the invocation may not delete); the picks are kept.
	Trash func(paths []string) ([]cleanup.Result, error)

	// ScannedAt is when the trees were scanned; the screen shows how long ago
	// that was. The zero value hides the line.
	ScannedAt time.Time
	// Rescans maps a folder scanned again on its own since ScannedAt to when.
	Rescans map[string]time.Time
	// SharedPartial says a folder was scanned again on its own, so shared
	// sizes are exact only within it until everything is scanned again.
	SharedPartial bool
	// FromSnapshot says the trees were read from a saved scan rather than
	// scanned for this run: the sizes may be out of date.
	FromSnapshot bool
	// RescanAll scans every path again and returns the new trees, in the
	// same order, and their total. Without it R does nothing.
	RescanAll func() ([]*diskusage.Node, int64, error)
	// RescanDir scans one folder again and returns its browse tree with the
	// sharing inside it resolved. root says the folder is one of the scanned
	// paths, whose root-only figures are then measured too. Without it r on
	// a folder does nothing.
	RescanDir func(path string, root bool) (*diskusage.Node, error)
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// BrowseResult is how the `diskman -i` screen left things when it closed.
type BrowseResult struct {
	// Results holds the result of every move to the trash.
	Results []cleanup.Result
	// Changed reports that the trees no longer are what Browse was given: a
	// folder or everything was scanned again, or an entry was moved away.
	Changed bool
	// Trees, Total, ScannedAt, Rescans and SharedPartial describe the trees
	// as they are now, in the terms of Browse's arguments and options.
	Trees         []*diskusage.Node
	Total         int64
	ScannedAt     time.Time
	Rescans       map[string]time.Time
	SharedPartial bool
}

// Browse shows the trees of a browse scan (diskusage.TreeOptions.Browse) for
// stepping through folder by folder, picking entries and moving the picked
// ones to the trash. total is the size shown when there are several trees.
// The trees are updated in place: a trashed entry is taken out and its
// ancestors shrink, a folder scanned again replaces the old one.
func Browse(trees []*diskusage.Node, total int64, opts BrowseOptions) (BrowseResult, error) {
	final, err := tea.NewProgram(newBrowseModel(trees, total, opts), tea.WithAltScreen()).Run()
	if err != nil {
		return BrowseResult{}, err
	}
	return final.(browseModel).result(), nil
}

type browseView int

const (
	viewList browseView = iota
	viewPicked
	viewConfirm
	viewMoving
	// viewScanning shows the list while a rescan runs; only quitting works.
	viewScanning
)

// pick is one entry waiting to go to the trash.
type pick struct {
	node *diskusage.Node
	// chain are the nodes above it, outermost first, whose sizes shrink when
	// it is moved.
	chain []*diskusage.Node
	// failed is why the last move left it in place.
	failed string
}

type browseModel struct {
	opts BrowseOptions
	// multi: the outermost node is not a folder but the list of scanned paths.
	multi bool
	// stack is the path from the outermost node to the folder on screen;
	// cursors holds the cursor of each folder left behind on the way down.
	stack   []*diskusage.Node
	cursors []int
	cursor  int
	offset  int
	width   int
	height  int

	picked       []pick
	pickedCursor int
	view         browseView
	status       string
	// blocked caches opts.Blocked per node. It is shared by copies of the
	// model, which is what lets View fill it.
	blocked map[*diskusage.Node]string
	results []cleanup.Result

	// total is the size of all trees together, each file counted once.
	total int64
	// scannedAt, rescans and sharedPartial start from the options of the
	// same name and follow r and R. rescans is shared by copies of the model.
	scannedAt     time.Time
	rescans       map[string]time.Time
	sharedPartial bool
	// stale: the sizes come from a saved scan and R has not replaced them.
	stale bool
	// changed: the trees differ from the ones the screen was opened with.
	changed bool
}

// trashDoneMsg carries what opts.Trash returned.
type trashDoneMsg struct {
	results []cleanup.Result
	err     error
}

// rescanDoneMsg carries a finished rescan: of everything (trees, total) or
// of the folder at path (node).
type rescanDoneMsg struct {
	all   bool
	path  string
	trees []*diskusage.Node
	total int64
	node  *diskusage.Node
	at    time.Time
	err   error
}

func newBrowseModel(trees []*diskusage.Node, total int64, opts BrowseOptions) browseModel {
	m := browseModel{opts: opts, width: 100, height: 24, blocked: map[*diskusage.Node]string{},
		total: total, scannedAt: opts.ScannedAt, rescans: map[string]time.Time{},
		sharedPartial: opts.SharedPartial, stale: opts.FromSnapshot}
	for p, at := range opts.Rescans {
		m.rescans[p] = at
	}
	if len(trees) == 1 {
		m.stack = []*diskusage.Node{trees[0]}
	} else {
		m.multi = true
		m.stack = []*diskusage.Node{{Name: "스캔한 경로", IsDir: true, Size: total, Children: trees}}
	}
	return m
}

func (m browseModel) Init() tea.Cmd { return nil }

func (m browseModel) now() time.Time {
	if m.opts.Now != nil {
		return m.opts.Now()
	}
	return time.Now()
}

// trees are the scanned paths' trees as they are now.
func (m browseModel) trees() []*diskusage.Node {
	if m.multi {
		return m.stack[0].Children
	}
	return m.stack[:1]
}

func (m browseModel) result() BrowseResult {
	total := m.total
	if m.multi {
		total = m.stack[0].Size
	}
	return BrowseResult{Results: m.results, Changed: m.changed, Trees: m.trees(), Total: total,
		ScannedAt: m.scannedAt, Rescans: m.rescans, SharedPartial: m.sharedPartial}
}

func (m browseModel) current() *diskusage.Node { return m.stack[len(m.stack)-1] }

// tree is the scanned path the folder on screen belongs to, or nil on the
// list of scanned paths.
func (m browseModel) tree() *diskusage.Node {
	if !m.multi {
		return m.stack[0]
	}
	if len(m.stack) > 1 {
		return m.stack[1]
	}
	return nil
}

func (m browseModel) pickedIndex(n *diskusage.Node) int {
	for i, p := range m.picked {
		if p.node == n {
			return i
		}
	}
	return -1
}

// insidePicked reports whether the folder on screen is, or lies in, a picked one.
func (m browseModel) insidePicked() bool {
	for _, n := range m.stack {
		if m.pickedIndex(n) >= 0 {
			return true
		}
	}
	return false
}

func (m browseModel) pickedSize() int64 {
	var total int64
	for _, p := range m.picked {
		total += p.node.Size
	}
	return total
}

// blockedReason is why n cannot be picked, "" when it can.
func (m browseModel) blockedReason(n *diskusage.Node) string {
	if why, ok := m.blocked[n]; ok {
		return why
	}
	why := ""
	switch {
	case n.Path == "":
		why = "경로가 아님"
	case m.opts.Blocked != nil:
		why = m.opts.Blocked(n.Path)
	}
	m.blocked[n] = why
	return why
}

func (m browseModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case trashDoneMsg:
		m.applyTrash(msg)
	case rescanDoneMsg:
		m.applyRescan(msg)
	case tea.KeyMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.view {
		case viewMoving:
			// Keys wait until the move is done.
		case viewScanning:
			// Only quitting is taken while a rescan runs; its result is dropped.
			if key == "q" {
				return m, tea.Quit
			}
		case viewConfirm:
			if key == "y" || key == "Y" {
				m.view = viewMoving
				return m, m.trashCmd()
			}
			m.view = viewList
		case viewPicked:
			return m.updatePicked(key)
		default:
			return m.updateList(key)
		}
	}
	m.scroll()
	return m, nil
}

func (m browseModel) updateList(key string) (tea.Model, tea.Cmd) {
	children := m.current().Children
	m.status = ""
	switch key {
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, max(len(children)-1, 0))
	case "pgup":
		m.cursor = max(m.cursor-m.listHeight(), 0)
	case "pgdown":
		m.cursor = min(m.cursor+m.listHeight(), max(len(children)-1, 0))
	case "home", "g":
		m.cursor = 0
	case "end", "G":
		m.cursor = max(len(children)-1, 0)
	case "enter", "right", "l":
		if len(children) == 0 {
			break
		}
		if c := children[m.cursor]; c.IsDir {
			m.stack = append(m.stack, c)
			m.cursors = append(m.cursors, m.cursor)
			m.cursor, m.offset = 0, 0
		} else {
			m.status = "파일은 들어갈 수 없음"
		}
	case "left", "backspace", "h":
		if len(m.stack) > 1 {
			m.stack = m.stack[:len(m.stack)-1]
			m.cursor = m.cursors[len(m.cursors)-1]
			m.cursors = m.cursors[:len(m.cursors)-1]
			m.offset = 0
		}
	case " ":
		if len(children) > 0 {
			m.toggle(children[m.cursor])
		}
	case "c":
		m.view, m.pickedCursor = viewPicked, 0
	case "t":
		m.confirm()
	case "r":
		return m.rescan(false)
	case "R":
		return m.rescan(true)
	}
	m.scroll()
	return m, nil
}

// rescan starts scanning again: everything, or the folder on screen. On the
// list of scanned paths and on the root of a single path the folder is
// everything.
func (m browseModel) rescan(all bool) (tea.Model, tea.Cmd) {
	if len(m.stack) == 1 {
		all = true
	}
	now := m.now
	var cmd tea.Cmd
	if all {
		scan := m.opts.RescanAll
		if scan == nil {
			m.status = "다시 스캔할 수 없음"
			return m, nil
		}
		cmd = func() tea.Msg {
			trees, total, err := scan()
			return rescanDoneMsg{all: true, trees: trees, total: total, at: now(), err: err}
		}
	} else {
		scan := m.opts.RescanDir
		if scan == nil {
			m.status = "다시 스캔할 수 없음"
			return m, nil
		}
		path, root := m.current().Path, m.multi && len(m.stack) == 2
		cmd = func() tea.Msg {
			node, err := scan(path, root)
			return rescanDoneMsg{path: path, node: node, at: now(), err: err}
		}
	}
	m.view = viewScanning
	m.status = "다시 스캔 중… (q 끝)"
	return m, cmd
}

// pickRef names a pick by where it is rather than by its node, so that it can
// be found again in trees that were scanned anew.
type pickRef struct {
	root   int
	path   string
	failed string
}

// rootIndex is the position, among the scanned paths, of the tree that chain
// (the nodes from the outermost one down) leads into; node is what the chain
// ends at when it is no longer than the outermost node.
func (m browseModel) rootIndex(chain []*diskusage.Node, node *diskusage.Node) int {
	if !m.multi {
		return 0
	}
	root := node
	if len(chain) > 1 {
		root = chain[1]
	}
	for i, t := range m.stack[0].Children {
		if t == root {
			return i
		}
	}
	return -1
}

// descend returns the nodes from the outermost one down to path in the tree
// of scanned path number root, stopping at the deepest folder still there.
func (m browseModel) descend(root int, path string) []*diskusage.Node {
	var chain []*diskusage.Node
	if m.multi {
		chain = append(chain, m.stack[0])
	}
	trees := m.trees()
	if root < 0 || root >= len(trees) {
		return chain
	}
	n := trees[root]
	chain = append(chain, n)
	sep := string(filepath.Separator)
	rest, ok := strings.CutPrefix(path, strings.TrimSuffix(n.Path, sep)+sep)
	if !ok {
		return chain
	}
	for _, name := range strings.Split(rest, sep) {
		var next *diskusage.Node
		for _, c := range n.Children {
			if c.Name == name {
				next = c
				break
			}
		}
		if next == nil {
			break
		}
		n = next
		chain = append(chain, n)
	}
	return chain
}

// applyRescan puts the rescanned trees or folder in place and finds the
// folder on screen, the cursor and the picks again by their paths.
func (m *browseModel) applyRescan(msg rescanDoneMsg) {
	m.view = viewList
	if msg.err != nil {
		m.status = "다시 스캔 실패: " + msg.err.Error()
		return
	}
	cur := m.current()
	if !msg.all && (len(m.stack) < 2 || cur.Path != msg.path || msg.node == nil) {
		m.status = ""
		return
	}

	// Where things are, before the nodes are replaced.
	curRoot, curPath := m.rootIndex(m.stack, cur), cur.Path
	cursorName := ""
	if m.cursor < len(cur.Children) {
		cursorName = cur.Children[m.cursor].Name
	}
	refs := make([]pickRef, len(m.picked))
	for i, p := range m.picked {
		refs[i] = pickRef{root: m.rootIndex(p.chain, p.node), path: p.node.Path, failed: p.failed}
	}

	if msg.all {
		if m.multi {
			m.stack[0].Children, m.stack[0].Size = msg.trees, msg.total
		} else {
			m.stack[0] = msg.trees[0]
		}
		m.total = msg.total
		m.scannedAt, m.sharedPartial, m.stale = msg.at, false, false
		clear(m.rescans)
	} else {
		m.graft(cur, msg.node)
		under := msg.path + string(filepath.Separator)
		for p := range m.rescans {
			if strings.HasPrefix(p, under) {
				delete(m.rescans, p)
			}
		}
		m.rescans[msg.path] = msg.at
		m.sharedPartial = true
	}
	m.changed = true
	clear(m.blocked)

	// The folder on screen, or the nearest one above it that is still there.
	if !m.multi || len(m.stack) > 1 {
		m.stack = m.descend(curRoot, curPath)
	}
	m.cursors = m.cursors[:0]
	for i := 0; i+1 < len(m.stack); i++ {
		m.cursors = append(m.cursors, indexOf(m.stack[i].Children, m.stack[i+1]))
	}
	cur = m.current()
	m.cursor, m.offset = 0, 0
	if cur.Path == curPath {
		for i, c := range cur.Children {
			if c.Name == cursorName {
				m.cursor = i
			}
		}
	}

	var kept []pick
	for _, r := range refs {
		chain := m.descend(r.root, r.path)
		last := len(chain) - 1
		if chain[last].Path != r.path {
			continue // gone since the last scan
		}
		kept = append(kept, pick{node: chain[last], chain: chain[:last:last], failed: r.failed})
	}
	m.status = "다시 스캔함"
	if gone := len(refs) - len(kept); gone > 0 {
		m.status += fmt.Sprintf(" · 없어져 뺀 것 %d개", gone)
	}
	m.picked = kept
	m.pickedCursor = 0
	m.scroll()
}

// graft replaces old, the folder on screen, with its rescan and carries the
// change in size up through every folder above it.
func (m *browseModel) graft(old, fresh *diskusage.Node) {
	parent := m.stack[len(m.stack)-2]
	if isRoot := m.multi && len(m.stack) == 2; !isRoot {
		// BuildTree names its root by the whole path and counts unreadable
		// entries on it; inside a tree a folder has its own name and none.
		fresh.Name = fresh.Path[len(fresh.Path)-len(old.Name):]
		fresh.PermissionDenied = 0
	}
	if i := indexOf(parent.Children, old); i >= 0 {
		parent.Children[i] = fresh
	}
	delta := fresh.Size - old.Size
	first := 0
	if m.multi {
		first = 1 // the list of scanned paths keeps the order they were given in
	}
	for i, a := range m.stack[:len(m.stack)-1] {
		a.Size += delta
		if i >= first {
			sortBySize(a.Children)
		}
	}
	if !m.multi {
		m.total += delta
	}
	m.stack[len(m.stack)-1] = fresh
}

func indexOf(nodes []*diskusage.Node, n *diskusage.Node) int {
	for i, c := range nodes {
		if c == n {
			return i
		}
	}
	return -1
}

// sortBySize puts nodes in the order a scan leaves them in: largest first,
// ties by name.
func sortBySize(nodes []*diskusage.Node) {
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].Size != nodes[j].Size {
			return nodes[i].Size > nodes[j].Size
		}
		return nodes[i].Name < nodes[j].Name
	})
}

// age says how long before now t was: "방금", "N분 전", "N시간 전", "N일 전".
func age(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "방금"
	case d < time.Hour:
		return fmt.Sprintf("%d분 전", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d시간 전", int(d/time.Hour))
	}
	return fmt.Sprintf("%d일 전", int(d/(24*time.Hour)))
}

// scanNote is the line under the title that says how old the figures are.
func (m browseModel) scanNote() string {
	if m.scannedAt.IsZero() {
		return ""
	}
	now := m.now()
	parts := []string{"전체 " + age(m.scannedAt, now) + " 스캔"}
	// The nearest folder, from the one on screen upwards, scanned on its own.
	for i := len(m.stack) - 1; i >= 0; i-- {
		if p := m.stack[i].Path; p != "" {
			if at, ok := m.rescans[p]; ok {
				parts = append(parts, "이 폴더 "+age(at, now)+" 다시 스캔")
				break
			}
		}
	}
	if m.sharedPartial {
		parts = append(parts, "공유 몫은 R(전체 재스캔) 때 정확")
	}
	return strings.Join(parts, " · ")
}

func (m browseModel) updatePicked(key string) (tea.Model, tea.Cmd) {
	m.status = ""
	switch key {
	case "q":
		return m, tea.Quit
	case "c", "esc", "left", "backspace":
		m.view = viewList
	case "up", "k":
		m.pickedCursor = max(m.pickedCursor-1, 0)
	case "down", "j":
		m.pickedCursor = min(m.pickedCursor+1, max(len(m.picked)-1, 0))
	case " ":
		if len(m.picked) > 0 {
			m.picked = append(m.picked[:m.pickedCursor:m.pickedCursor], m.picked[m.pickedCursor+1:]...)
			m.pickedCursor = min(m.pickedCursor, max(len(m.picked)-1, 0))
		}
	case "t":
		m.confirm()
	}
	m.scroll()
	return m, nil
}

func (m *browseModel) confirm() {
	if len(m.picked) == 0 {
		m.status = "모아 둔 것이 없음 — space로 담는다"
		return
	}
	m.view = viewConfirm
}

// toggle picks n, a child of the folder on screen, or takes it back out.
func (m *browseModel) toggle(n *diskusage.Node) {
	if i := m.pickedIndex(n); i >= 0 {
		m.picked = append(m.picked[:i:i], m.picked[i+1:]...)
		return
	}
	if m.insidePicked() {
		m.status = "이미 담은 폴더 안에 있음"
		return
	}
	if why := m.blockedReason(n); why != "" {
		m.status = "담을 수 없음 — " + why
		return
	}
	// A folder takes everything in it along, so picks below it are dropped.
	kept := m.picked[:0:0]
	for _, p := range m.picked {
		inside := false
		for _, a := range p.chain {
			if a == n {
				inside = true
			}
		}
		if !inside {
			kept = append(kept, p)
		}
	}
	m.picked = append(kept, pick{node: n, chain: append([]*diskusage.Node(nil), m.stack...)})
}

func (m browseModel) trashCmd() tea.Cmd {
	paths := make([]string, len(m.picked))
	for i, p := range m.picked {
		paths[i] = p.node.Path
	}
	trash := m.opts.Trash
	return func() tea.Msg {
		if trash == nil {
			return trashDoneMsg{err: fmt.Errorf("휴지통으로 옮길 수 없음")}
		}
		results, err := trash(paths)
		return trashDoneMsg{results: results, err: err}
	}
}

// applyTrash takes the moved entries out of the tree and the picks, and keeps
// the ones that stayed in place together with the reason.
func (m *browseModel) applyTrash(msg trashDoneMsg) {
	m.view = viewList
	m.results = append(m.results, msg.results...)
	byPath := map[string]cleanup.Result{}
	for _, r := range msg.results {
		if len(r.Paths) == 1 {
			byPath[r.Paths[0]] = r
		}
	}

	var kept []pick
	var moved int
	var movedSize int64
	for _, p := range m.picked {
		r, tried := byPath[p.node.Path]
		if !tried || r.Outcome != cleanup.OutcomeTrashed {
			if tried {
				p.failed = r.Reason
			}
			kept = append(kept, p)
			continue
		}
		moved++
		movedSize += r.Trashed
		m.remove(p)
		m.changed = true
	}
	m.picked = kept
	m.pickedCursor = 0

	var parts []string
	if moved > 0 {
		parts = append(parts, fmt.Sprintf("휴지통으로 %d개 옮김 (%s) — %s", moved, output.FormatSize(movedSize), output.TrashHint(runtime.GOOS)))
	}
	if failed := len(msg.results) - moved; failed > 0 {
		parts = append(parts, fmt.Sprintf("못 옮김 %d개 — c로 이유 보기", failed))
	}
	if msg.err != nil {
		parts = append(parts, msg.err.Error())
	}
	m.status = strings.Join(parts, " · ")
	m.cursor = min(m.cursor, max(len(m.current().Children)-1, 0))
	m.scroll()
}

// remove takes a moved entry out of its parent and shrinks every folder
// above it, so the tree matches the disk without another scan.
func (m *browseModel) remove(p pick) {
	parent := p.chain[len(p.chain)-1]
	for i, c := range parent.Children {
		if c == p.node {
			parent.Children = append(parent.Children[:i:i], parent.Children[i+1:]...)
			break
		}
	}
	for _, a := range p.chain {
		a.Size -= p.node.Size
	}
	if !m.multi {
		m.total -= p.node.Size
	}
	under := p.node.Path + string(filepath.Separator)
	for path := range m.rescans {
		if path == p.node.Path || strings.HasPrefix(path, under) {
			delete(m.rescans, path)
		}
	}
	// When the screen was showing the moved folder or something in it, step
	// back out to its parent.
	for i, n := range m.stack {
		if n == p.node {
			m.stack = m.stack[:i]
			m.cursor, m.cursors, m.offset = m.cursors[i-1], m.cursors[:i-1], 0
			break
		}
	}
}

// listHeight is how many rows fit between the header and the footer.
func (m browseModel) listHeight() int {
	return max(m.height-10, 3)
}

func (m *browseModel) scroll() {
	h := m.listHeight()
	cursor := m.cursor
	if m.view == viewPicked {
		cursor = m.pickedCursor
	}
	if cursor < m.offset {
		m.offset = cursor
	}
	if cursor >= m.offset+h {
		m.offset = cursor - h + 1
	}
}

func (m browseModel) short(p string) string {
	if m.opts.Home != "" {
		if p == m.opts.Home {
			return "~"
		}
		if rest, ok := strings.CutPrefix(p, m.opts.Home+string(filepath.Separator)); ok {
			return "~" + string(filepath.Separator) + rest
		}
	}
	return p
}

func (m browseModel) View() string {
	switch m.view {
	case viewPicked:
		return m.viewPicked()
	case viewConfirm, viewMoving:
		return m.viewConfirm()
	}
	return m.viewList()
}

const barWidth = 20

func bar(frac float64) string {
	n := min(max(int(frac*barWidth+0.5), 0), barWidth)
	return strings.Repeat("█", n) + strings.Repeat("░", barWidth-n)
}

// fit pads or cuts s to exactly w terminal cells.
func fit(s string, w int) string {
	return runewidth.FillRight(runewidth.Truncate(output.Printable(s), w, "…"), w)
}

func (m browseModel) header() string {
	var b strings.Builder
	cur := m.current()
	title := cur.Name
	if cur.Path != "" {
		title = m.short(cur.Path)
	}
	fmt.Fprintf(&b, "%s%s%s  %s", bold, output.Printable(title), reset, output.FormatSize(cur.Size))
	if cur.Shared > 0 {
		fmt.Fprintf(&b, "  공유 %s", output.FormatSize(cur.Shared))
	}
	b.WriteString("\n")
	if note := m.scanNote(); note != "" {
		fmt.Fprintf(&b, "%s%s%s\n", dim, note, reset)
	}
	if t := m.tree(); t != nil {
		var notes []string
		if t.PermissionDenied > 0 {
			notes = append(notes, fmt.Sprintf("권한 때문에 못 읽음 %d개", t.PermissionDenied))
		}
		if t.Hidden > 0 {
			notes = append(notes, "숨은 공간 "+output.FormatSize(t.Hidden))
		}
		if len(notes) > 0 {
			fmt.Fprintf(&b, "%s%s%s\n", dim, strings.Join(notes, " · "), reset)
		}
	}
	return b.String()
}

func (m browseModel) viewList() string {
	var b strings.Builder
	b.WriteString(m.header() + "\n")

	cur := m.current()
	inPicked := m.insidePicked()
	nameW := max(m.width-(2+4+2+barWidth+2+9+2+4+1), 16)
	end := min(m.offset+m.listHeight(), len(cur.Children))
	for i := m.offset; i < end; i++ {
		c := cur.Children[i]
		blocked := m.blockedReason(c) != ""
		box := "[ ]"
		switch {
		case inPicked || m.pickedIndex(c) >= 0:
			box = "[x]"
		case blocked:
			box = " - "
		}
		pointer := "  "
		if i == m.cursor {
			pointer = "▸ "
		}
		name := c.Name
		if c.IsDir {
			name += string(os.PathSeparator)
		}
		frac := 0.0
		if cur.Size > 0 {
			frac = float64(c.Size) / float64(cur.Size)
		}
		line := fmt.Sprintf("%s%s %s  %s  %9s  %3.0f%%", pointer, box, fit(name, nameW), bar(frac), output.FormatSize(c.Size), frac*100)
		if blocked || inPicked {
			line = dim + line + reset
		}
		b.WriteString(line + "\n")
	}
	switch {
	case len(cur.Children) == 0 && cur.TruncatedN == 0:
		fmt.Fprintf(&b, "%s  (비어 있음)%s\n", dim, reset)
	case cur.TruncatedN > 0 && end == len(cur.Children):
		fmt.Fprintf(&b, "%s       그 밖 파일 %d개 · 합계 %s%s\n", dim, cur.TruncatedN, output.FormatSize(cur.TruncatedSize), reset)
	}
	if end < len(cur.Children) {
		fmt.Fprintf(&b, "%s       ↓ %d개 더%s\n", dim, len(cur.Children)-end, reset)
	}

	fmt.Fprintf(&b, "\n모아 둔 것 %d개 · %s — 휴지통으로만 옮김(영구 삭제 아님)\n", len(m.picked), output.FormatSize(m.pickedSize()))
	if m.status != "" {
		b.WriteString(output.Printable(m.status) + "\n")
	}
	fmt.Fprintf(&b, "%s↑↓ 이동 · ⏎/→ 들어가기 · ←/backspace 위로 · space 담기·빼기 · c 모아 둔 것 · t 휴지통으로 · r 다시 스캔 · R 전체 · q 끝%s\n", dim, reset)
	return b.String()
}

func (m browseModel) viewPicked() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s모아 둔 것 %d개%s  %s\n\n", bold, len(m.picked), reset, output.FormatSize(m.pickedSize()))
	if len(m.picked) == 0 {
		fmt.Fprintf(&b, "%s  (없음) 목록에서 space로 담는다%s\n", dim, reset)
	}
	pathW := max(m.width-(2+2+9+1), 20)
	end := min(m.offset+m.listHeight(), len(m.picked))
	for i := m.offset; i < end; i++ {
		p := m.picked[i]
		pointer := "  "
		if i == m.pickedCursor {
			pointer = "▸ "
		}
		fmt.Fprintf(&b, "%s%s  %9s\n", pointer, fit(m.short(p.node.Path), pathW), output.FormatSize(p.node.Size))
		if p.failed != "" {
			fmt.Fprintf(&b, "%s    못 옮김: %s%s\n", dim, output.Printable(p.failed), reset)
		}
	}
	if m.status != "" {
		b.WriteString("\n" + output.Printable(m.status) + "\n")
	}
	fmt.Fprintf(&b, "\n%s↑↓ 이동 · space 빼기 · t 휴지통으로 · c 목록으로 · q 끝%s\n", dim, reset)
	return b.String()
}

func (m browseModel) viewConfirm() string {
	var b strings.Builder
	size := "(" + output.FormatSize(m.pickedSize()) + ")"
	if m.stale {
		// The sizes are a saved scan's; the move itself checks the disk again.
		size += " (저장본 기준, " + age(m.scannedAt, m.now()) + ")"
	}
	fmt.Fprintf(&b, "%s다음 %d개 항목을 휴지통으로 옮깁니다 %s — 영구 삭제 아님%s\n\n", bold, len(m.picked), size, reset)
	pathW := max(m.width-(2+2+9+1), 20)
	shown := min(len(m.picked), m.listHeight())
	for _, p := range m.picked[:shown] {
		fmt.Fprintf(&b, "  %s  %9s\n", fit(m.short(p.node.Path), pathW), output.FormatSize(p.node.Size))
	}
	if rest := len(m.picked) - shown; rest > 0 {
		fmt.Fprintf(&b, "%s  … 외 %d개%s\n", dim, rest, reset)
	}
	if m.view == viewMoving {
		b.WriteString("\n휴지통으로 옮기는 중 …\n")
	} else {
		b.WriteString("\n휴지통으로 옮길까요? y 휴지통으로 옮김 · 그 외 키 돌아가기\n")
	}
	return b.String()
}
