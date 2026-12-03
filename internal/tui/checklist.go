// @author Seok Kyun. Choi.
// @since 2026-10-23

// Package tui is the interactive checklist for `diskman clean`.
package tui

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/syakuis/go-diskman/internal/cleanup"
	"github.com/syakuis/go-diskman/internal/output"
)

const (
	dim   = "\x1b[2m"
	bold  = "\x1b[1m"
	reset = "\x1b[0m"
)

type model struct {
	items    []cleanup.Item
	selected []bool
	cursor   int
	offset   int // first visible item row
	height   int
	refilled int64
	home     string
	note     string // read-only line under the list (unruled logs and temp files)

	// rules is how many of items are rule items; the stale items follow them.
	rules int
	// stale describes the stale group (thresholds, iCloud warning); nil
	// when there is none.
	stale *output.StaleSection
	now   time.Time

	confirming bool
	done       bool // user confirmed deletion
}

// Select shows the checklist and returns the items the user confirmed: rule
// items to delete and stale items to move to the trash (tell them apart by
// Rule.Group). ok is false when the user cancelled. Safe items start
// selected, review and stale items unselected; items that are not ready
// cannot be selected. stale, when not nil, is listed as a third group below
// the rule items, in its own order. note, when not empty, is shown under the
// list as information only.
func Select(items []cleanup.Item, stale *output.StaleSection, refilled int64, home, note string) ([]cleanup.Item, bool, error) {
	m := newModel(items, stale, refilled, home, note)
	final, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	if err != nil {
		return nil, false, err
	}
	fm := final.(model)
	if !fm.done {
		return nil, false, nil
	}
	return fm.chosen(), true, nil
}

func newModel(items []cleanup.Item, stale *output.StaleSection, refilled int64, home, note string) model {
	items = output.SortByGroup(items)
	m := model{rules: len(items), refilled: refilled, home: home, note: note, height: 24, now: time.Now()}
	if stale != nil && len(stale.Items) > 0 {
		m.stale = stale
		items = append(items, stale.Items...)
	}
	m.items = items
	m.selected = make([]bool, len(items))
	for i, it := range items {
		m.selected[i] = it.Rule.Group == cleanup.GroupSafe && it.Status == cleanup.StatusReady
	}
	return m
}

func (m model) chosen() []cleanup.Item {
	var out []cleanup.Item
	for i, it := range m.items {
		if m.selected[i] {
			out = append(out, it)
		}
	}
	return out
}

// chosenSplit returns the chosen rule items (deleted for good) and the
// chosen stale items (moved to the trash).
func (m model) chosenSplit() (deleted, trashed []cleanup.Item) {
	for _, it := range m.chosen() {
		if it.Rule.Group == cleanup.GroupStale {
			trashed = append(trashed, it)
		} else {
			deleted = append(deleted, it)
		}
	}
	return deleted, trashed
}

func sizeOf(items []cleanup.Item) int64 {
	var total int64
	for _, it := range items {
		total += it.Size
	}
	return total
}

func (m model) chosenSize() int64 { return sizeOf(m.chosen()) }

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
	case tea.KeyMsg:
		if m.confirming {
			switch msg.String() {
			case "y", "Y":
				m.done = true
				return m, tea.Quit
			case "ctrl+c", "q":
				return m, tea.Quit
			default:
				m.confirming = false
			}
			return m, nil
		}
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.items)-1 {
				m.cursor++
			}
		case " ":
			if len(m.items) > 0 && m.items[m.cursor].Status == cleanup.StatusReady {
				m.selected[m.cursor] = !m.selected[m.cursor]
			}
		case "a":
			m.toggleGroup()
		case "enter":
			if len(m.chosen()) > 0 {
				m.confirming = true
			}
		}
	}
	m.scroll()
	return m, nil
}

// toggleGroup selects every ready item in the cursor's group, or clears
// them all if they were already all selected. It does nothing in the stale
// group, whose items are picked one by one.
func (m *model) toggleGroup() {
	if len(m.items) == 0 {
		return
	}
	g := m.items[m.cursor].Rule.Group
	if g == cleanup.GroupStale {
		return
	}
	all := true
	for i, it := range m.items {
		if it.Rule.Group == g && it.Status == cleanup.StatusReady && !m.selected[i] {
			all = false
		}
	}
	for i, it := range m.items {
		if it.Rule.Group == g && it.Status == cleanup.StatusReady {
			m.selected[i] = !all
		}
	}
}

// listHeight is how many item rows fit between the header and the detail/footer.
func (m model) listHeight() int {
	return max(m.height-10, 3)
}

func (m *model) scroll() {
	h := m.listHeight()
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+h {
		m.offset = m.cursor - h + 1
	}
}

