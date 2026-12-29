// @author Seok Kyun. Choi.
// @since 2026-10-23
package output

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/syakuis/go-diskman/internal/cleanup"
)

// GroupTitle is the display title of a cleanup group.
func GroupTitle(g cleanup.Group) string {
	switch g {
	case cleanup.GroupSafe:
		return "지워도 되는 것"
	case cleanup.GroupManual:
		if runtime.GOOS == "windows" {
			return "사람이 직접 칠 명령 (관리자 권한 영역 — diskman은 지우지 않음)"
		}
		return "사람이 직접 칠 명령 (sudo 영역 — diskman은 지우지 않음)"
	case cleanup.GroupStale:
		return "오래되고 큰 항목 — 규칙 없음, 직접 판단"
	}
	return "확인이 필요한 것"
}

// ItemSize renders an item's size, prefixed with "최대" for estimates.
func ItemSize(it cleanup.Item) string {
	if it.SizeUnknown {
		return "크기 모름"
	}
	if it.SizeMin {
		return "최소 " + FormatSize(it.Size)
	}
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
	// Kind is "manual" for items a person handles with Command (diskman never
	// deletes them) and "delete" for the rest.
	Kind string `json:"kind"`
	// Command is the command a person runs themselves (kind manual only).
	Command string `json:"command,omitempty"`
	// SizeMin means size is a lower bound: some entries were unreadable.
	SizeMin bool `json:"size_min,omitempty"`
	// SizeUnknown means nothing could be measured; size is 0 (kind manual only).
	SizeUnknown bool `json:"size_unknown,omitempty"`
	// NeedsManualReview marks items a person must judge (anything outside the safe group).
	NeedsManualReview bool `json:"needs_manual_review,omitempty"`
	// Newest is the most recent modification time of the item and everything
	// below it, RFC 3339 (group stale only).
	Newest string `json:"newest,omitempty"`
}

// StaleSection is the "old and large" group of the candidate list. Its items
// are kept apart from the rule items: they are shown, never deleted with them.
type StaleSection struct {
	Items     []cleanup.Item
	OlderThan time.Duration
	MinSize   int64
	// ICloud is the iCloud sync warning for the group head, or "".
	ICloud string
}

// StaleInfo is the JSON summary of how the stale group was searched.
type StaleInfo struct {
	OlderThanDays int    `json:"older_than_days"`
	MinSize       int64  `json:"min_size"`
	ICloudWarning string `json:"icloud_warning,omitempty"`
}

// Criteria renders the search thresholds, e.g. "180일 이상 · 500.0MB 이상".
func (s *StaleSection) Criteria() string {
	age := fmt.Sprintf("%d일", int(s.OlderThan/(24*time.Hour)))
	if s.OlderThan%(24*time.Hour) != 0 {
		age = s.OlderThan.String()
	}
	return fmt.Sprintf("%s 이상 · %s 이상", age, FormatSize(s.MinSize))
}

// WithStale returns d with the stale items appended after the rule items
// (group "stale", id "stale", kind "trash", newest set) and the search
// summary filled in. A nil section returns d unchanged.
func (d CleanListData) WithStale(s *StaleSection) CleanListData {
	if s == nil {
		return d
	}
	d.Stale = &StaleInfo{OlderThanDays: int(s.OlderThan / (24 * time.Hour)), MinSize: s.MinSize, ICloudWarning: s.ICloud}
	for _, it := range s.Items {
		d.Items = append(d.Items, CleanItem{
			Kind: "trash", ID: it.Rule.ID, Name: it.Rule.Name, Group: it.Rule.Group, Paths: it.Paths,
			Size: it.Size, Status: it.Status, Note: it.Note, Reason: it.Rule.Reason, Regen: it.Rule.Regen,
			NeedsManualReview: true, Newest: it.Newest.Format(time.RFC3339),
		})
	}
	return d
}

// writeStale prints the stale group: its thresholds, the iCloud warning and
// one line per item with the date it was last modified. Nothing is printed
// without items.
func writeStale(w io.Writer, s *StaleSection, home string) {
	if s == nil || len(s.Items) == 0 {
		return
	}
	fmt.Fprintf(w, "\n %s (%s)\n", GroupTitle(cleanup.GroupStale), s.Criteria())
	if s.ICloud != "" {
		fmt.Fprintf(w, "  ⚠ %s\n", s.ICloud)
	}
	for _, it := range s.Items {
		line := fmt.Sprintf("  %-28s %-60s %12s   %s", Printable(it.Rule.Name), Printable(it.Location(home)), ItemSize(it), it.Newest.Format("2006-01-02"))
		if it.Note != "" {
			line += "   " + it.Note
		}
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w, "  마지막 수정일 기준(오래 안 연 것이 아니라 오래 안 바뀐 것). 무엇인지 diskman은 모른다 — 확인 후 판단하세요.")
}

