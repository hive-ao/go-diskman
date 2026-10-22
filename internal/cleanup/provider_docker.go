// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// dockerNote is shown on every Docker item: Docker Desktop keeps its data
// in a sparse VM disk image, so space reclaimed inside the VM may reach
// macOS only later.
const dockerNote = "Docker 회수분은 macOS 여유 공간에 늦게 반영될 수 있음"

// dockerProvider measures one `docker system df` row's reclaimable space
// and reclaims it with one prune command. It never touches volumes.
type dockerProvider struct {
	dfType string   // the `Type` column, e.g. "Build Cache"
	label  string   // shown as the item's location
	args   []string // prune arguments
}

func (d dockerProvider) Collect(rule *Rule, _ Env) ([]Item, error) {
	it := Item{Rule: rule, Label: d.label, Note: dockerNote, Status: StatusReady}
	out, err := exec.Command("docker", "system", "df", "--format", "{{json .}}").Output()
	if err != nil {
		it.Status, it.Note = StatusUnavailable, "Docker가 실행 중이 아니라 확인할 수 없음"
		return []Item{it}, nil
	}
	size, err := parseDockerDF(out, d.dfType)
	if err != nil {
		return nil, err
	}
	it.Size = size
	return []Item{it}, nil
}

func (d dockerProvider) Delete(_ Item, _ Env) (int64, error) {
	out, err := exec.Command("docker", d.args...).CombinedOutput()
	if err != nil {
		return 0, fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return parseDockerReclaimed(out), nil
}

// parseDockerDF returns the Reclaimable bytes of the row whose Type is
// dfType in `docker system df --format '{{json .}}'` output.
func parseDockerDF(out []byte, dfType string) (int64, error) {
	for _, line := range bytes.Split(out, []byte("\n")) {
		var row struct{ Type, Reclaimable string }
		if json.Unmarshal(line, &row) != nil || row.Type != dfType {
			continue
		}
		return parseDockerSize(strings.Fields(row.Reclaimable + " ")[0])
	}
	return 0, fmt.Errorf("docker system df에 %q 항목이 없음", dfType)
}

var dockerReclaimed = regexp.MustCompile(`Total reclaimed space:\s*(\S+)`)

// parseDockerReclaimed reads "Total reclaimed space: 21.03GB" from prune output.
func parseDockerReclaimed(out []byte) int64 {
	m := dockerReclaimed.FindSubmatch(out)
	if m == nil {
		return 0
	}
	n, _ := parseDockerSize(string(m[1]))
	return n
}

// parseDockerSize parses Docker's decimal (SI) sizes such as "491.7MB".
func parseDockerSize(s string) (int64, error) {
	units := []struct {
		suffix string
		mult   float64
	}{{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"KB", 1e3}, {"B", 1}}
	for _, u := range units {
		if num, ok := strings.CutSuffix(s, u.suffix); ok {
			f, err := strconv.ParseFloat(num, 64)
			if err != nil {
				return 0, fmt.Errorf("docker 크기를 해석할 수 없음: %q", s)
			}
			return int64(f*u.mult + 0.5), nil
		}
	}
	return 0, fmt.Errorf("docker 크기를 해석할 수 없음: %q", s)
}
