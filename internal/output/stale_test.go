// @author Seok Kyun. Choi.
// @since 2026-12-03
package output

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syakuis/go-diskman/internal/cleanup"
)

func staleSection() *StaleSection {
	newest := time.Date(2025, 3, 18, 9, 0, 0, 0, time.UTC)
	return &StaleSection{
		OlderThan: 180 * 24 * time.Hour,
		MinSize:   500 << 20,
		ICloud:    cleanup.ICloudSynced,
		Items: []cleanup.Item{{
			Rule:  &cleanup.Rule{ID: cleanup.StaleID, Name: "ubuntu.iso", Group: cleanup.GroupStale, Action: cleanup.ActionTrash, Reason: "오래됨"},
			Paths: []string{filepath.FromSlash("/h/Downloads/ubuntu.iso")}, Size: 4 << 30, Newest: newest, Status: cleanup.StatusInUse, Note: "실행 중인 프로세스가 사용 중",
		}},
	}
}

func TestRenderResultTrashedSeparate(t *testing.T) {
	results := []cleanup.Result{
		{ID: "go-build-cache", Outcome: "ok", Freed: 3 << 20},
		{ID: cleanup.StaleID, Paths: []string{filepath.FromSlash("/h/Downloads/ubuntu.iso")}, Outcome: cleanup.OutcomeTrashed, Trashed: 4 << 30},
		{ID: cleanup.StaleID, Paths: []string{filepath.FromSlash("/h/Downloads/busy.img")}, Outcome: "skipped", Reason: "실행 중인 프로세스가 사용 중"},
	}
	for goos, hint := range map[string]string{
		"darwin": "Finder에서 휴지통을 비워야 공간이 생김",
		"linux":  "휴지통(~/.local/share/Trash)을 비워야 공간이 생김",
	} {
		var buf bytes.Buffer
		writeCleanResults(&buf, results, goos)
		out := buf.String()
		for _, want := range []string{
			"🎉 3.0MB 회수\n",
			"휴지통으로 4.0GB 옮김 — " + hint,
			"trashed ubuntu.iso", "skipped busy.img",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: output lacks %q:\n%s", goos, want, out)
			}
		}
	}

	// Only trashed items: nothing is reported as reclaimed.
	var buf bytes.Buffer
	writeCleanResults(&buf, results[1:2], "darwin")
	if out := buf.String(); strings.Contains(out, "회수") || !strings.Contains(out, "휴지통으로 4.0GB 옮김") {
		t.Errorf("trash-only output:\n%s", out)
	}
	// No trashed items: no trash line.
	buf.Reset()
	writeCleanResults(&buf, results[:1], "darwin")
	if out := buf.String(); strings.Contains(out, "휴지통") || !strings.Contains(out, "🎉 3.0MB 회수") {
		t.Errorf("delete-only output:\n%s", out)
	}

	raw, err := json.Marshal(results[1])
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"outcome":"trashed"`, `"trashed":4294967296`, `"freed":0`, `"id":"stale"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("result JSON %s lacks %s", raw, want)
		}
	}
}

func TestWriteCleanListStaleHuman(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanListStale(&buf, FormatHuman, cleanItems(), staleSection(), 0, nil, nil, homeDir); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		"후보 2개", "오래되고 큰 항목 — 규칙 없음, 직접 판단 (180일 이상 · 500.0MB 이상)", "⚠ " + cleanup.ICloudSynced,
		"ubuntu.iso", "~/Downloads/ubuntu.iso", "2025-03-18", "실행 중인 프로세스가 사용 중",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "오래되고 큰 항목") < strings.Index(out, "확인이 필요한 것") {
		t.Errorf("stale group must come after the rule groups:\n%s", out)
	}

	// Without items the group is not printed; without a section nothing changes.
	empty := staleSection()
	empty.Items = nil
	for _, s := range []*StaleSection{empty, nil} {
		buf.Reset()
		if err := WriteCleanListStale(&buf, FormatHuman, cleanItems(), s, 0, nil, nil, homeDir); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(buf.String(), "오래되고 큰 항목") {
			t.Errorf("stale group printed without items:\n%s", buf.String())
		}
	}
}

func TestWriteCleanListStaleJSON(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanListStale(&buf, FormatJSON, cleanItems(), staleSection(), 0, nil, nil, homeDir); err != nil {
		t.Fatal(err)
	}
	var data CleanListData
	if err := json.Unmarshal(buf.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(data.Items))
	}
	it := data.Items[2]
	if it.ID != "stale" || it.Group != cleanup.GroupStale || it.Kind != "trash" || it.Newest != "2025-03-18T09:00:00Z" ||
		it.Status != cleanup.StatusInUse || !it.NeedsManualReview || it.Size != 4<<30 {
		t.Errorf("stale item = %+v", it)
	}
	if data.Items[0].Newest != "" {
		t.Errorf("rule item carries newest: %+v", data.Items[0])
	}
	if data.Stale == nil || data.Stale.OlderThanDays != 180 || data.Stale.MinSize != 500<<20 || data.Stale.ICloudWarning != cleanup.ICloudSynced {
		t.Errorf("stale summary = %+v", data.Stale)
	}

	b, _ := json.Marshal(CleanList(cleanItems(), 0, nil, nil))
	if strings.Contains(string(b), `"stale"`) || strings.Contains(string(b), `"newest"`) {
		t.Errorf("list without a stale section mentions it: %s", b)
	}
}
