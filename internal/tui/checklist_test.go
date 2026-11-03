// @author Seok Kyun. Choi.
// @since 2026-10-23
package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/syakuis/go-diskman/internal/cleanup"
)

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(m model, keys ...string) model {
	for _, k := range keys {
		next, _ := m.Update(key(k))
		m = next.(model)
	}
	return m
}

func testModel() model {
	items := []cleanup.Item{
		{Rule: &cleanup.Rule{ID: "safe", Group: cleanup.GroupSafe}, Size: 10, Status: cleanup.StatusReady},
		{Rule: &cleanup.Rule{ID: "busy", Group: cleanup.GroupSafe}, Size: 20, Status: cleanup.StatusInUse},
		{Rule: &cleanup.Rule{ID: "review", Group: cleanup.GroupReview}, Size: 30, Status: cleanup.StatusReady},
	}
	m := model{items: items, selected: make([]bool, len(items)), height: 30}
	for i, it := range items {
		m.selected[i] = it.Rule.Group == cleanup.GroupSafe && it.Status == cleanup.StatusReady
	}
	return m
}

func chosenIDs(m model) []string {
	var ids []string
	for _, it := range m.chosen() {
		ids = append(ids, it.Rule.ID)
	}
	return ids
}

func TestChecklistInitialSelection(t *testing.T) {
	if got := chosenIDs(testModel()); len(got) != 1 || got[0] != "safe" {
		t.Errorf("initial selection = %v, want only the ready safe item", got)
	}
}

func TestChecklistBusyItemNotSelectable(t *testing.T) {
	m := press(testModel(), "down", " ")
	if m.selected[1] {
		t.Error("an in-use item must not be selectable")
	}
}

func TestChecklistConfirmFlow(t *testing.T) {
	m := press(testModel(), "down", "down", " ", "enter")
	if !m.confirming || m.done {
		t.Fatal("enter must open the confirmation, not delete")
	}
	if back := press(m, "n"); back.confirming || back.done {
		t.Error("any key other than y must go back to the list")
	}
	m = press(m, "y")
	if !m.done {
		t.Error("y must confirm")
	}
	if got := chosenIDs(m); len(got) != 2 {
		t.Errorf("chosen = %v, want safe and review", got)
	}
}

func TestChecklistQuitCancels(t *testing.T) {
	if m := press(testModel(), "q"); m.done {
		t.Error("q must cancel without confirming")
	}
}

func TestChecklistShowsNote(t *testing.T) {
	m := testModel()
	if strings.Contains(m.View(), "종료하면 목록을") {
		t.Error("no note must print no note line")
	}
	m.note = "규칙에 없는 로그·임시 파일 2개 · 3.0MB (참고용, 삭제 대상 아님)"
	if !strings.Contains(m.View(), m.note) {
		t.Errorf("view must show the note:\n%s", m.View())
	}
}
