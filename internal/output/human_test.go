// @author Seok Kyun. Choi.
// @since 2026-12-02
package output

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

func scanResult() Result {
	return Result{
		Trees: []*diskusage.Node{
			{
				Name: "/vol", Path: "/vol", Size: 10 << 30, IsDir: true, Shared: 1 << 30,
				PermissionDenied: 3, Hidden: 5 << 30,
				HiddenCauses: &diskusage.HiddenCauses{PermissionDenied: 3, LocalSnapshots: 2, Purgeable: 2 << 30},
				Children: []*diskusage.Node{
					{Name: "node_modules", Path: "/vol/node_modules", Size: 4 << 30, IsDir: true, Shared: 3 << 30},
					{Name: "plain", Path: "/vol/plain", Size: 6 << 30, IsDir: true},
				},
			},
			{Name: "/store", Path: "/store", Size: 4 << 30, IsDir: true, Shared: 1 << 30},
		},
		Total: 13 << 30,
	}
}

func TestWriteHumanShowsAccuracyNotes(t *testing.T) {
	var buf bytes.Buffer
	WriteHuman(&buf, scanResult())
	out := buf.String()

	for _, want := range []string{
		"/vol  10.0GB  공유 1.0GB\n",
		"권한 때문에 못 읽음 3개\n",
		"숨은 공간 5.0GB — 권한 때문에 못 읽음 3개 · 로컬 스냅샷 2개 · 비우기 가능 2.0GB\n",
		"node_modules  4.0GB (40%)  공유 3.0GB\n",
		"plain  6.0GB (60%)\n",
		"합계  13.0GB",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestWriteHumanExplainsScanLargerThanVolume(t *testing.T) {
	var buf bytes.Buffer
	WriteHuman(&buf, Result{
		Trees:  []*diskusage.Node{{Name: "/vol", Path: "/vol", Size: 9 << 30, IsDir: true, VolumeUsed: 4 << 30}},
		Total:  9 << 30,
		Unique: []int64{9 << 30},
	})
	out := buf.String()

	if !strings.Contains(out, "볼륨 사용량 4.0GB보다 스캔 합계가 큼") {
		t.Errorf("output does not explain the oversized scan:\n%s", out)
	}
	if strings.Contains(out, "숨은 공간") {
		t.Errorf("no hidden space should be reported:\n%s", out)
	}
}

func TestWriteHumanOmitsEmptyNotes(t *testing.T) {
	var buf bytes.Buffer
	WriteHuman(&buf, Result{
		Trees: []*diskusage.Node{{Name: "/a", Path: "/a", Size: 1 << 20, IsDir: true}},
		Total: 1 << 20,
	})
	out := buf.String()

	for _, unwanted := range []string{"공유", "권한", "숨은 공간", "볼륨 사용량", "합계"} {
		if strings.Contains(out, unwanted) {
			t.Errorf("output mentions %q with nothing to report:\n%s", unwanted, out)
		}
	}
}

func TestWriteJSONAccuracyFields(t *testing.T) {
	var buf bytes.Buffer
	if err := Write(&buf, FormatJSON, scanResult()); err != nil {
		t.Fatal(err)
	}

	var got struct {
		Total int64 `json:"total"`
		Trees []struct {
			Shared           int64 `json:"shared"`
			PermissionDenied int   `json:"permissionDenied"`
			Hidden           int64 `json:"hidden"`
			HiddenCauses     struct {
				PermissionDenied int   `json:"permissionDenied"`
				LocalSnapshots   int   `json:"localSnapshots"`
				Purgeable        int64 `json:"purgeable"`
			} `json:"hiddenCauses"`
			Children []map[string]any `json:"children"`
		} `json:"trees"`
	}
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	root := got.Trees[0]
	if got.Total != 13<<30 || root.Shared != 1<<30 || root.PermissionDenied != 3 || root.Hidden != 5<<30 {
		t.Errorf("total=%d shared=%d denied=%d hidden=%d", got.Total, root.Shared, root.PermissionDenied, root.Hidden)
	}
	if c := root.HiddenCauses; c.PermissionDenied != 3 || c.LocalSnapshots != 2 || c.Purgeable != 2<<30 {
		t.Errorf("hiddenCauses = %+v", c)
	}
	if _, ok := root.Children[1]["shared"]; ok {
		t.Error("a node sharing nothing must omit \"shared\"")
	}
	if _, ok := root.Children[1]["hidden"]; ok {
		t.Error("a node that is not a mount root must omit \"hidden\"")
	}
}

func TestWriteHumanVolumeLine(t *testing.T) {
	var buf bytes.Buffer
	WriteHuman(&buf, Result{Volumes: []diskusage.VolumeInfo{
		{Path: "/a", Total: 1000 << 20, Used: 500 << 20, Avail: 400 << 20, VolumeUsed: 100 << 20},
		{Path: "/b", Total: 1000 << 20, Used: 500 << 20, Avail: 400 << 20},
	}})
	out := buf.String()
	if !strings.Contains(out, "이 볼륨 100.0MB") || !strings.Contains(out, "컨테이너 전체 사용") {
		t.Errorf("own-volume line missing:\n%s", out)
	}
	if strings.Count(out, "컨테이너 전체") != 1 || !strings.Contains(out, "사용 500.0MB (50%)") {
		t.Errorf("volume without own figure should keep the plain line:\n%s", out)
	}
}

func TestWriteJSONSharedParts(t *testing.T) {
	var buf bytes.Buffer
	n := &diskusage.Node{Name: "a", Path: "/a", Size: 10, Shared: 7, SharedHardlink: 3, SharedClone: 4}
	if err := Write(&buf, FormatJSON, Result{Trees: []*diskusage.Node{n}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"shared": 7`, `"sharedHardlink": 3`, `"sharedClone": 4`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("JSON lacks %s:\n%s", want, buf.String())
		}
	}
}
