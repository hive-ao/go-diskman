# go-diskman

디스크 사용량이 몰려 있는 곳을 크기순 트리로 보여주는 CLI. `du`를 여러 번 실행하며 손으로
큰 디렉토리를 찾아 내려가는 작업을 한 번의 실행으로 대체한다.

## 핵심 기능

- 지정한 경로(들)를 스캔해 부모 대비 일정 비율 이상을 차지하는 하위 디렉토리만 재귀적으로
  펼쳐 보여준다 — 전체 파일 목록이 아니라 "용량이 어디 있는지"에 집중한다.
- `df`와 동일한 방식으로 볼륨 전체 용량(총/사용/가용)을 함께 보여준다.
- sparse file(Docker Desktop VM 이미지 등)도 실제 디스크 사용량 기준으로 정확히 계산한다.
- 하드링크는 폴더마다 그대로 세고, 이 폴더 밖과 함께 쓰는 몫을 `공유 X`로 함께 보인다(`크기 − 공유` ≈ 지우면 비는 양).
  여러 경로를 주면 같은 파일을 한 번만 센 `합계` 줄이 붙는다. macOS APFS 복제(`cp -c`·Finder 복제·앱 캐시·pnpm)도 같은 방식이다 —
  `공유`는 하드링크+복제 합이고, 합계는 복제 묶음의 공유 블록을 한 번만 센다([docs/design.md](docs/design.md) 「APFS 복제」).
- 권한 때문에 못 읽은 항목 수를 경로마다 보이고, 마운트 루트를 스캔하면 볼륨 사용량과 스캔 합계의 차이를 `숨은 공간`으로
  원인(권한 거부·로컬 스냅샷·비우기 가능 공간)과 함께 보인다([docs/design.md](docs/design.md) 「권한 거부와 숨은 공간」).
  macOS 📊 줄은 APFS 볼륨 자체 사용량(「이 볼륨」)과 컨테이너 전체 사용량을 함께 보인다(JSON `volumes[].volumeUsed`).
- `--format json`으로 다른 프로그램이 소비할 수 있는 출력도 지원한다(노드 `shared`·`sharedHardlink`·`sharedClone`, 경로 `permissionDenied`·`volumeUsed`·`hidden`·`hiddenCauses`, 결과 `total`).
- `diskman clean`: 지워도 되는 캐시·앱 데이터를 "지워도 되는 것 / 확인이 필요한 것"으로 나눠 보여 주고,
  체크리스트에서 고른 것만 지운다.
- macOS와 WSL2(Linux)에서 돈다 — WSL에서는 Linux 기본 규칙·`/proc` 메모리를 쓰고, WSL2면 vhdx 공간 회수 안내를 붙인다([docs/design-wsl.md](docs/design-wsl.md)).
  Windows(amd64)에서는 `diskman clean`만 쓸 수 있다([docs/design-windows.md](docs/design-windows.md), 아래 「Windows」).

## 기술 스택

Go, `spf13/cobra`, `golang.org/x/sys`(unix·windows), `gopkg.in/yaml.v3`, `charmbracelet/bubbletea`

## 설치 (릴리스 바이너리)