// CleanListData is the JSON shape of the candidate list.
type CleanListData struct {
	Refilled int64       `json:"refilled"`
	Items    []CleanItem `json:"items"`
	// Unruled lists log and temporary candidates no rule covers. They are
	// for reference only: nothing in it can be selected or deleted.
	Unruled []cleanup.Discovered `json:"unruled"`
	// BlockedDirs lists the directories that did not open within the time
	// limit and were skipped (sorted, home as "~"). Absent when there are none.
	BlockedDirs []string `json:"blocked_dirs,omitempty"`
	// Stale says how the stale group was searched. Absent when it was not.
	Stale *StaleInfo `json:"stale,omitempty"`
}

// blockedExamples is how many blocked directories BlockedSummary names.
const blockedExamples = 3

// BlockedDirs shortens each path's home prefix to "~", keeping the order.
func BlockedDirs(paths []string, home string) []string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok && home != "" {
			p = "~/" + filepath.ToSlash(rest)
		}
		out = append(out, p)
	}
	return out
}

// BlockedSummary is the one-line warning for directories that did not open
// in time: the count and the first few. paths must not be empty.
func BlockedSummary(paths []string, home string) string {
	short := BlockedDirs(paths, home)
	if len(short) > blockedExamples {
		short = short[:blockedExamples]
	}
	return fmt.Sprintf("건너뜀: 2초 안에 열리지 않은 폴더 %d곳(macOS 개인정보 보호 폴더일 수 있음) — 예: %s",
		len(paths), strings.Join(short, ", "))
}

// CleanList builds the JSON shape of the candidate list, safe items first.
// unruled is the reference list of log and temporary candidates no rule
// covers.
func CleanList(items []cleanup.Item, refilled int64, unruled []cleanup.Discovered, blocked []string) CleanListData {
	if unruled == nil {
		unruled = []cleanup.Discovered{}
	}
	out := CleanListData{Refilled: refilled, Items: []CleanItem{}, Unruled: unruled, BlockedDirs: blocked}
	for _, it := range SortByGroup(items) {
		kind := "delete"
		if it.Status == cleanup.StatusManual {
			kind = "manual"
		}
		out.Items = append(out.Items, CleanItem{
			Kind: kind, Command: it.Command, SizeMin: it.SizeMin, SizeUnknown: it.SizeUnknown,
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
	for _, g := range []cleanup.Group{cleanup.GroupSafe, cleanup.GroupReview, cleanup.GroupManual} {
		for _, it := range items {
			if it.Rule.Group == g {
				out = append(out, it)
			}
		}
	}
	return out
}

// WriteCleanList renders cleanup candidates grouped safe-then-review,
// followed by the unruled log and temporary candidates for reference.
// refilled is the space that came back since the last cleanup; home
// shortens paths to "~".
func WriteCleanList(w io.Writer, format Format, items []cleanup.Item, refilled int64, unruled []cleanup.Discovered, blocked []string, home string) error {
	return WriteCleanListStale(w, format, items, nil, refilled, unruled, blocked, home)
}

// WriteCleanListStale is WriteCleanList with the stale group shown after the
// rule groups. Stale items are not part of the header total. A nil stale
// section leaves the group out.
func WriteCleanListStale(w io.Writer, format Format, items []cleanup.Item, stale *StaleSection, refilled int64, unruled []cleanup.Discovered, blocked []string, home string) error {
	items = SortByGroup(items)
	switch format {
	case FormatJSON:
		out := CleanList(items, refilled, unruled, BlockedDirs(blocked, home)).WithStale(stale)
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
		if it.Command != "" {
			fmt.Fprintf(w, "      ↳ %s\n", it.Command)
		}
	}
	writeStale(w, stale, home)
	WriteUnruled(w, unruled, home)
	return nil
}

// unruledShown caps how many unruled candidates the clean list prints;
// `diskman clean --discover` shows them all.
const unruledShown = 10

// UnruledSummary is the one-line count and total of the unruled
// candidates, or "" when there are none.
func UnruledSummary(unruled []cleanup.Discovered) string {
	if len(unruled) == 0 {
		return ""
	}
	var total int64
	for _, d := range unruled {
		total += d.Size
	}
	return fmt.Sprintf("규칙에 없는 로그·임시 파일 %d개 · %s (참고용, 삭제 대상 아님)", len(unruled), FormatSize(total))
}

// WriteUnruled prints the reference section of log and temporary
// candidates no rule covers, largest first. They cannot be selected or
// deleted by clean; the person checks them and deletes by hand, or adds a
// rule or an exclusion. Nothing is printed when there are none.
func WriteUnruled(w io.Writer, unruled []cleanup.Discovered, home string) {
	if len(unruled) == 0 {
		return
	}
	sorted := append([]cleanup.Discovered(nil), unruled...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Size > sorted[b].Size })

	fmt.Fprintf(w, "\n %s\n", UnruledSummary(unruled))
	for i, d := range sorted {
		if i == unruledShown {
			fmt.Fprintf(w, "  … 외 %d개 — 전체: diskman clean --discover\n", len(sorted)-unruledShown)
			break
		}
		when := ""
		if !d.MTime.IsZero() {
			when = d.MTime.Format("2006-01-02")
		}
		line := fmt.Sprintf("  %-14s %-60s %12s   %s", kindTitle(d.Kind), Printable(shortHome(d.Path, home)), FormatSize(d.Size), when)
		fmt.Fprintln(w, strings.TrimRight(line, " "))
	}
	fmt.Fprintln(w, "  직접 확인하고 지우거나, 규칙(rules.yaml)·제외(clean.exclude)를 추가하세요.")
}

func shortHome(p, home string) string {
	if rest, ok := strings.CutPrefix(p, home+string(filepath.Separator)); ok {
		return "~/" + filepath.ToSlash(rest)
	}
	return p
}

// CleanHeader is the summary line shown above the candidate list.
func CleanHeader(items []cleanup.Item, refilled int64) string {
	var total int64
	var n, manual int
	for _, it := range items {
		if it.Status == cleanup.StatusManual {
			manual++ // diskman does not delete these, so they are not in the total
			continue
		}
		n++
		if !it.Overlaps {
			total += it.Size
		}
	}
	header := fmt.Sprintf("🧹 후보 %d개 · 합계 %s", n, FormatSize(total))
	if manual > 0 {
		header += fmt.Sprintf(" · 사람 명령 %d개", manual)
	}
	if refilled > 0 {
		header += fmt.Sprintf(" · 지난 정리 이후 +%s 다시 참", FormatSize(refilled))
	}
	return header
}

// WriteManualCommands prints the commands of the manual items, which a person
// runs themselves. Nothing is printed when there are none.
func WriteManualCommands(w io.Writer, items []cleanup.Item) {
	var manual []cleanup.Item
	for _, it := range items {
		if it.Status == cleanup.StatusManual {
			manual = append(manual, it)
		}
	}
	if len(manual) == 0 {
		return
	}
	fmt.Fprintf(w, "\n %s\n", GroupTitle(cleanup.GroupManual))
	for _, it := range manual {
		fmt.Fprintf(w, "  %-28s %12s\n      ↳ %s\n", it.Rule.Name, ItemSize(it), it.Command)
	}
}

// WriteCleanResults renders what a deletion did, one line per item. What
// went to the trash is summed apart from the reclaimed space, with a hint
// that the trash must be emptied before the space comes back.
func WriteCleanResults(w io.Writer, results []cleanup.Result) {
	writeCleanResults(w, results, runtime.GOOS)
}

func writeCleanResults(w io.Writer, results []cleanup.Result, goos string) {
	var total, trashed int64
	deleted := 0
	for _, r := range results {
		name, size := r.ID, r.Freed
		if r.ID == cleanup.StaleID || r.ID == cleanup.BrowseID {
			// Every stale item shares one ID, and so does every path picked
			// in -i; the name tells them apart.
			if len(r.Paths) > 0 {
				name = Printable(filepath.Base(r.Paths[0]))
			}
			size = r.Trashed
		} else {
			deleted++
		}
		total += r.Freed
		trashed += r.Trashed
		line := fmt.Sprintf("  %-7s %-30s %10s", r.Outcome, name, FormatSize(size))
		if r.Reason != "" {
			line += "   " + r.Reason
		}
		fmt.Fprintln(w, line)
	}
	if deleted > 0 || trashed == 0 {
		fmt.Fprintf(w, "🎉 %s 회수\n", FormatSize(total))
	}
	if trashed > 0 {
		fmt.Fprintf(w, "🗑  휴지통으로 %s 옮김 — %s\n", FormatSize(trashed), TrashHint(goos))
	}
}

// TrashHint says how to get the space of trashed items back on goos
// (a runtime.GOOS value).
func TrashHint(goos string) string {
	if goos == "darwin" {
		return "Finder에서 휴지통을 비워야 공간이 생김"
	}
	return "휴지통(~/.local/share/Trash)을 비워야 공간이 생김"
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
		p := shortHome(d.Path, home)
		when := ""
		if !d.MTime.IsZero() {
			when = d.MTime.Format("2006-01-02")
		}
		fmt.Fprintf(w, "  %10s  %-10s  %s\n", FormatSize(d.Size), when, Printable(p))
	}
}
