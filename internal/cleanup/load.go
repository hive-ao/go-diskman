// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"gopkg.in/yaml.v3"
)

// 기본 규칙은 OS별 파일이다: default.yaml은 darwin, linux.yaml은 linux, windows.yaml은 windows.
//
//go:embed rules/default.yaml
var darwinRules []byte

//go:embed rules/linux.yaml
var linuxRules []byte

//go:embed rules/windows.yaml
var windowsRules []byte

// builtinRulesFor returns the builtin catalog for goos; an OS without a
// catalog gets an empty one.
func builtinRulesFor(goos string) []byte {
	switch goos {
	case "darwin":
		return darwinRules
	case "linux":
		return linuxRules
	case "windows":
		return windowsRules
	}
	return nil
}

// LoadRules merges the builtin catalog of the running OS with the user's
// rules.yaml in
// env.ConfigDir. A user rule replaces the builtin rule with the same ID.
// A rule without `os` applies to the running OS. Disabled rules, rules for
// another OS and rules whose `requires` tool is
// not on PATH are dropped.
//
// A user file that does not parse, has an unknown key or an invalid rule
// is rejected as a whole: the builtin catalog is returned together with an
// error, and callers must not delete anything in that state — a typo could
// otherwise widen a rule or re-enable a rule the user disabled.
func LoadRules(env Env) ([]Rule, error) {
	return loadRules(builtinRulesFor(runtime.GOOS), env, func(name string) bool {
		_, err := exec.LookPath(name)
		return err == nil
	})
}

func loadRules(builtin []byte, env Env, hasTool func(string) bool) ([]Rule, error) {
	base, err := decodeRules(builtin)
	if err != nil {
		// The builtin catalog is covered by tests; reaching this is a build defect.
		panic(fmt.Sprintf("builtin rules: %v", err))
	}

	var userErr error
	var user []Rule
	userPath := filepath.Join(env.ConfigDir, "rules.yaml")
	if data, err := os.ReadFile(userPath); err == nil {
		if user, err = decodeRules(data); err != nil {
			userErr = fmt.Errorf("사용자 규칙 파일 오류: %s: %w", userPath, err)
			user = nil
		}
	} else if !os.IsNotExist(err) {
		userErr = fmt.Errorf("사용자 규칙 파일을 열 수 없음: %s: %w", userPath, err)
	}

	var order []string
	merged := map[string]Rule{}
	add := func(rules []Rule, source string) {
		for _, r := range rules {
			r.Source = source
			if _, seen := merged[r.ID]; !seen {
				order = append(order, r.ID)
			}
			merged[r.ID] = r
		}
	}
	add(base, "builtin")
	add(user, "user")

	var out []Rule
	for _, id := range order {
		r := merged[id]
		if r.Disabled {
			continue
		}
		goos := r.OS
		if goos == "" {
			goos = runtime.GOOS
		}
		if goos != runtime.GOOS {
			continue
		}
		if r.Requires != "" && !hasTool(r.Requires) {
			continue
		}
		out = append(out, r)
	}
	return out, userErr
}

// decodeRules parses a rule list strictly (unknown keys are errors) and
// validates every rule that is not just a `disabled: true` override.
func decodeRules(data []byte) ([]Rule, error) {
	var rules []Rule
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&rules); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	for i := range rules {
		if rules[i].Action == ActionManual && rules[i].Group == "" {
			rules[i].Group = GroupManual
		}
		r := rules[i]
		if err := validateRule(r); err != nil {
			return nil, fmt.Errorf("규칙 %q: %w", r.ID, err)
		}
	}
	return rules, nil
}

func validateRule(r Rule) error {
	if r.ID == "" {
		return errors.New("id가 없음")
	}
	if r.Disabled {
		return nil
	}
	if r.Action == ActionManual {
		return validateManual(r)
	}
	if r.ManualCommand != "" {
		return errors.New("manual_command는 action: manual에서만 씀")
	}
	if r.Group != GroupSafe && r.Group != GroupReview {
		return fmt.Errorf("group은 safe|review: %q", r.Group)
	}
	if r.Reason == "" {
		return errors.New("reason이 없음")
	}
	if r.Provider != "" {
		return nil
	}
	switch r.Action {
	case ActionContents, ActionRemove:
	case ActionFiles:
		if len(r.NameGlob) == 0 {
			return errors.New("action: files에는 name_glob이 필요함")
		}
		for _, g := range r.NameGlob {
			if _, err := filepath.Match(g, ""); err != nil || g == "" {
				return fmt.Errorf("name_glob %q가 올바르지 않음", g)
			}
		}
		if r.OlderThan <= 0 {
			return errors.New("action: files에는 older_than이 필요함")
		}
		if len(r.Marker) > 0 || len(r.Command) > 0 {
			return errors.New("action: files에는 marker·command를 쓸 수 없음")
		}
	case ActionCommand:
		if len(r.Command) == 0 {
			return errors.New("action: command에는 command가 필요함")
		}
	default:
		return fmt.Errorf("action은 contents|remove|command|files|manual: %q", r.Action)
	}
	if len(r.Paths) == 0 {
		return errors.New("paths가 없음")
	}
	if r.AgeDepth < 0 || (r.AgeDepth > 0 && (r.OlderThan <= 0 || r.Action == ActionFiles)) {
		return errors.New("age_depth는 older_than이 있는 규칙에서 0 이상으로만 씀(action: files 제외)")
	}
	if r.KeepLatest < 0 || (r.KeepLatest > 0 && r.Action != ActionRemove) {
		return errors.New("keep_latest는 action: remove에서 0 이상으로만 씀")
	}
	if r.Action != ActionFiles && r.Action != ActionManual && len(r.NameGlob) > 0 {
		return errors.New("name_glob은 action: files에서만 씀")
	}
	return nil
}

// validateManual checks an action: manual rule. It carries a command for the
// person and nothing that could make diskman delete or run something.
func validateManual(r Rule) error {
	if r.Group != GroupManual {
		return errors.New("action: manual에는 group을 쓰지 않음")
	}
	if r.Reason == "" {
		return errors.New("reason이 없음")
	}
	if strings.TrimSpace(r.ManualCommand) == "" {
		return errors.New("action: manual에는 manual_command가 필요함")
	}
	if len(r.Paths) == 0 {
		return errors.New("paths가 없음")
	}
	if len(r.Command) > 0 || r.Provider != "" || r.OlderThan > 0 || r.AgeDepth > 0 || r.KeepLatest > 0 || len(r.Marker) > 0 {
		return errors.New("action: manual에는 command·provider·older_than·age_depth·keep_latest·marker를 쓸 수 없음")
	}
	for _, g := range r.NameGlob {
		if _, err := filepath.Match(g, ""); err != nil || g == "" {
			return fmt.Errorf("name_glob %q가 올바르지 않음", g)
		}
	}
	return nil
}
