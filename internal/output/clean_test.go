// @author Seok Kyun. Choi.
// @since 2026-10-23
package output

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/cleanup"
)

// homeDir is the fake home the tests below shorten to ~. The paths under it are
// built with FromSlash so they read the same on Windows.
var homeDir = filepath.FromSlash("/h")

func cleanItems() []cleanup.Item {
	return []cleanup.Item{
		{Rule: &cleanup.Rule{ID: "go-mod-cache", Name: "Go 모듈 캐시", Group: cleanup.GroupReview},
			Paths: []string{filepath.FromSlash("/h/go/pkg/mod")}, Size: 7 << 30, Status: cleanup.StatusReady},
		{Rule: &cleanup.Rule{ID: "pnpm-store", Name: "pnpm 미사용 패키지", Group: cleanup.GroupSafe},
			Paths: []string{filepath.FromSlash("/h/Library/pnpm/store")}, Size: 2 << 30, Estimate: true, Status: cleanup.StatusReady},
	}
}

func TestWriteCleanListGroups(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanList(&buf, FormatHuman, cleanItems(), 0, nil, nil, homeDir); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	safe, review := strings.Index(out, "지워도 되는 것"), strings.Index(out, "확인이 필요한 것")
	if safe < 0 || review < 0 || safe > review {
		t.Errorf("safe group must come before review group:\n%s", out)
	}
	if !strings.Contains(out, "최대 2.0GB") {
		t.Errorf("estimate item must show \"최대\":\n%s", out)
	}
	if !strings.Contains(out, "~/go/pkg/mod") {
		t.Errorf("paths under home must be shortened with ~:\n%s", out)
	}
}

func TestWriteCleanListJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanList(&buf, FormatJSON, cleanItems(), 5, nil, nil, homeDir); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Refilled int64 `json:"refilled"`
		Items    []struct {
			ID    string `json:"id"`
			Group string `json:"group"`
			Size  int64  `json:"size"`
		} `json:"items"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Refilled != 5 || len(got.Items) != 2 || got.Items[0].ID != "pnpm-store" {
		t.Errorf("json = %+v, want refilled 5 and safe item first", got)
	}
}

func unruledItems(n int) []cleanup.Discovered {
	var out []cleanup.Discovered
	for i := range n {
		out = append(out, cleanup.Discovered{Path: filepath.FromSlash("/h/logs/f") + string(rune('a'+i)) + ".log", Size: int64(i+1) << 20, Kind: cleanup.KindLog})
	}
	return out
}

func TestWriteCleanListShowsUnruled(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanList(&buf, FormatHuman, cleanItems(), 0, unruledItems(2), nil, homeDir); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "규칙에 없는 로그·임시 파일 2개") || !strings.Contains(out, "~/logs/fb.log") {
		t.Errorf("unruled section missing:\n%s", out)
	}
	if strings.Index(out, "~/logs/fb.log") > strings.Index(out, "~/logs/fa.log") {
		t.Errorf("unruled entries must be largest first:\n%s", out)
	}
}

func TestWriteUnruledCapsAndHints(t *testing.T) {
	var buf bytes.Buffer
	WriteUnruled(&buf, unruledItems(unruledShown+3), homeDir)
	out := buf.String()
	if !strings.Contains(out, "외 3개") || !strings.Contains(out, "diskman clean --discover") {
		t.Errorf("capped list must point to --discover:\n%s", out)
	}

	buf.Reset()
	WriteUnruled(&buf, nil, homeDir)
	if buf.Len() != 0 {
		t.Errorf("no unruled candidates must print nothing, got %q", buf.String())
	}
}

func TestCleanListJSONHasUnruledArray(t *testing.T) {
	b, err := json.Marshal(CleanList(cleanItems(), 0, nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"unruled":[]`) {
		t.Errorf("unruled must be an empty array, not null: %s", b)
	}
}

func TestBlockedSummaryNamesFirstThree(t *testing.T) {
	paths := []string{filepath.FromSlash("/h/Library/Mail"), filepath.FromSlash("/h/Library/Safari"), filepath.FromSlash("/h/Library/Photos"), filepath.FromSlash("/h/Library/Zed"), "/other/x"}
	got := BlockedSummary(paths, homeDir)
	want := "건너뜀: 2초 안에 열리지 않은 폴더 5곳(macOS 개인정보 보호 폴더일 수 있음) — 예: ~/Library/Mail, ~/Library/Safari, ~/Library/Photos"
	if got != want {
		t.Errorf("summary = %q, want %q", got, want)
	}
}

func TestCleanListBlockedDirsOmittedWhenEmpty(t *testing.T) {
	empty, _ := json.Marshal(CleanList(cleanItems(), 0, nil, nil))
	if strings.Contains(string(empty), "blocked_dirs") {
		t.Errorf("blocked_dirs must be absent when nothing is blocked: %s", empty)
	}
	b, _ := json.Marshal(CleanList(cleanItems(), 0, nil, BlockedDirs([]string{filepath.FromSlash("/h/Library/Mail")}, homeDir)))
	if !strings.Contains(string(b), `"blocked_dirs":["~/Library/Mail"]`) {
		t.Errorf("blocked_dirs missing: %s", b)
	}
}

func manualItems() []cleanup.Item {
	rule := func(id string) *cleanup.Rule {
		return &cleanup.Rule{ID: id, Name: id, Group: cleanup.GroupManual, Action: cleanup.ActionManual}
	}
	return append(cleanItems(),
		cleanup.Item{Rule: rule("journald"), Paths: []string{"/var/log/journal"}, Size: 1 << 30,
			Status: cleanup.StatusManual, Command: "sudo journalctl --vacuum-size=200M", SizeMin: true},
		cleanup.Item{Rule: rule("blind"), Paths: []string{"/var/crash"},
			Status: cleanup.StatusManual, Command: "sudo rm -f /var/crash/*", SizeUnknown: true})
}

func TestWriteCleanListShowsManualCommandsAndMinimum(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanList(&buf, FormatHuman, manualItems(), 0, nil, nil, homeDir); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"최소 1.0GB", "크기 모름", "↳ sudo journalctl --vacuum-size=200M", "사람 명령 2개", "후보 2개 · 합계 9.0GB"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func TestCleanListJSONManualFields(t *testing.T) {
	data := CleanList(manualItems(), 0, nil, nil)
	got := map[string]CleanItem{}
	for _, it := range data.Items {
		got[it.ID] = it
	}
	if j := got["journald"]; j.Kind != "manual" || j.Command != "sudo journalctl --vacuum-size=200M" || !j.SizeMin || j.Status != cleanup.StatusManual {
		t.Errorf("journald = %+v", j)
	}
	if b := got["blind"]; b.Kind != "manual" || !b.SizeUnknown || b.Size != 0 {
		t.Errorf("blind = %+v", b)
	}
	if g := got["go-mod-cache"]; g.Kind != "delete" || g.Command != "" {
		t.Errorf("go-mod-cache = %+v", g)
	}
}
