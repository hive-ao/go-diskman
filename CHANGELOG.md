# Changelog

## 2026-12-30
- release: 릴리스에 Windows 바이너리 `diskman-windows-amd64.exe`를 더한다(v0.1.4부터).

## 2026-12-29
- clean: Windows 네이티브에서 `diskman clean`을 쓴다(폴더 스캔·`-i`·`mem`·stale은 안내만). 같은 id는 macOS·Linux와 같은 그룹인 `rules/windows.yaml`, junction·reparse point 거부, 열린 파일·명령줄 경로로 사용 중 판정, `clean.exclude` Windows 경로 대응. macOS·Linux 동작은 그대로(유닉스 코드는 `*_unix.go`로 이동). 자세한 내용은 `changelog/20261229.md`.

## 2026-12-04
- scan: `diskman -i`가 스캔 결과를 저장해 다음 `-i`를 스캔 없이 열고 「N분 전 스캔」을 보인다. `r` 지금 폴더·`R` 전체 다시 스캔, `-i --rescan`. 자세한 내용은 `changelog/20261204.md`.
- scan: 대화형 탐색 `diskman -i` — 폴더를 드나들며 보고 담은 것을 휴지통으로만 옮긴다(기록 id `browse`, outcome `trashed`). 자세한 내용은 `changelog/20261204.md`.

## 2026-12-03
- clean: 체크리스트에 stale 그룹(오래되고 큰 항목)을 올리고 고른 것은 휴지통으로만 옮긴다(macOS NSFileManager·Linux freedesktop, outcome `trashed`). 자세한 내용은 `changelog/20261203.md`.
- clean: 오래되고 큰 항목(stale) 후보를 `--dry-run`·`--format json`·`--agent` 목록에 보인다(보기 전용 — 삭제 경로 없음). `config.yaml` `stale:` 절, `--stale-path`·`--stale-days`·`--stale-min`·`--no-stale`. 자세한 내용은 `changelog/20261203.md`.

## 2026-12-02
- scan: APFS 복제(clone) 공유 블록을 묶음마다 1회만 세어 합계·숨은 공간에 반영, `공유 X`에 합침(JSON `sharedHardlink`·`sharedClone`). macOS 순회는 getattrlistbulk. 자세한 내용은 `changelog/20261202.md`.
- volumes: 📊 줄에 APFS 볼륨 자체 사용량(`이 볼륨`)을 컨테이너 전체와 함께 보이고 볼륨(마운트)별로 따로 나눈다(JSON `volumes[].volumeUsed`). 자세한 내용은 `changelog/20261202.md`.
- - scan: 하드링크 `공유 X`·inode 1회 `합계`, `권한 때문에 못 읽음 N개`, 마운트 루트 `숨은 공간 X`+원인을 보인다(JSON `shared`·`total`·`permissionDenied`·`volumeUsed`·`hidden`·`hiddenCauses`). 자세한 내용은 `changelog/20261202.md`.

## 2026-11-27

- clean: 규칙 `action: manual`(+`manual_command`)로 sudo 시스템 영역을 지우지 않고 크기와 사람이 칠 명령만 보인다. Linux 기본 규칙 `journald`·`apt-cache`·`rotated-logs`·`crash-dumps` 추가. 선택·`--yes` 삭제 불가(`skipped`), `--agent` JSON에 `kind`·`command` 추가. 자세한 내용은 `changelog/20261127.md`.

## 2026-11-24

