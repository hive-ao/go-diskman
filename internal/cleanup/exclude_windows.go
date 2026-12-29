// @author Seok Kyun. Choi.
// @since 2026-12-29

//go:build windows

package cleanup

import (
	"errors"
	"fmt"
	"strings"
)

// canonPath puts a Windows path into the form exclude patterns are matched
// in: "/" separators, lower case (Windows paths are case insensitive), and a
// drive letter as the first component behind a leading "/", so
// C:\Users\me\x becomes /c:/users/me/x and splits like a Unix path.
func canonPath(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if len(p) >= 2 && p[1] == ':' && isDriveLetter(p[0]) {
		p = "/" + p
	}
	return strings.ToLower(p)
}

// checkPattern refuses a pattern that could never match: it would exclude
// nothing and say nothing, and what it meant to keep would be deleted. raw is
// the pattern as written, canon the form it is matched in.
//
//   - a control character: inside a YAML double-quoted string "\t", "\n" and
//     the like become a tab or a newline, so "~\temp\new" is not a path;
//   - a \\?\ or \\.\ prefix: the paths the walks produce never carry one;
//   - a rooted path with no drive letter (\Users\me): candidate paths all have one;
//   - a name ending in "." or " ": Windows drops them, so "Keep." names "Keep"
//     while the pattern would not match it;
//   - a "." or ".." component: a walked path has none, so the pattern is a no-op.
//
// The pattern is judged without the whitespace around it, as NewExcluder keeps
// it: a YAML block scalar ends in a newline, which Unix drops and accepts too.
func checkPattern(raw, canon string) error {
	for _, r := range strings.TrimSpace(raw) {
		if r < 0x20 {
			return errors.New("탭·줄바꿈 같은 제어 문자가 들어 있음 — YAML 큰따옴표 안의 \\t·\\n은 제어 문자가 되니 작은따옴표로 쓰세요")
		}
	}
	if strings.HasPrefix(canon, "//?/") || strings.HasPrefix(canon, "//./") {
		return errors.New(`\\?\·\\.\ 접두가 붙은 경로는 맞지 않음 — C:\… 로 쓰세요`)
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(canon, "/"), "/")
	if strings.HasPrefix(canon, "/") && !strings.HasPrefix(canon, "//") &&
		!(len(first) == 2 && first[1] == ':' && isDriveLetter(first[0])) && !strings.ContainsAny(first, "*?[") {
		return errors.New(`드라이브 문자가 없는 경로는 맞지 않음 — C:\… 나 ~\… 로 시작하세요`)
	}
	for _, seg := range strings.Split(strings.Trim(canon, "/"), "/") {
		switch {
		case seg == "." || seg == "..":
			return fmt.Errorf("%q 구간은 어떤 경로와도 맞지 않음 — 빼세요", seg)
		case seg != "" && seg != "**" && (strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ")):
			return fmt.Errorf("%q: 이름 끝의 점·공백은 Windows가 무시하므로 맞지 않음 — 빼세요", seg)
		}
	}
	return nil
}

// tildeSlash reads "~\Documents" as "~/Documents": on Windows a person types
// the home directory with either separator.
func tildeSlash(p string) string {
	if strings.HasPrefix(p, `~\`) {
		return "~/" + p[2:]
	}
	return p
}

// patternPath puts an exclude pattern into the form canonPath gives paths, so
// "C:\Users\me\x", "C:/Users/me/x" and a "~" pattern expanded to a Windows
// home all read the same. A bare name is lower-cased too.
func patternPath(p string) string { return canonPath(p) }

// fsPrefix turns the leading glob-free components of a canonical pattern back
// into a path on disk.
func fsPrefix(segs []string) string {
	if len(segs) > 0 && len(segs[0]) == 2 && segs[0][1] == ':' {
		return strings.Join(segs, "/")
	}
	return "/" + strings.Join(segs, "/")
}

func isDriveLetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }
