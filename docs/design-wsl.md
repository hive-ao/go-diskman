# WSL(Linux)에서 쓰기

diskman을 Windows의 WSL2 배포판 안에서 Linux 바이너리로 쓴다 — 디스크 트리·정리(`clean`)·메모리(`mem`) 전부.
사람 결정(2026-11-08, 할일 `#2cfb6e6e`): 「윈도우 버전이 아닌 윈도우 wsl 버전이 필요한거다」, 범위는 디스크·정리(Linux 규칙과 vhdx 안내)·메모리 보기·종료(/proc).

## 비목표

- Windows 네이티브(`diskman.exe`)의 폴더 스캔·`-i`·`mem`. 이 문서를 쓴 2026-11-08에는 Windows 네이티브 전체가 비목표였고,
  **`clean`만** 2026-12-29 사람 결정으로 지원하게 됐다([design-windows.md](design-windows.md)).
- WSL 안에서 Windows 쪽(`C:`·`/mnt/c`)을 정리하는 일. `/mnt/c`는 다른 장치라 트리 스캔도 넘지 않는다(마운트 경계, `docs/design.md`).
  Windows 쪽은 Windows에서 돌린 `diskman.exe clean`이 맡는다.
- vhdx를 diskman이 줄이는 것. Windows 쪽 명령이라 사람에게 명령만 건넨다.

## 판별

- Linux 빌드에서 `/proc/sys/kernel/osrelease`에 `microsoft`(대소문자 무시)가 있으면 WSL, 그중 `WSL2`가 있으면 WSL2.
- 배포판 이름은 환경 변수 `WSL_DISTRO_NAME`(없으면 `<배포판>` 자리표시).
- 판별은 `internal/platform` 한 곳에 둔다 — `cli`만 부른다(도메인 패키지는 모른다).

## vhdx 안내

WSL2 디스크는 Windows에서 `ext4.vhdx` 파일 하나다. 안에서 지워도 `C:` 여유 공간은 자동으로 늘지 않는다(sparse 모드가 아니면).

- WSL2에서 돌 때 `clean`(목록·삭제 결과)과 기본 트리 스캔 결과에 안내 한 줄을 붙인다 — `--agent`·json은 warnings, 사람 화면은 끝 한 줄.
- 문구: `WSL 디스크(ext4.vhdx)는 지워도 C: 여유 공간이 바로 늘지 않음 — Windows에서: wsl --shutdown; wsl --manage <배포판> --set-sparse true`.
- diskman은 이 명령을 실행하지 않는다. `human_command`(정리 삭제 명령)에는 섞지 않는다.

## 정리 규칙

- 기본 규칙 파일을 OS별로 둔다 — `rules/default.yaml`(darwin, 지금 것), `rules/linux.yaml`(새로). 실행 OS의 파일만 읽는다.
- 규칙의 `os`가 비면 **실행 OS**로 본다(지금은 darwin으로 본다). 기본 규칙은 파일로 이미 갈리고, 사용자 규칙은 쓴 맥락의 OS가 기본이다.
  `os`를 적은 사용자 규칙은 지금처럼 그 OS에서만 쓴다.
- `linux.yaml` 규칙(같은 id면 사용자 설정이 그대로 덮는다). 경로는 각 도구의 Linux 기본값(XDG):

| id | 경로·방식 | macOS와 |
|---|---|---|
| go-build-cache | `~/.cache/go-build`, `go clean -cache` | 경로만 다름 |
| docker-build-cache·docker-unused-images | 제공자, `requires: docker` | 같음 |
| npm-cache·npx-cache | `~/.npm/_cacache`·`~/.npm/_npx` | 같음 |
| gradle-caches·gradle-daemon-old·gradle-daemon-logs·gradle-worker-classpath | `~/.gradle/…` | 같음 |
| uv-cache | `~/.cache/uv` | 같음 |
| pnpm-store | `~/.local/share/pnpm/store`, `pnpm store prune` | 경로만 다름 |
| homebrew-cache | `~/.cache/Homebrew`(Linuxbrew) | 경로만 다름 |
| trash | `~/.local/share/Trash` | 경로만 다름 |
| go-mod-cache | `~/go/pkg/mod`, `go clean -modcache` | 같음 |
| playwright-browsers | `~/.cache/ms-playwright`·`~/.cache/ms-playwright-mcp` | 경로만 다름 |
| puppeteer-browsers | `~/.cache/puppeteer` | 같음 |
| tmp-old | `/tmp` | 경로만 다름 |
| pip-cache (safe) | `~/.cache/pip`, `pip cache purge`, `requires: pip` | WSL용 추가 |
| yarn-cache (safe) | `~/.cache/yarn`, `yarn cache clean`, `requires: yarn` | WSL용 추가 |
| vscode-server-old (safe) | `~/.vscode-server/bin` 아래 옛 커밋, `keep_latest: 1` — 접속할 때마다 커밋별로 쌓이는 서버 | WSL용 추가 |
| vscode-server-logs (safe) | `~/.vscode-server/data/logs`, `older_than: 7d` | WSL용 추가 |
| maven-repo (review) | `~/.m2/repository`, contents — 로컬 install 산출물이 섞일 수 있어 review | WSL용 추가 |
| cargo-registry (review) | `~/.cargo/registry`, contents | WSL용 추가 |
| gradle-wrapper-old (review) | `~/.gradle/wrapper/dists`, `keep_latest: 1` — 오래 안 올린 프로젝트가 옛 버전을 쓸 수 있어 review | WSL용 추가 |

  group·action·older_than·reason·regen은 macOS 규칙 것을 그대로 옮기고, 경로가 다른 것은 reason에 Linux 경로 근거(도구의 XDG 기본값)를 적는다.
- 넣지 않는 것: chrome·edge·jetbrains(캐시·로그·옛 버전)·electron(두 규칙)·vscode-vsix·google-drive-logs·user-logs·jdtls — 이 앱들은 WSL에선 Windows 쪽에 있다.
  tmp-old는 review로 둔다 — WSL의 /tmp에는 다른 도구의 스크래치 상태 폴더도 있다. thumbnails·snap 옛 리비전·프로젝트별 node_modules/build/target은 넣지 않는다(GUI 썸네일 거의 없음, 경로를 사람이 고르는 일).
  sudo 영역은 지우지 않고 「시스템 영역」 표로 크기·명령만 보인다.
- 안전장치: 허용 루트는 `$HOME`과 `Env.TmpDir`(Linux `/tmp`) — 이미 `DefaultEnv`가 `/private/tmp`가 없으면 `/tmp`를 쓴다. 금지 경로의 `~/Library…`는 Linux에서 무의미하지만 그대로 둔다.
- stale(오래되고 큰 항목): 휴지통 이동은 freedesktop 규약, 홈과 다른 장치(`/mnt/c` 등)는 건너뜀([design-clean.md](design-clean.md) 「휴지통 이동」).
  등록 불가 경로에 Linux 것을 더한다 — `/`, `/bin`·`/boot`·`/dev`·`/etc`·`/lib*`·`/proc`·`/run`·`/sbin`·`/srv`·`/sys`·`/usr`·`/var`·`/opt`·`/snap`과
  그 아래, `/home` 자체, `$HOME` 자체, `~/.config`·`~/.local`·`~/.cache`와 그 아래, `/mnt` 자체와 `/mnt/<드라이브>` 루트. iCloud 감지는 없다.
- 쓰는 중 표시: Linux는 `lsof` 대신 `/proc/<pid>/fd`의 링크를 읽는다(내 uid 프로세스만). WSL 배포판에 `lsof`가 없는 경우가 흔하고, `/proc`는 늘 있다.
  읽기 실패는 지금 `lsof` 실패와 같게 다룬다(사용 중 쪽).

### 시스템 영역 (sudo, `action: manual`)

지우지 않는다 — 크기와 사람이 칠 명령만 목록에 낸다(형식·동작은 `design-clean.md` 「사람 명령 항목」). 크기가 0이거나 경로가 없으면 내지 않고, 권한 거부가 섞이면 「최소 N」이다.