- clean: 크기를 잰 뒤 경로 목록이 줄어드는 두 곳(사용 중 사본 제외 `dropBusyEntries`·`dropBusyFiles`, 겹침 제거 `dedupe`)이 남은 경로 전체를 시간 제한·`clone_shared` 없이 다시 걸어, 맥에서 `chrome-code-sign-clone`의 사용 중 사본이 하나라도 있으면 사본 3000여 개를 8분 넘게 걷던 퇴행을 고친다. 다시 재는 일은 `measure`와 같은 방식(`clone_shared` 존중·30초 상한·부분 결과)으로 하고, 못 쟀으면 이전 크기를 경로 비율로 추정해 `note`에 밝힌다. `DISKMAN_CLEAN_TRACE=1`이면 `phase dedupe`·`lsof`·`inuse` 시간도 찍는다.
- clean: 크기 계산(`measure`)이 항목을 번갈아 가며(라운드 로빈) 재서 사본 수천 개를 가진 `chrome-code-sign-clone` 하나가 크기 계산 상한을 다 먹어 다른 규칙 10개가 `건너뜀`이던 퇴행을 고친다. 규칙 필드 `clone_shared`를 추가하고 이 규칙에 준다 — APFS 복제 사본은 블록을 공유해 합산(4.9TB)이 실제 회수량과 무관하므로 사본 1개 크기만 표시하고 `note`에 밝힌다(삭제 대상은 여전히 전체 사본).
- clean: 크기 계산(`measure`)을 항목이 아니라 경로 단위 작업으로 나눠 병렬로 돌린다. 사본 수천 개를 한 항목으로 묶는 `chrome-code-sign-clone`이 크기 계산 상한(전체 5분의 40%)에 걸리면 항목 전체가 버려져 맥에서 후보가 0건이던 문제를 고친다. 상한이 먼저 오면 잰 경로까지의 부분 크기로 항목을 남기고 `note`·경고에 `N/M개만 잼`을 적는다(하나도 못 쟀을 때만 전처럼 건너뜀). `DISKMAN_CLEAN_TRACE=1`이면 `[trace] phase measure <시간> timedOut=…` 줄도 찍는다.
- clean: 규칙 필드 `age_depth`를 추가하고 `chrome-code-sign-clone`에 2를 준다. `older_than` 판정(최근 mtime·소켓)이 항목 하위 전체를 두 번 걸어 맥에서 이 규칙이 매번 규칙별 상한 3분에 걸려 건너뛰어지던 문제를 고친다. `age_depth`가 있으면 항목에서 그 깊이까지만 보고(`diskusage.ActiveShallow`), 깊은 하위 변경은 보지 않는다. 1일 미만·열린 사본 제외는 그대로다.
- clean: `--only <id>`가 고른 규칙만 후보를 재고(Collect) 그 후보에만 lsof·사용 중 표시를 돈다. 전에는 전체 규칙을 다 잰 뒤 거르느라 `--only gradle-daemon-logs` 하나에도 5분 넘게 CPU를 썼다. 없는 id는 전과 같은 오류(`후보에 없는 규칙 ID`)이며 잴 일을 시작하기 전에 낸다. `--discover`와 `--only` 없는 실행은 그대로다.

## 2026-11-23

- clean: 후보 찾기(`Collect`)에 전체 시간 상한(기본 5분, 규칙 평가 60%·크기 계산 40%)을 두고, 규칙을 병렬로 평가한다. 넘으면 끝난 규칙의 결과만 돌려주고 건너뛴 규칙을 `건너뜀:` 경고로 알린다. `DISKMAN_CLEAN_TRACE=1`이면 규칙별 소요 시간을 stderr에 찍는다. `clean --agent`가 하이브 상한(15분)을 넘겨 멈추던 문제의 재발 방지.

## 2026-11-12

- clean: macOS Chrome이 사용자 임시 영역(`X` 폴더)에 남기는 코드 서명 사본(`com.google.Chrome.code_sign_clone`)을 지우는 기본 규칙 `chrome-code-sign-clone`(safe)을 추가했다. 1일 이상 쓰이지 않았고 열려 있지 않은 사본만 대상이다. 안전장치는 `X` 폴더 아래(폴더 자체는 제외)만 추가로 허용한다.

## 2026-11-08

- clean: Linux(WSL) 기본 규칙 `rules/linux.yaml`을 추가하고 기본 규칙 파일을 OS별로 나눴다. 규칙의 `os`가 비면 실행 OS로 본다. Linux의 사용 중 표시는 `lsof` 대신 `/proc/<pid>/fd`를 읽는다.

- WSL2 판별(`internal/platform`)과 vhdx 공간 회수 안내: WSL2에서 `clean`(목록·삭제 결과)과 기본 트리 스캔 끝에 「지워도 C: 여유 공간이 바로 늘지 않음」 한 줄을 붙인다(`--agent`·봉투는 warnings, `--format json`은 stderr). 맥·일반 Linux는 출력 그대로. `build.sh`가 linux amd64·arm64도 `dist/`에 만든다.
- mem: Linux(`/proc`, PSS) 지원. 사람 화면은 압축기가 0이면 감추고, WSL이면 「VM 안 메모리만」 안내 한 줄.

## 2026-11-07