[Releases](https://github.com/hive-ao/go-diskman/releases)에 `diskman-<os>-<arch>`(darwin·linux × arm64·amd64), `diskman-windows-amd64.exe`, `checksums.txt`가 있다.
태그(`vX.Y.Z`)를 push하면 `.github/workflows/release.yml`이 빌드해 올리고, 버전 번호(태그)는 사람이 정한다. 이미 있는 태그를
다시 빌드하려면 Actions의 `release`를 `tag` 입력과 함께 수동 실행한다. 라이선스는 MIT([LICENSE](LICENSE)).
Windows 바이너리는 v0.1.4부터 있다(쓸 수 있는 명령은 아래 「Windows」).

```bash
curl -fsSL -o diskman https://github.com/hive-ao/go-diskman/releases/latest/download/diskman-darwin-arm64
chmod +x diskman && mv diskman ~/.local/bin/
```

## 빠른 시작

```bash
./build.sh                          # dist/ 빌드 + ~/.local/bin/diskman 설치
diskman                              # 현재 디렉토리 분석
diskman ~/Library ~/workspace        # 여러 경로 동시 분석
diskman --depth 2 --top 5 ~/Library  # 얕게, 레벨당 5개만
diskman --format json .              # JSON 출력
diskman -i ~ /Volumes/Develop/workspace   # 대화형 탐색 — 폴더를 드나들며 보고, 담은 것을 휴지통으로
```

`-i`(대화형 탐색) 키: `↑↓`/`j k` 이동 · `enter`/`→`/`l` 들어가기 · `←`/`backspace`/`h` 위로 · `space` 담기·빼기 · `c` 모아 둔 것 ·
`t` 휴지통으로(확인 `y`) · `r` 지금 폴더 다시 스캔 · `R` 전체 다시 스캔 · `q` 끝. 모든 폴더와 폴더마다 큰 파일 `--top`개(`0`이면 전부)를 보여 주며 `--depth`·`--threshold`는 쓰지 않는다.
경로를 여럿 주면 「스캔한 경로」 목록에서 시작한다. 옮기는 것은 늘 **휴지통**이고(영구 삭제 없음), `~/Documents`처럼 금지된 폴더
자체나 제외 설정에 걸리는 것은 담을 수 없다. 터미널에서만 실행하며 `--agent`·`--format json`과는 함께 쓸 수 없다.
스캔 결과는 저장본(macOS `~/Library/Caches/diskman`, Linux `~/.cache/diskman`)으로 남아, 같은 경로 묶음·`--top`으로 다시 열면 스캔 없이
바로 보인다(화면 맨 위 `전체 N분 전 스캔`). 새로 스캔하려면 화면에서 `R`, 또는 `diskman -i --rescan <경로>`. 정적 출력·`--format json`·`--agent`는
저장본을 쓰지 않고 늘 새로 스캔한다.
상세는 [docs/design.md](docs/design.md) 「대화형 탐색」·[docs/design-clean.md](docs/design-clean.md) 「대화형 탐색에서 휴지통으로」.

`~/.local/bin`이 `PATH`에 없으면 셸 설정(`~/.zshrc` 등)에 추가한다.

스캔하는 동안 터미널에는 진행 상태(`⠋ 스캔 중 128,402개 · 41.2GB · 12s · <경로>`)가 한 줄로 보이고, `clean` 삭제 중에는
진행 바가 보인다. stderr에만 그리므로 파이프·`--format json`·`--agent` 출력에는 섞이지 않는다.

## 옵션

| 플래그 | 기본값 | 설명 |
|---|---|---|
| `-d, --depth` | 4 | 최대 탐색 깊이 |
| `-t, --threshold` | 0.05 | 부모 대비 이 비율(0~1) 이상인 항목만 펼침 |
| `-n, --top` | 10 | 레벨당 최대 표시 개수 (0 = 무제한) |
| `-c, --concurrency` | 0 (자동) | 병렬 스캔 워커 수 |
| `-f, --format` | human | 출력 형식: `human` \| `json` |
| `--no-volume` | false | 볼륨(df) 요약 생략 |
| `-i, --interactive` | false | 대화형 탐색(위 참고) |
| `--rescan` | false | `-i`에서 저장본을 건너뛰고 새로 스캔(`-i` 없이 주면 usage 오류) |

## 디스크 청소 (`diskman clean`)

```bash
diskman clean                  # 후보 → 체크리스트(↑↓ 이동 · space 선택 · a 그룹 전체 · enter 삭제 · q 취소)
diskman clean --dry-run        # 목록만, 삭제 없음
diskman clean --discover       # 규칙에 없는 큰 캐시·로그·임시 파일 후보 (읽기 전용)
diskman clean --rules          # 적용 중인 규칙과 출처(builtin/user)
diskman clean --yes --only go-build-cache,npm-cache   # 비대화형 삭제
diskman clean --yes --only go-build-cache --format json   # 삭제 결과를 JSON 봉투로 (스크립트·하이브 데몬용)
```

| 플래그 | 설명 |
|---|---|
| `--dry-run` | 목록만 출력 |
| `-f, --format` | 출력 형식 `human` \| `json`. `--yes`와 함께면 삭제 결과를 JSON 봉투(`{ok,data:{time,results,total}}`)로 출력하고, 실패 항목이 있으면 종료 코드 3 |
| `--only <ids>` | 대상 규칙 ID |
| `--yes` | 확인 없이 삭제. `--only` 필수 |
| `--rules` | 병합된 규칙 목록 |
| `--discover` | 규칙에 없는 큰 캐시·로그·임시 파일 후보 전체 |

- 삭제는 휴지통이 아니라 **영구 삭제**다. 지우기 전에 한 번 더 확인한다. 예외는 아래 「오래되고 큰 항목」뿐이다.
- 오래되고 큰 항목(stale): `config.yaml`의 `stale.paths`(기본 `~/Downloads`·`~/Desktop`·`~/Documents`) 아래에서 하위 전체가
  `older_than`(기본 180일)보다 오래되고 `min_size`(기본 500MB) 이상인 것을 체크리스트 세 번째 그룹에 보여 준다. 규칙이 아니라
  사용자 원본이므로 모두 해제 상태로 시작하고(`a` 안 됨) 하나씩 고르며, **휴지통으로 옮긴다**(macOS는 Finder 「되돌려 놓기」 가능,
  WSL은 `~/.local/share/Trash`). 휴지통을 비워야 공간이 생긴다. `--yes`·`--only`로는 옮길 수 없다. 이번 실행만 바꾸려면
  `--stale-path <경로>`(반복)·`--stale-days <일>`·`--stale-min <크기>`, 끄려면 `--no-stale`. 볼륨 루트·홈 상위는 등록할 수 없고,
  iCloud 동기화 폴더면 그룹 머리에 경고가 뜬다. 상세는 [docs/design-clean.md](docs/design-clean.md) 「오래되고 큰 항목」.
- 실행 중인 프로세스가 파일을 열고 있는 항목은 선택할 수 없다.
- 규칙 추가: 이 맥에서만 쓸 규칙은 `~/.config/diskman/rules.yaml`, 검증된 규칙은
  `internal/cleanup/rules/default.yaml`(빌드 시 포함). 형식은 [docs/design-clean.md](docs/design-clean.md).
- 삭제 기록: `~/.local/state/diskman/clean-history.jsonl`.
- 로그·임시 파일: `action: files` 규칙이 이름 패턴과 나이로 고른 **개별 파일**만 지운다(`gradle-daemon-logs`, `gradle-worker-classpath`,
  `jetbrains-logs-old`, `google-drive-logs-old`). 기본 목록 아래에 「규칙에 없는 로그·임시 파일」을 참고용으로 상위 10개까지 보여 준다
  (체크리스트에서는 한 줄 요약, 종료 뒤 목록). 선택·삭제 대상이 아니다. `--discover`는 규칙에 없는 로그(`*.log`, `hs_err_pid*`, `*.hprof`…)·임시 파일(`*.tmp`, `*.swp`, `*.bak`…)·`tmp`/`log` 폴더를 종류별로
  보여 준다. 찾아서 보여 주기만 하며 지우는 것은 규칙으로 만든 것뿐이다.
- 제외: `~/.config/diskman/config.yaml`의 `clean.exclude`에 폴더·파일 glob을 적으면 후보·크기·삭제·discover 어디에도 나오지 않는다.

  ```yaml
  clean:
    exclude:
      - ~/Library/Caches/Google   # 경로 (그 아래 전부)
      - "**/node_modules"         # ** = 폴더 0개 이상, 맨 앞이면 어느 위치든
      - .git                      # 이름만 쓰면 어디에 있든
      - "*.keep"
    command_timeout: 10s        # 목록 단계의 외부 명령(docker system df, lsof) 시간 제한. 기본 10s
  ```

  설정을 읽지 못하면(오타 등) 삭제하지 않고 목록만 보여 준다. 문법은 [docs/design-clean.md](docs/design-clean.md) 「제외」.
  Docker가 응답하지 않으면 그 항목만 「확인 불가」로 남기고 나머지는 그대로 보여 준다. `command_timeout` 형식이 틀리면 경고하고 기본값을 쓴다.

### Windows

Windows(amd64)에서는 `diskman clean`만 쓸 수 있다. 폴더 스캔(`diskman [경로]`)·`-i`·`mem`·오래되고 큰 항목(stale)은 아직 없어서
안내만 하고 끝난다.

```powershell
go build -o diskman.exe ./cmd         # Git Bash라면 ./build.sh → dist/diskman-windows-amd64.exe
.\diskman.exe clean --dry-run         # 목록만
.\diskman.exe clean                   # 체크리스트에서 골라 삭제 (Windows Terminal·PowerShell·cmd)
.\diskman.exe clean --yes --only npm-cache,go-build-cache
```

- 규칙은 `internal/cleanup/rules/windows.yaml`이고, 같은 id는 macOS·Linux와 같은 그룹이다(`go-mod-cache`·`tmp-old`는 review).
  규칙 경로의 `$LOCALAPPDATA`·`$TEMP`는 `%LOCALAPPDATA%`·`%LOCALAPPDATA%\Temp`를 뜻한다.
- 설정·사용자 규칙·기록은 유닉스와 같은 이름이다 — `~\.config\diskman\config.yaml`·`rules.yaml`, `~\.local\state\diskman\clean-history.jsonl`.
- 쓰는 중인 항목은 선택·삭제하지 않는다. 다른 프로세스가 연 파일·폴더, 실행 중인 프로세스의 명령줄에 적힌 경로(npx로 띄운 서버·Gradle 데몬),
  실행 파일이 그 기준이다. 관리자 권한으로 뜬 프로세스는 볼 수 없다.
- junction·심볼릭 링크는 따라가지도, 지우는 대상으로 삼지도 않는다(링크 자체만 지운다). 관리자 권한이 필요한 곳(`C:\Windows\Temp`,
  Windows Update 다운로드)과 WSL 스왑 파일은 지우지 않고 크기와 사람이 칠 PowerShell 명령만 보인다.
- 크기는 논리 크기다(희소·압축 파일은 실제보다 크게 보임). 하드링크가 함께 쓰는 몫은 세지 않는다.
- Git Bash(mintty)는 콘솔이 아니라서 터미널로 인식되지 않을 수 있다 — 그러면 체크리스트 대신 목록만 나온다. Windows Terminal이나 PowerShell에서 실행한다.

## 메모리 (`diskman mem`)

```bash
diskman mem                          # 시스템 메모리 + 앱별 점유(큰 순)
diskman mem --top 20 --pids          # 앱 수, 앱 안의 PID와 작업 디렉토리까지
diskman mem --sample 5               # 5초간 CPU 사용량 — 유휴(메모리만 잡고 있는) 프로세스 추정
diskman mem kill --app "Google Chrome" --dry-run   # 종료 대상만 확인
diskman mem kill 41993 8130          # PID 종료 (확인 후)
```

- 점유는 Activity Monitor의 "메모리" 열과 같은 계열(`phys_footprint`)이라 공유 메모리를 중복 집계하지 않는다. `ps`의 RSS와 다르다.
- 점유가 "쓰는 중"인지는 OS가 알려 주지 않는다. `--sample`의 CPU 증가량이 0에 가까우면 유휴로 표시하는 것은 추정이다.
- 앱은 `.app` 번들 이름으로, 번들이 없으면 `argv[0]` 이름으로 묶는다.
- `mem kill`: `--agent`(AI 호출)에서는 `~/.config/hive-cli/allow.yaml`의 `diskman:` 목록에 `mem kill`이 있어야 실행된다(되돌릴 수 없는 작업이라 기본으로 막힘). 터미널에서 직접 쓰는 것은 그대로다. SIGTERM 후 5초 안에 끝나지 않으면 SIGKILL. `--app`은 앱 이름 완전 일치(대소문자 무시). 같은 사용자의 프로세스만
  종료할 수 있고 root(sudo)로는 실행을 거부한다. 종료는 `~/.local/state/diskman/mem-history.jsonl`에 남는다.
- macOS·WSL2(Linux). Linux는 점유를 PSS(`/proc/<pid>/smaps_rollup`)로 재고 VM 안 프로세스만 보인다. 설계는 [docs/design-mem.md](docs/design-mem.md), [docs/design-wsl.md](docs/design-wsl.md).

## AI 에이전트 모드 (`--agent`)

AI가 셸에서 호출할 수 있게 출력과 권한을 고정한다. 모든 명령에서 `--agent`를 붙이면 JSON 봉투 하나만 stdout에 나온다.

```bash
diskman --agent ~/Library          # {"ok":true,"data":{...}}
diskman --agent clean              # 후보 목록 + 사람이 실행할 human_command
diskman --agent clean --yes --only trash   # 거부(종료 코드 4) + human_command
```

| 종료 코드 | 의미 |
|---|---|
| 0 / 1 / 2 / 3 / 4 | 성공 / 실패 / 인자 오류 / 일부 성공 / 에이전트 모드에서 거부 |

- 에이전트 모드에서는 **삭제하지 않는다.** 삭제는 `human_command`를 Claude Code 밖의 일반 터미널에서 사람이 실행한다.
- `--agent`가 없어도 환경 변수 `DISKMAN_AGENT`·`CLAUDECODE`가 설정돼 있으면 에이전트 모드다. 삭제는 stdin이 터미널일 때만 한다.
- 설정: `~/.config/diskman/config.yaml`의 `agent.detect_env`·`agent.delete_requires_tty`. 설계는 [docs/design-agent.md](docs/design-agent.md).

### Skill 설치

AI(Claude Code)가 쓰는 방법은 [skills/diskman/SKILL.md](skills/diskman/SKILL.md)에 있다. `./build.sh`가 바이너리를 설치한 뒤
`~/.claude/skills/diskman`을 이 저장소의 `skills/diskman`으로 심볼릭 링크한다(원본은 저장소, 복사하지 않는다).
이미 같은 링크면 건너뛰고, 다른 것이 있으면 덮어쓰지 않고 경고만 한다. `~/.claude`가 없으면 하지 않는다. 수동으로 하려면:

```bash
ln -s "$(pwd)/skills/diskman" ~/.claude/skills/diskman
```

## 문서

- [docs/design.md](docs/design.md) — 트리 확장 알고리즘, sparse file 처리, 아키텍처
- [docs/design-clean.md](docs/design-clean.md) — `clean`의 규칙 형식, 안전장치, 기본 규칙 목록
- [docs/design-agent.md](docs/design-agent.md) — `--agent` 규약, 삭제 차단, 종료 기록
- [docs/design-mem.md](docs/design-mem.md) — `mem` 조회·종료 설계
- [docs/design-windows.md](docs/design-windows.md) — Windows 네이티브 `clean`: 범위, 안전장치, 사용 중 판정, 규칙