| id | 경로 | 건넬 명령 | 근거 |
|---|---|---|---|
| journald | `/var/log/journal` | `sudo journalctl --vacuum-size=200M` | systemd 저널. WSL 실측에서 의미 있는 크기(약 1.2G)는 이것 하나였다 |
| apt-cache | `/var/cache/apt/archives` | `sudo apt-get clean` | 설치에 쓴 .deb 다운로드본, 다시 받으면 된다 |
| rotated-logs | `/var/log` 아래 `*.gz`·`*.[0-9]` | `sudo find /var/log -type f \( -name '*.gz' -o -name '*.[0-9]' \) -delete` | logrotate가 묶어 둔 옛 로그만. 현재 로그는 건드리지 않는다 |
| crash-dumps | `/var/crash` | `sudo rm -f /var/crash/*` | apport 크래시 보고서 |

## 메모리 (`mem`)

`System` 인터페이스(`memusage.go`)의 Linux 구현 `system_linux.go`. 종료(`kill.go`, SIGTERM→SIGKILL)·앱 묶기·대상 해석은 그대로 쓴다.

- 프로세스 점유(`Footprint`)는 **PSS**(`/proc/<pid>/smaps_rollup`의 `Pss:`) — 공유 메모리를 나눠 세어 합계가 중복 집계되지 않는다는 점에서
  macOS `phys_footprint`에 가장 가깝다. RSS는 공유분을 중복으로 세어 쓰지 않는다. 읽을 수 없는(남의) 프로세스는 nil — macOS와 같다.
- 프로세스 정보: `/proc/<pid>/stat`(ppid·상태 Z·시작 시각·utime+stime), `status`(Uid), `exe`·`cwd` 링크, `comm`(이름).
- 시스템 현황(`Stats`): `/proc/meminfo` — Total=MemTotal, Used=MemTotal−MemAvailable, Cached=Cached+Buffers, Free=MemFree,
  App=AnonPages, Swap=SwapTotal/SwapTotal−SwapFree. Wired·Compressed는 Linux에 같은 값이 없어 0이고 화면에서 감춘다.
- WSL이면 결과에 「WSL VM 안 메모리만 보인다(Windows 쪽 프로세스는 없음)」 안내를 붙인다 — warnings·사람 화면 한 줄.
- `/proc` 파싱은 OS 태그 없는 파일의 순수 함수로 두어 맥에서도 고정 입력(testdata)으로 테스트한다.

## 빌드

- `build.sh`가 `linux/amd64`·`linux/arm64`도 `dist/`에 만든다. 설치는 지금처럼 실행 OS·아키텍처 것.
- 맥에서 검증은 교차 빌드와 OS 태그 없는 파서 테스트까지다. 실제 WSL 확인은 사람이 한다.

## ✅ 결과

- 정리: `internal/cleanup/rules/linux.yaml`(규칙 17개), 실행 OS 규칙 파일만 로드(`load.go`), 사용 중 표시는 `/proc/<pid>/fd`(`inuse_proc.go`). 커밋 0214d69.
- 판별·안내·빌드: `internal/platform`(osrelease로 WSL·WSL2·배포판), vhdx 안내는 `internal/cli/state.go`, `build.sh`가 linux amd64·arm64. `--format json`은 stdout을 JSON으로 두려고 안내를 stderr로 낸다. 커밋 fc0a372.
- 메모리: `internal/memusage/proc.go`(태그 없는 파서)·`system_linux.go`. 이름은 cmdline argv0 우선·없으면 comm, CPU 시간은 CLK_TCK=100 고정, 압축기 0이면 그 칸을 감춘다. WSL 안내는 `wslMemNotice`. 커밋 b621c99.
- 검증: 맥 `go test ./...`, `GOOS=linux go build/vet`, 사람이 WSL2에서 clean·트리 스캔·mem 확인(2026-11-08).

### 추가 규칙(2026-11-27)

- `linux.yaml`에 위 표의 7개 규칙을 더했다. `keep_latest`(규칙 필드, `design-clean.md`)로 VS Code Server·Gradle wrapper 옛 버전을 지운다.
- 실측(WSL 실행기): `~/.vscode-server/bin`·`~/.gradle/wrapper/dists`는 항목 하나뿐이라 후보 0이 정상이고, pip·yarn·maven·cargo 경로는 없다.