- clean: 로그·임시 파일 찾기($HOME 걷기)에 전체 시간 상한(3분)을 둔다. 넘기면 더 내려가지 않고 「일부만 찾음」 경고를 낸다. 목록 단계가 최악에도 수 분 안에 끝나게 한다.
- clean: 목록 단계의 디렉토리 열기(규칙 경로 펼치기·로그·임시 파일 찾기·크기 재기·JetBrains)에 시간 제한(2초 고정)을 둔다. macOS 개인정보 보호 폴더의 `open()`이 멈춰 `clean --agent`·MCP `clean_list`가 끝나지 않던 문제. 못 연 경로는 경고 한 줄씩(`건너뜀: <경로> — 2초 안에 열리지 않음…`)으로 알리고 나머지는 그대로 낸다.
- clean: 막힌 폴더 경고를 한 줄 요약(N곳 + 앞 3곳)으로 줄이고 전체 목록은 JSON `blocked_dirs`로 낸다.

## 2026-11-06

- clean: 목록 단계의 외부 명령(`docker system df`, `lsof`)에 시간 제한(기본 10초, `clean.command_timeout`)을 두고, 응답 없는 Docker는 그 항목만 「확인 불가」로 낸다. `docker version` 데몬 검사(2초)는 실행당 한 번.
- clean: `--yes --only <id…> --format json`을 허용하고 삭제 결과·삭제 전 거부를 에이전트 봉투로 출력. 결과에 error가 있으면 종료 코드 3(`--yes` human 포함), 없는 규칙 ID는 usage(2).

## 2026-11-05

- 허용 목록 우회 막음: `HIVE_CLI_ALLOW_FILE`로 파일을 바꿔 `mem kill` 가드를 우회할 수 있었다. 환경변수를 없애고 경로를 계정 정보(passwd)의 홈 아래로 고정했다. 테스트는 `allow.SetPathForTest`(테스트 바이너리 밖에서는 panic).
- `--agent`의 `mem kill`을 기본으로 막고, 공용 허용 목록(`~/.config/hive-cli/allow.yaml`의 `diskman: [mem kill]`)으로만 연다. 막히면 `not_allowed`(4). 터미널에서 직접 쓰는 것은 그대로.

## 2026-11-03

- clean: 기본 목록에 「규칙에 없는 로그·임시 파일」 참고 절(JSON `unruled`) 추가, 규칙 `gradle-worker-classpath`·`google-drive-logs-old` 추가.
- 처리 중 진행 표시 추가: 스캔 스피너(파일 수·크기·경과 시간·현재 경로), `clean` 후보 찾기 스피너와 삭제 진행 바. stderr 터미널에서만, `--agent`에서는 끔.

## 2026-10-26

- clean: 로그·임시 파일 찾기(`action: files` 규칙, 확장된 `--discover`)와 `clean.exclude` 제외 설정(폴더·파일 glob) 추가.
- `diskman mem` 추가: 앱 단위 메모리 점유 조회(`phys_footprint`)와 프로세스 종료(`mem kill`), 종료 기록.
- `mem`에 작업 디렉토리·CPU 활동량(`--sample`) 추가, AI용 Skill(`skills/diskman/SKILL.md`) 추가.
- AI 에이전트 모드 `--agent` 추가: JSON 봉투·종료 코드 고정, 에이전트 모드에서 `clean` 삭제 거부, TTY 없는 삭제 거부 설정.

## 2026-10-23

- `diskman clean` 추가: 규칙 목록으로 지워도 되는 캐시·앱 데이터를 "지워도 되는 것 / 확인이 필요한 것"으로
  나눠 보여 주고, 터미널 체크리스트에서 고른 것만 영구 삭제. 기본 규칙 24개, 사용자 규칙 파일, 삭제 기록.

## 2026-10-22

- 스캔 중 사라진 항목 때문에 디렉토리 전체가 0B로 표시되던 버그 수정 (`/private` 44GB가 0B로
  나오던 문제).

## 2026-09-07

- 디스크 사용량 크기순 트리 분석 CLI 최초 구현.
- 트리 확장 알고리즘을 depth마다 재순회하던 방식에서 단일 순회 방식으로 재작성 (`/` 스캔 시
  2분+ → 수십 초로 단축).
- macOS APFS firmlink(System/Data 볼륨 공유 device ID) 때문에 발생하던 마운트 경계 오탐 수정.
