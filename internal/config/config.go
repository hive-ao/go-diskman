// @author Seok Kyun. Choi.
// @since 2026-10-26

// Package config loads diskman's behaviour settings from config.yaml.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopkg.in/yaml.v3"
)

// FileName is the settings file inside the diskman config directory.
const FileName = "config.yaml"

// Agent is the boundary between what an AI caller may do and what only a
// person at a terminal may do.
//
//	agent:
//	  detect_env: [DISKMAN_AGENT, CLAUDECODE]  # any of these set → agent mode
//	  delete_requires_tty: true                # delete only with a terminal on stdin
type Agent struct {
	// DetectEnv lists environment variables that switch agent mode on when
	// any of them is non-empty, even without --agent.
	DetectEnv []string `yaml:"detect_env"`
	// DeleteRequiresTTY refuses deletion unless stdin is a terminal. Set it
	// to false to let scripts delete with --yes.
	DeleteRequiresTTY bool `yaml:"delete_requires_tty"`
}

// DefaultAgent is the safest setting: both guards on. It is also what
// LoadAgent returns when the file cannot be read.
func DefaultAgent() Agent {
	return Agent{
		DetectEnv:         []string{"DISKMAN_AGENT", "CLAUDECODE"},
		DeleteRequiresTTY: true,
	}
}

// Detected reports whether any detect_env variable is set to a non-empty
// value. getenv is os.Getenv outside tests.
func (a Agent) Detected(getenv func(string) string) bool {
	for _, name := range a.DetectEnv {
		if getenv(name) != "" {
			return true
		}
	}
	return false
}

// Clean holds the settings of `diskman clean`.
//
//	clean:
//	  exclude:                       # never list, measure or delete these
//	    - ~/Library/Caches/Google    # a path (everything beneath it is excluded too)
//	    - "**/node_modules"          # ** = any number of folders
//	    - .git                       # a bare name matches any folder or file with that name
//	    - "*.keep"
//	  command_timeout: 10s           # per external command while listing (docker system df, lsof); 10s, 1m ...
type Clean struct {
	// Exclude lists glob patterns; their syntax is validated by cleanup.NewExcluder.
	Exclude []string `yaml:"exclude"`
	// CommandTimeout is a Go duration ("10s", "1m"); empty means the default.
	CommandTimeout string `yaml:"command_timeout"`
}

// Timeout parses CommandTimeout. It returns 0 for an empty value and an
// error for a malformed or non-positive one; callers fall back to the
// default, since a time limit is not a safety guard.
func (c Clean) Timeout() (time.Duration, error) {
	if c.CommandTimeout == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(c.CommandTimeout)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("clean.command_timeout %q: 10s, 1m 같은 양의 기간이어야 함", c.CommandTimeout)
	}
	return d, nil
}

// LoadClean reads the clean section of dir/config.yaml. A missing file or
// section yields no settings. Keys are validated strictly; on any error the
// returned Clean is empty, so the caller must treat the error as "exclusions
// unknown" and not delete anything.
func LoadClean(dir string) (Clean, error) {
	var c Clean
	if _, err := loadSection(dir, "clean", &c); err != nil {
		return Clean{}, err
	}
	return c, nil
}

// LoadAgent reads the agent section of dir/config.yaml. A missing file or
// section yields DefaultAgent. Keys inside the section are validated
// strictly: on any error the file is ignored entirely and DefaultAgent is
// returned together with the error, so a typo can never loosen the guards.
// Other top-level sections belong to other features and are not checked here.
func LoadAgent(dir string) (Agent, error) {
	raw := struct {
		DetectEnv         *[]string `yaml:"detect_env"`
		DeleteRequiresTTY *bool     `yaml:"delete_requires_tty"`
	}{}
	if _, err := loadSection(dir, "agent", &raw); err != nil {
		return DefaultAgent(), err
	}
	out := DefaultAgent()
	if raw.DetectEnv != nil {
		out.DetectEnv = *raw.DetectEnv
	}
	if raw.DeleteRequiresTTY != nil {
		out.DeleteRequiresTTY = *raw.DeleteRequiresTTY
	}
	return out, nil
}

// loadSection decodes the top-level key name of dir/config.yaml into into,
// rejecting unknown keys inside the section. found is false (and into is
// untouched) when the file or the section does not exist.
func loadSection(dir, name string, into any) (found bool, err error) {
	path := filepath.Join(dir, FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s을 읽을 수 없습니다: %w", path, err)
	}

	var top map[string]yaml.Node
	if err := yaml.Unmarshal(data, &top); err != nil {
		return false, fmt.Errorf("%s 형식 오류: %w", path, err)
	}
	node, ok := top[name]
	if !ok {
		return false, nil
	}
	section, err := yaml.Marshal(&node)
	if err != nil {
		return false, fmt.Errorf("%s의 %s 절 오류: %w", path, name, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(section))
	dec.KnownFields(true)
	if err := dec.Decode(into); err != nil {
		return false, fmt.Errorf("%s의 %s 절 오류: %w", path, name, err)
	}
	return true, nil
}
