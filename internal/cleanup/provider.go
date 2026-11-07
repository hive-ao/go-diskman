// @author Seok Kyun. Choi.
// @since 2026-10-23
package cleanup

import (
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/syakuis/go-diskman/internal/diskusage"
)

// DefaultProviders returns the providers the builtin rules refer to by
// their `provider` key.
func DefaultProviders() map[string]Provider {
	probe := &dockerProbe{}
	return map[string]Provider{
		"docker-build-cache": dockerProvider{
			probe:  probe,
			dfType: "Build Cache",
			label:  "docker builder prune -f",
			args:   []string{"builder", "prune", "-f"},
		},
		"docker-unused-images": dockerProvider{
			probe:  probe,
			dfType: "Images",
			label:  "docker image prune -a -f",
			args:   []string{"image", "prune", "-a", "-f"},
		},
		"jetbrains-old-versions": jetbrainsProvider{},
	}
}

// jetbrainsProvider finds per-version JetBrains IDE directories
// (e.g. IntelliJIdea2025.3) that are not the newest version of their
// product, under Application Support, Caches and Logs.
type jetbrainsProvider struct{}

var jetbrainsVersionDir = regexp.MustCompile(`^([A-Za-z]+)(\d{4})\.(\d+)$`)

func (jetbrainsProvider) Collect(rule *Rule, env Env) ([]Item, error) {
	var items []Item
	for _, rel := range []string{
		"Library/Application Support/JetBrains",
		"Library/Caches/JetBrains",
		"Library/Logs/JetBrains",
	} {
		root := filepath.Join(env.Home, rel)
		entries, err := diskusage.ReadDirLimited(root)
		if err != nil {
			continue
		}

		type version struct {
			name       string
			year, part int
		}
		newest := map[string]version{}
		var all []version
		products := map[string]string{}
		for _, e := range entries {
			m := jetbrainsVersionDir.FindStringSubmatch(e.Name())
			if m == nil || !e.IsDir() {
				continue
			}
			year, _ := strconv.Atoi(m[2])
			part, _ := strconv.Atoi(m[3])
			v := version{e.Name(), year, part}
			all = append(all, v)
			products[v.name] = m[1]
			if n, ok := newest[m[1]]; !ok || year > n.year || year == n.year && part > n.part {
				newest[m[1]] = v
			}
		}

		for _, v := range all {
			if newest[products[v.name]].name == v.name {
				continue
			}
			p := filepath.Join(root, v.name)
			if checkPath(p, env) != nil {
				continue
			}
			items = append(items, Item{
				Rule:   rule,
				Paths:  []string{p},
				App:    products[v.name],
				Size:   measurePaths([]string{p}),
				Status: StatusReady,
				Note:   "현재 버전: " + newest[products[v.name]].name,
			})
		}
	}
	return items, nil
}

func (jetbrainsProvider) Delete(item Item, env Env) (int64, error) {
	var freed int64
	for _, p := range item.Paths {
		if err := checkPath(p, env); err != nil {
			return freed, err
		}
		before := measurePaths([]string{p})
		if _, err := removeTree(p, deviceOf(p), env); err != nil {
			return freed, err
		}
		freed += before - measurePaths([]string{p})
	}
	return freed, nil
}
