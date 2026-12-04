// @author Seok Kyun. Choi.
// @since 2026-12-04
package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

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
}

// Browse shows the trees of a browse scan (diskusage.TreeOptions.Browse) for
// stepping through folder by folder, picking entries and moving the picked
// ones to the trash. total is the size shown when there are several trees.
// It returns the result of every move made before the user quit. The trees
// are updated in place: a trashed entry is taken out and its ancestors shrink.
func Browse(trees []*diskusage.Node, total int64, opts BrowseOptions) ([]cleanup.Result, error) {
	final, err := tea.NewProgram(newBrowseModel(trees, total, opts), tea.WithAltScreen()).Run()
	if err != nil {
		return nil, err
	}
	return final.(browseModel).results, nil
}

type browseView int

const (
	viewList browseView = iota
	viewPicked
	viewConfirm
	viewMoving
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
}

// trashDoneMsg carries what opts.Trash returned.
type trashDoneMsg struct {
	results []cleanup.Result
	err     error
}

func newBrowseModel(trees []*diskusage.Node, total int64, opts BrowseOptions) browseModel {
	m := browseModel{opts: opts, width: 100, height: 24, blocked: map[*diskusage.Node]string{}}
	if len(trees) == 1 {
		m.stack = []*diskusage.Node{trees[0]}
	} else {
		m.multi = true
		m.stack = []*diskusage.Node{{Name: "스캔한 경로", IsDir: true, Size: total, Children: trees}}
	}
	return m
}

func (m browseModel) Init() tea.Cmd { return nil }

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
	case tea.KeyMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.view {
		case viewMoving:
			// Keys wait until the move is done.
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
	}
	m.scroll()
	return m, nil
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
	return max(m.height-9, 3)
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
	fmt.Fprintf(&b, "%s↑↓ 이동 · ⏎/→ 들어가기 · ←/backspace 위로 · space 담기·빼기 · c 모아 둔 것 · t 휴지통으로 · q 끝%s\n", dim, reset)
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
	fmt.Fprintf(&b, "%s다음 %d개 항목을 휴지통으로 옮깁니다 (%s) — 영구 삭제 아님%s\n\n", bold, len(m.picked), output.FormatSize(m.pickedSize()), reset)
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
