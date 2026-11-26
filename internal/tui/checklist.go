// @author Seok Kyun. Choi.
// @since 2026-10-23

// Package tui is the interactive checklist for `diskman clean`.
package tui

import (
	"fmt"
	"strings"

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

	confirming bool
	done       bool // user confirmed deletion
}

// Select shows the checklist and returns the items the user confirmed for
// deletion. ok is false when the user cancelled. Safe items start
// selected, review items unselected; items that are not ready cannot be
// selected. note, when not empty, is shown under the list as information
// only.
func Select(items []cleanup.Item, refilled int64, home, note string) ([]cleanup.Item, bool, error) {
	items = output.SortByGroup(items)
	m := model{items: items, selected: make([]bool, len(items)), refilled: refilled, home: home, note: note, height: 24}
	for i, it := range items {
		m.selected[i] = it.Rule.Group == cleanup.GroupSafe && it.Status == cleanup.StatusReady
	}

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

func (m model) chosen() []cleanup.Item {
	var out []cleanup.Item
	for i, it := range m.items {
		if m.selected[i] {
			out = append(out, it)
		}
	}
	return out
}

func (m model) chosenSize() int64 {
	var total int64
	for _, it := range m.chosen() {
		total += it.Size
	}
	return total
}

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
// them all if they were already all selected.
func (m *model) toggleGroup() {
	if len(m.items) == 0 {
		return
	}
	g := m.items[m.cursor].Rule.Group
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
	b.WriteString(output.CleanHeader(m.items, m.refilled) + "\n")

	if len(m.items) == 0 {
		b.WriteString("\n지울 후보가 없습니다. q 종료\n")
		if m.note != "" {
			fmt.Fprintf(&b, "%s%s — 종료하면 목록을 보여 줍니다%s\n", dim, m.note, reset)
		}
		return b.String()
	}

	if m.confirming {
		fmt.Fprintf(&b, "\n%s다음 %d개 항목을 영구 삭제합니다 (%s)%s\n\n", bold, len(m.chosen()), output.FormatSize(m.chosenSize()), reset)
		for _, it := range m.chosen() {
			fmt.Fprintf(&b, "  %-28s %-50s %12s\n", it.Rule.Name, it.Location(m.home), output.ItemSize(it))
		}
		b.WriteString("\n삭제할까요? y 삭제 · 그 외 키 돌아가기\n")
		return b.String()
	}

	end := min(m.offset+m.listHeight(), len(m.items))
	var group cleanup.Group
	for i := m.offset; i < end; i++ {
		it := m.items[i]
		if it.Rule.Group != group || i == m.offset {
			group = it.Rule.Group
			fmt.Fprintf(&b, "\n %s%s%s\n", bold, output.GroupTitle(group), reset)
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
	fmt.Fprintf(&b, "\n%s왜: %s%s\n", dim, it.Rule.Reason, reset)
	if it.Command != "" {
		fmt.Fprintf(&b, "%sdiskman은 지우지 않음 — 사람이 직접 실행: %s%s\n", dim, it.Command, reset)
	} else {
		fmt.Fprintf(&b, "%s지우면: %s%s\n", dim, it.Rule.Regen, reset)
	}
	if it.Note != "" && it.Status == cleanup.StatusReady {
		fmt.Fprintf(&b, "%s참고: %s%s\n", dim, it.Note, reset)
	}
	if m.note != "" {
		fmt.Fprintf(&b, "\n%s%s — 종료하면 목록을 보여 줍니다%s", dim, m.note, reset)
	}
	fmt.Fprintf(&b, "\n선택 %d개 · %s   ↑↓ 이동 · space 선택 · a 그룹 전체 · enter 삭제 · q 취소\n",
		len(m.chosen()), output.FormatSize(m.chosenSize()))
	return b.String()
}