func (m model) View() string {
	var b strings.Builder
	// The stale items are not part of the header's count and total.
	b.WriteString(output.CleanHeader(m.items[:m.rules], m.refilled) + "\n")

	if len(m.items) == 0 {
		b.WriteString("\n지울 후보가 없습니다. q 종료\n")
		if m.note != "" {
			fmt.Fprintf(&b, "%s%s — 종료하면 목록을 보여 줍니다%s\n", dim, m.note, reset)
		}
		return b.String()
	}

	if m.confirming {
		deleted, trashed := m.chosenSplit()
		list := func(items []cleanup.Item) {
			for _, it := range items {
				fmt.Fprintf(&b, "  %-28s %-50s %12s\n", output.Printable(it.Rule.Name), output.Printable(it.Location(m.home)), output.ItemSize(it))
			}
		}
		if len(deleted) > 0 {
			fmt.Fprintf(&b, "\n%s다음 %d개 항목을 영구 삭제합니다 (%s)%s\n\n", bold, len(deleted), output.FormatSize(sizeOf(deleted)), reset)
			list(deleted)
		}
		if len(trashed) > 0 {
			fmt.Fprintf(&b, "\n%s다음 %d개 항목을 휴지통으로 옮깁니다 (%s) — 영구 삭제 아님%s\n\n", bold, len(trashed), output.FormatSize(sizeOf(trashed)), reset)
			list(trashed)
		}
		switch {
		case len(deleted) == 0:
			b.WriteString("\n휴지통으로 옮길까요? y 휴지통으로 옮김 · 그 외 키 돌아가기\n")
		case len(trashed) == 0:
			b.WriteString("\n삭제할까요? y 삭제 · 그 외 키 돌아가기\n")
		default:
			b.WriteString("\n진행할까요? y 삭제하고 휴지통으로 옮김 · 그 외 키 돌아가기\n")
		}
		return b.String()
	}

	end := min(m.offset+m.listHeight(), len(m.items))
	var group cleanup.Group
	for i := m.offset; i < end; i++ {
		it := m.items[i]
		if it.Rule.Group != group || i == m.offset {
			group = it.Rule.Group
			if group == cleanup.GroupStale {
				fmt.Fprintf(&b, "\n %s%s (%s)%s\n", bold, output.GroupTitle(group), m.stale.Criteria(), reset)
				if m.stale.ICloud != "" {
					fmt.Fprintf(&b, "  ⚠ %s\n", m.stale.ICloud)
				}
			} else {
				fmt.Fprintf(&b, "\n %s%s%s\n", bold, output.GroupTitle(group), reset)
			}
		}
		if group == cleanup.GroupStale {
			b.WriteString(m.staleRow(i) + "\n")
			continue
		}
		box := "[ ]"
		if m.selected[i] {
			box = "[x]"
		}
		if it.Status != cleanup.StatusReady {
			box = " - "
		}
		cur := "  "
		if i == m.cursor {
			cur = "▸ "
		}
		line := fmt.Sprintf("%s%s %-28s %-50s %12s", cur, box, it.Rule.Name, it.Location(m.home), output.ItemSize(it))
		if it.Status != cleanup.StatusReady {
			note := it.Note
			if it.Command != "" {
				note = "↳ " + it.Command
			}
			line = dim + line + "   " + note + reset
		}
		b.WriteString(line + "\n")
	}

	it := m.items[m.cursor]
	switch {
	case it.Rule.Group == cleanup.GroupStale:
		days := int(m.now.Sub(it.Newest) / (24 * time.Hour))
		fmt.Fprintf(&b, "\n%s마지막 수정 %s (%d일 전) — 오래 안 연 것이 아니라 오래 안 바뀐 것. 무엇인지 diskman은 모른다 — 확인 후 고른다%s\n",
			dim, it.Newest.Format("2006-01-02"), days, reset)
		fmt.Fprintf(&b, "%s고르면: 휴지통으로 옮김(영구 삭제 아님) — %s%s\n", dim, output.TrashHint(runtime.GOOS), reset)
	case it.Command != "":
		fmt.Fprintf(&b, "\n%s왜: %s%s\n", dim, it.Rule.Reason, reset)
		fmt.Fprintf(&b, "%sdiskman은 지우지 않음 — 사람이 직접 실행: %s%s\n", dim, it.Command, reset)
	default:
		fmt.Fprintf(&b, "\n%s왜: %s%s\n", dim, it.Rule.Reason, reset)
		fmt.Fprintf(&b, "%s지우면: %s%s\n", dim, it.Rule.Regen, reset)
	}
	if it.Note != "" && it.Status == cleanup.StatusReady {
		fmt.Fprintf(&b, "%s참고: %s%s\n", dim, it.Note, reset)
	}
	if m.note != "" {
		fmt.Fprintf(&b, "\n%s%s — 종료하면 목록을 보여 줍니다%s", dim, m.note, reset)
	}
	keys := "a 그룹 전체 · enter 삭제"
	if it.Rule.Group == cleanup.GroupStale {
		keys = "하나씩 선택(a 없음) · enter 휴지통으로 옮김"
	}
	fmt.Fprintf(&b, "\n선택 %d개 · %s   ↑↓ 이동 · space 선택 · %s · q 취소\n",
		len(m.chosen()), output.FormatSize(m.chosenSize()), keys)
	return b.String()
}

// staleRow renders one stale item: name, location, size and the date it was
// last modified.
func (m model) staleRow(i int) string {
	it := m.items[i]
	box := "[ ]"
	if m.selected[i] {
		box = "[x]"
	}
	if it.Status != cleanup.StatusReady {
		box = " - "
	}
	cur := "  "
	if i == m.cursor {
		cur = "▸ "
	}
	line := fmt.Sprintf("%s%s %-28s %-50s %12s   %s", cur, box, output.Printable(it.Rule.Name), output.Printable(it.Location(m.home)),
		output.ItemSize(it), it.Newest.Format("2006-01-02"))
	if it.Status != cleanup.StatusReady {
		return dim + line + "   " + it.Note + reset
	}
	return line
}
