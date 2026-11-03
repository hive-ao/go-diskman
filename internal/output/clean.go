// @author Seok Kyun. Choi.
// @since 2026-10-23
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/syakuis/go-diskman/internal/cleanup"
)

// GroupTitle is the display title of a cleanup group.
func GroupTitle(g cleanup.Group) string {
	if g == cleanup.GroupSafe {
		return "지워도 되는 것"
	}
	return "확인이 필요한 것"
}

// ItemSize renders an item's size, prefixed with "최대" for estimates.
func ItemSize(it cleanup.Item) string {
	if it.Estimate {
		return "최대 " + FormatSize(it.Size)
	}
	return FormatSize(it.Size)
}

// CleanItem is one cleanup candidate in JSON output.
type CleanItem struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Group    cleanup.Group      `json:"group"`
	Paths    []string           `json:"paths,omitempty"`
	Label    string             `json:"label,omitempty"`
	App      string             `json:"app,omitempty"`
	Size     int64              `json:"size"`
	Estimate bool               `json:"estimate"`
	Status   cleanup.ItemStatus `json:"status"`
	Note     string             `json:"note,omitempty"`
	Reason   string             `json:"reason"`
	Regen    string             `json:"regen"`
	// NeedsManualReview marks items a person must judge (anything outside the safe group).
	NeedsManualReview bool `json:"needs_manual_review,omitempty"`
}

// CleanListData is the JSON shape of the candidate list.
type CleanListData struct {
	Refilled int64       `json:"refilled"`
	Items    []CleanItem `json:"items"`
}

// CleanList builds the JSON shape of the candidate list, safe items first.
func CleanList(items []cleanup.Item, refilled int64) CleanListData {
	out := CleanListData{Refilled: refilled, Items: []CleanItem{}}
	for _, it := range SortByGroup(items) {
		out.Items = append(out.Items, CleanItem{
			ID: it.Rule.ID, Name: it.Rule.Name, Group: it.Rule.Group, Paths: it.Paths, Label: it.Label,
			App: it.App, Size: it.Size, Estimate: it.Estimate, Status: it.Status, Note: it.Note,
			Reason: it.Rule.Reason, Regen: it.Rule.Regen,
			NeedsManualReview: it.Rule.Group != cleanup.GroupSafe,
		})
	}
	return out
}

// RuleView is one rule in JSON output.
type RuleView struct {
	ID     string        `json:"id"`
	Name   string        `json:"name"`
	Group  cleanup.Group `json:"group"`
	Source string        `json:"source"`
	Reason string        `json:"reason"`
	Regen  string        `json:"regen"`
}

// RuleViews builds the JSON shape of the merged rule catalog.
func RuleViews(rules []cleanup.Rule) []RuleView {
	out := make([]RuleView, 0, len(rules))
	for _, r := range rules {
		out = append(out, RuleView{ID: r.ID, Name: r.Name, Group: r.Group, Source: r.Source, Reason: r.Reason, Regen: r.Regen})
	}
	return out
}

// SortByGroup returns items with safe ones first, keeping order within a group.
func SortByGroup(items []cleanup.Item) []cleanup.Item {
	var out []cleanup.Item
	for _, g := range []cleanup.Group{cleanup.GroupSafe, cleanup.GroupReview} {
		for _, it := range items {
			if it.Rule.Group == g {
				out = append(out, it)
			}
		}
	}
	return out
}

// WriteCleanList renders cleanup candidates grouped safe-then-review.
// refilled is the space that came back since the last cleanup; home
// shortens paths to "~".
func WriteCleanList(w io.Writer, format Format, items []cleanup.Item, refilled int64, home string) error {
	items = SortByGroup(items)
	switch format {
	case FormatJSON:
		out := CleanList(items, refilled)
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	case FormatHuman, "":
	default:
		return fmt.Errorf("알 수 없는 출력 형식: %s", format)
	}

	fmt.Fprintln(w, CleanHeader(items, refilled))
	var group cleanup.Group
	for _, it := range items {
		if it.Rule.Group != group {
			group = it.Rule.Group
			fmt.Fprintf(w, "\n %s\n", GroupTitle(group))
		}
		line := fmt.Sprintf("  %-28s %-60s %12s", it.Rule.Name, it.Location(home), ItemSize(it))
		if it.Status != cleanup.StatusReady || it.Note != "" {
			line += "   " + it.Note
		}
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	return nil
}

// CleanHeader is the summary line shown above the candidate list.
func CleanHeader(items []cleanup.Item, refilled int64) string {
	var total int64
	for _, it := range items {
		total += it.Size
	}
	header := fmt.Sprintf("🧹 후보 %d개 · 합계 %s", len(items), FormatSize(total))
	if refilled > 0 {
		header += fmt.Sprintf(" · 지난 정리 이후 +%s 다시 참", FormatSize(refilled))
	}
	return header
}

// WriteCleanResults renders what a deletion did, one line per item.
func WriteCleanResults(w io.Writer, results []cleanup.Result) {
	var total int64
	for _, r := range results {
		total += r.Freed
		line := fmt.Sprintf("  %-7s %-30s %10s", r.Outcome, r.ID, FormatSize(r.Freed))
		if r.Reason != "" {
			line += "   " + r.Reason
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintf(w, "🎉 %s 회수\n", FormatSize(total))
}

// WriteRules lists the merged rule catalog with each rule's source.
func WriteRules(w io.Writer, rules []cleanup.Rule) {
	for _, r := range rules {
		fmt.Fprintf(w, "%-30s %-7s %-8s %s\n", r.ID, r.Group, r.Source, r.Name)
	}
}

// kindTitle is the heading of a Discovered kind.
func kindTitle(kind string) string {
	switch kind {
	case cleanup.KindLog:
		return "로그·덤프 파일"
	case cleanup.KindTemp:
		return "임시·백업 파일"
	case cleanup.KindDir:
		return "tmp·log 폴더"
	}
	return "캐시 폴더"
}

// WriteDiscovered lists cache, log and temporary candidates no rule covers,
// grouped by kind.
func WriteDiscovered(w io.Writer, found []cleanup.Discovered, home string) {
	if len(found) == 0 {
		fmt.Fprintln(w, "규칙에 없는 큰 캐시·로그·임시 파일 후보가 없습니다.")
		return
	}
	fmt.Fprintln(w, "규칙에 없는 큰 후보 (읽기 전용 — 규칙 추가·제외 설정 검토용)")
	kind := ""
	for _, d := range found {
		if d.Kind != kind {
			kind = d.Kind
			fmt.Fprintf(w, "\n %s\n", kindTitle(kind))
		}
		p := d.Path
		if rest, ok := strings.CutPrefix(p, home+"/"); ok {
			p = "~/" + rest
		}
		when := ""
		if !d.MTime.IsZero() {
			when = d.MTime.Format("2006-01-02")
		}
		fmt.Fprintf(w, "  %10s  %-10s  %s\n", FormatSize(d.Size), when, Printable(p))
	}
}
