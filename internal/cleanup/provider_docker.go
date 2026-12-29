// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// dockerNote is shown on every Docker item: Docker Desktop keeps its data
// in a sparse VM disk image, so space reclaimed inside the VM may reach
// the drive only later.
var dockerNote = dockerNoteFor(runtime.GOOS)

// dockerNoteFor is the note for goos: the macOS wording everywhere but
// Windows, whose Docker Desktop (WSL2) disk does not shrink by itself.
func dockerNoteFor(goos string) string {
	if goos == "windows" {
		return "Docker Desktop(WSL2)의 가상 디스크는 지운 만큼 드라이브 여유가 바로 늘지 않을 수 있음"
	}
	return "Docker 회수분은 macOS 여유 공간에 늦게 반영될 수 있음"
}

// dockerProvider measures one `docker system df` row's reclaimable space
// and reclaims it with one prune command. It never touches volumes.
type dockerProvider struct {
	dfType string       // the `Type` column, e.g. "Build Cache"
	label  string       // shown as the item's location
	args   []string     // prune arguments
	probe  *dockerProbe // daemon check shared by the docker providers; nil skips it
}

func (d dockerProvider) Collect(rule *Rule, env Env) ([]Item, error) {
	it := Item{Rule: rule, Label: d.label, Note: dockerNote, Status: StatusReady}
	unavailable := func(note string) ([]Item, error) {
		it.Status, it.Note = StatusUnavailable, note
		return []Item{it}, nil
	}
	if d.probe != nil {
		if err := d.probe.check(); err != nil {
			return unavailable("Docker가 응답하지 않거나 실행 중이 아니라 확인할 수 없음 — 건너뜀")
		}
	}
	limit := timeoutOrDefault(env.CommandTimeout)
	out, err := runLimited(limit, "docker", "system", "df", "--format", "{{json .}}")
	if errors.Is(err, errCommandTimeout) {
		return unavailable(fmt.Sprintf("`docker system df`가 %s 안에 끝나지 않아 확인할 수 없음 — 건너뜀", limit))
	}
	if err != nil {
		return unavailable("Docker가 실행 중이 아니라 확인할 수 없음")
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
