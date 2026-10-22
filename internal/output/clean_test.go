// @author Seok Kyun. Choi.
// @since 2026-10-23
package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/cleanup"
)

func cleanItems() []cleanup.Item {
	return []cleanup.Item{
		{Rule: &cleanup.Rule{ID: "go-mod-cache", Name: "Go 모듈 캐시", Group: cleanup.GroupReview},
			Paths: []string{"/h/go/pkg/mod"}, Size: 7 << 30, Status: cleanup.StatusReady},
		{Rule: &cleanup.Rule{ID: "pnpm-store", Name: "pnpm 미사용 패키지", Group: cleanup.GroupSafe},
			Paths: []string{"/h/Library/pnpm/store"}, Size: 2 << 30, Estimate: true, Status: cleanup.StatusReady},
	}
}

func TestWriteCleanListGroups(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteCleanList(&buf, FormatHuman, cleanItems(), 0, "/h"); err != nil {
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
	if err := WriteCleanList(&buf, FormatJSON, cleanItems(), 5, "/h"); err != nil {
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
