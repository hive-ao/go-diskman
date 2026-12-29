# Windows에서 `diskman clean` 쓰기

- 시작: 2026-12-29 · 상태: **구현·검증 끝 — 사람이 일반 터미널에서 실제 삭제 1회와 맥에서 `go test ./...`를 확인하면 닫는다**(아래 「남은 일」). 현행 설계는 [design-windows.md](../design-windows.md).
- 사람 결정(2026-12-29): 「AI가 아니라 go-diskman으로 Windows를 정리할 수 있어야 한다」. 범위는 `clean`부터(A안).
  2026-11-08의 「Windows 네이티브는 하지 않는다」([design-wsl.md](../design-wsl.md) 비목표, `AGENTS.md`)를 **`clean`에 한해** 뒤집는다.
- 이 저장소를 다른 세션이 만지지 않음을 사람이 확인했다(2026-12-29).

## 왜 · 무엇을

같은 날 AI가 PowerShell 일회용 스크립트로 이 PC의 C:를 정리했다(여유 250.2GB → 255.2GB). 그 일을 사람이 AI 없이 `diskman clean`으로 하게 만든다. 그 스크립트가 이 작업의 시안이다(아래 「시안과 diskman 개념」).

- **한다:** Windows(amd64)에서 `diskman clean`이 돈다 — 목록, `--dry-run`, 화면에서 고르기, `--yes --only`, `--format json`. `--agent`는 지금처럼 삭제 경로가 없다.
- **하지 않는다(후속):** 트리 스캔·`-i`·`mem`(Windows에서는 「clean만 지원」 안내), 오래되고 큰 항목(stale)의 휴지통 이동, 관리자 권한이 필요한 삭제(크기와 사람 명령만 보임), Docker·WSL 가상 디스크 줄이기, arm64 빌드.
- B안(전체 이식)은 크기 계산·볼륨·메모리를 새로 짜야 해서 훨씬 크다. `clean`이 먼저 서면 그 위에 얹는다.

## 판단 기준은 그대로다

`safe`·`review`의 뜻은 [design-clean.md](../design-clean.md)를 따른다. safe는 지우면 저절로 다시 생기고 사용자 데이터가 아닌 것으로, 처음부터 전부 선택된다. review는 사람이 판단해야 해서 선택이 풀린 채 시작한다. 쓰는 중인 항목은 safe여도 선택할 수 없다.

- Windows 규칙은 **같은 id는 같은 그룹**으로 둔다. 예: `go-mod-cache`·`tmp-old`는 review, `npx-cache`는 safe.
- 규칙에 없는 것은 추측으로 safe에 넣지 않는다.
- 배경: 2026-12-29 AI 정리는 AI가 항목을 골라 이 분류와 어긋났다. review인 Go 모듈 캐시(617MB)·Temp(3MB)를 지웠고, safe인 npx 캐시는 남겼다. 규칙 파일이 기준이 되면 이런 어긋남이 없다.

## 시안과 diskman 개념

| AI 스크립트가 한 것 | diskman에서 |
|---|---|
| `%USERPROFILE%` 아래만 건드림 | 허용 루트 `Env.Home` (임시 폴더는 아래 3번) |
| 대상·상위 경로에 junction·symlink가 있으면 거부, 순회 중에도 안 따라감 | `checkPath`·`removeTree`에 reparse point 규칙(1번) |
| 쓰는 중이면 건너뜀(Gradle 데몬·go 도구·패키지 설치·브라우저 프로세스) | `OpenFiles`의 Windows 구현(「사용 중 판정」) |
| 읽기 전용 속성을 풀고 삭제, 잠긴 파일은 실패로 세고 계속 | `removeTree`가 잠김을 '남김'으로 두고 계속(7번) |
| 수정 시각·생성 시각이 둘 다 7일 이전일 때만 삭제 | `older_than` 판정에 생성 시각 포함(8번) |
| 관리자 권한이 필요한 것은 건드리지 않음 | `action: manual` — 크기와 사람 명령만 |
| 다운로드 폴더·Docker 볼륨·`Temp\claude*` 제외 | 금지 경로, `clean.exclude` |

## 설계

### 안전장치 (Windows에서 달라지는 것)

1. **reparse point를 따라가지도, 지우는 대상으로 삼지도 않는다.** junction·symlink·OneDrive 자리표시 파일이 해당한다. `Lstat` 모드 비트(Go 1.23 이후 junction은 `ModeSymlink`가 아니라 `ModeIrregular`로 보고된다고 알려져 있다 — 가정 1)와 파일 속성 `FILE_ATTRIBUTE_REPARSE_POINT`를 둘 다 본다. 대상에서 `Home`까지 상위 경로가 전부 진짜 폴더여야 한다. `EvalSymlinks`가 junction을 풀지 않으면 `real`이 `Home` 아래로 보여도 실제 위치는 다를 수 있다(가정 4).
2. 경로 비교는 대소문자를 가리지 않는다.
3. 허용 루트는 `Home`, 그리고 `TmpDir`은 `%LOCALAPPDATA%\Temp`일 때만이다. `%TEMP%`가 `C:\`처럼 넓게 잡힌 PC에서 `tmp-old`가 드라이브를 훑지 않게 한다. (내 결정)
4. 금지 경로: `Home` 자체, `AppData`와 그 아래 `Local`·`LocalLow`·`Roaming`, `Documents`, `Desktop`, `Downloads`, `OneDrive`, `Pictures`, `Videos`, `Music`.
5. `ownedByMe`는 파일 소유자 SID가 내 SID와 같은지 본다. 관리자 권한으로 만든 파일은 건너뛴다.
6. **`clean.exclude`가 Windows 경로에서 동작해야 한다.** 지금 `Excluder`는 `/` 구분자만 알아서, 그대로 두면 제외 설정이 조용히 무시되고 제외한 것이 지워질 수 있다. 이번 작업에서 가장 위험한 항목이다. 구분자·드라이브 문자·대소문자를 맞추고 테스트로 막는다.
7. 삭제: 읽기 전용 파일은 속성을 풀어 지운다. 다른 프로세스가 연 파일(`ERROR_SHARING_VIOLATION`·`ERROR_LOCK_VIOLATION`)은 오류가 아니라 '남김'으로 두고 형제 항목을 계속 지운다. 지금 코드는 첫 오류에서 그 디렉토리 순회를 멈춘다.
8. 시각: `older_than`·`Newest`는 Windows에서 수정 시각과 생성 시각 중 늦은 쪽을 쓴다. 압축을 풀면 수정 시각이 옛날로 남아, 방금 푼 폴더가 오래된 것으로 보이기 때문이다. (내 결정)
9. 크기는 Windows에서 논리 크기다(sparse·NTFS 압축은 반영하지 못한다). 하드링크 공유 몫은 이번에 다루지 않는다. (내 결정)

### 사용 중 판정

macOS는 `lsof`, Linux는 `/proc/<pid>/fd`로 열린 파일을 본다. Windows는 두 가지를 합친다.

1. 내 프로세스들이 연 파일 목록 — 시스템 핸들 표(`NtQuerySystemInformation`)에서 파일 객체만 골라 `DuplicateHandle`·`GetFinalPathNameByHandle`로 경로를 얻는다. 제한 시간(`Env.CommandTimeout`) 안에 못 끝나면 실패로 본다.
2. 실행 중인 내 프로세스의 명령줄·작업 폴더가 대상 경로 아래에 있으면 사용 중이다. `npx`로 뜬 MCP 서버나 Gradle 데몬은 파일을 계속 열어 두지 않아 1만으로는 못 잡는다.

둘 중 하나라도 조회에 실패하면 지금 규칙대로 앱이 붙은 항목은 사용 중으로 둔다(`MarkInUse`의 기존 동작). 가장 큰 기술 위험이라 4단계에서 따로 검증하고, 1이 불안정하면 2만으로 물러난다.

### 규칙 파일 `rules/windows.yaml`

id는 macOS·Linux와 같게 쓴다(사용자 `rules.yaml`·`clean.exclude`가 OS를 넘어 통한다). 경로는 각 도구의 Windows 기본값이고, 규칙 안에서 `$LOCALAPPDATA`·`$TEMP` 접두를 쓴다(`$USER_X_DIR`처럼 `Env`가 푼다).

| 그룹 | id | 경로 | 방식 |
|---|---|---|---|
| safe | `go-build-cache`, `go-build-cache-stale` | `$LOCALAPPDATA\go-build` | `go clean -cache`, 3시간 넘게 안 쓴 파일 |
| safe | `npm-cache`, `npx-cache` | `$LOCALAPPDATA\npm-cache` 아래 `_cacache`, `_npx` | contents (`_npx`는 사용 중 판정 2번이 지킨다) |
| safe | `gradle-caches`, `gradle-daemon-old`, `gradle-daemon-logs`, `gradle-worker-classpath` | `~\.gradle` 아래 | Linux 규칙과 같음 |
| safe | `pip-cache`, `uv-cache` | `$LOCALAPPDATA\pip\Cache`, `$LOCALAPPDATA\uv\cache` | `pip cache purge`, contents |
| safe | `pnpm-store` | `$LOCALAPPDATA\pnpm\store` | `pnpm store prune` |
| safe | `pnpm-metadata-cache` (새) | `$LOCALAPPDATA\pnpm-cache` | contents. 이 PC에서 254MB, pnpm `cache-dir`(레지스트리 메타·dlx), 다시 생김 |
| safe | `chrome-cache`, `edge-cache` | `$LOCALAPPDATA\Google\Chrome\User Data\*` 아래 `Cache`·`Code Cache`·`GPUCache`, Edge는 `Microsoft\Edge` | contents, `app` 있음. 쿠키·로컬 저장소·서비스 워커는 넣지 않는다 |
| safe | `docker-build-cache` | 제공자 | `requires: docker` |
| review | `go-mod-cache` | `~\go\pkg\mod` | `go clean -modcache` |
| review | `gradle-wrapper-old` | `~\.gradle\wrapper\dists` | `keep_latest: 1` |
| review | `tmp-old` | `$TEMP` | 7일 이상, 내 소유 |
| review | `playwright-browsers`, `puppeteer-browsers`, `maven-repo`, `cargo-registry`, `docker-unused-images` | 도구 기본값 | Linux 규칙과 같음 |
| manual | `windows-temp`, `windows-update-download` | `C:\Windows\Temp`, `C:\Windows\SoftwareDistribution\Download` | 관리자 PowerShell 명령 |
| manual | `wsl-swap` | `$TEMP\*\swap.vhdx` | `.wslconfig`의 `swap` 줄이기와 `wsl --shutdown` 안내. 이 PC에서 8.2GB |

## 코드 구조 — OS별 파일로 나눈다

macOS·Linux 동작은 그대로다. 옮기는 코드는 글자 그대로 옮기고 Windows 쪽만 새로 쓴다. 2026-12-29 Windows에서 `go build`를 돌려 얻은 오류는 `diskusage`의 `Stat_t`·`Statfs`와 `memusage`의 `syscall.Kill`이다. `cleanup`·`cli`는 그 의존 때문에 아직 컴파일되지 않아 오류가 더 나온다.

| 패키지 | 지금 막히는 곳 | 하는 일 |
|---|---|---|
| `diskusage` | `scan.go`(`syscall.Stat_t`) | 유닉스 부분을 `scan_unix.go`로 옮기고 `scan_windows.go` 추가(크기·장치·파일 식별) |
| | `entries.go`(`Stat_t`), `volume.go`(`unix.Statfs`), `hidden_other.go`(`unix.Statfs_t`) | OS별 함수로 분리. `volume_windows.go`는 `GetDiskFreeSpaceEx`, `hidden_windows.go` 추가 |
| | `readdir.go`의 `Glob` | 컴파일은 되지만 `C:\...`의 `C:`를 상대 경로로 읽는다. 드라이브 문자 처리 |
| | `measure.go`의 시각 | `timeOf` 훅(8번) |
| `cleanup` | `guard.go`·`delete.go`·`stale.go`·`collect.go`의 `Stat_t`, `os.Getuid` | `guard_windows.go`(1~5번), `fsdev_unix.go`·`fsdev_windows.go` |
| | `timeout.go`(`Setpgid`·`syscall.Kill`) | `timeout_unix.go`, `timeout_windows.go` |
| | `inuse_lsof.go`(`!linux`), `inuse_proc.go`(`Stat_t`) | 빌드 태그 조정, `inuse_windows.go` 추가 |
| | `trash_darwin.go`, `trash_linux.go` | `trash_windows.go`: 「Windows 휴지통 이동은 아직 지원하지 않음」 오류. 삭제는 하지 않는다 |
| | `exclude.go` | Windows 경로(6번) |
| | `load.go`, `rule.go` | `windows.yaml` 임베드, `Env.LocalAppData`, `$LOCALAPPDATA`·`$TEMP` 접두, `DefaultEnv`의 OS별 부분 |
| 그 밖 | `memusage/proc.go`(`syscall.Kill`) 등 | 컴파일러가 알려 준 만큼만. `internal/cli`, `internal/memusage`, `build.sh`, `cmd` 읽기·수정 허락 필요 |
| 테스트 | `Mkfifo`·`Geteuid`·가짜 `lsof`를 쓰는 테스트 | `!windows` 태그, Windows용 테스트 추가 |

## 확인할 가정 (구현 첫 단계에서 테스트로 고정)

1. 이 PC의 Go 1.26.2에서 junction을 `Lstat`하면 어떤 모드가 나오는가(`ModeIrregular`인지, `IsDir`이 참인지). 참이면 지금 `removeTree`가 junction 안으로 들어가 **가리키는 폴더의 내용을 지운다** — 속성 검사로 막는다.
2. `os.Remove`가 읽기 전용 파일을 지우는가. 아니면 속성을 풀고 다시 시도한다.
3. 260자를 넘는 경로를 지울 수 있는가(`node_modules`, Gradle 캐시).
4. `EvalSymlinks`가 junction을 푸는가. 안 푼다고 가정하고 상위 경로를 직접 검사한다.
5. 핸들 표 방식이 이 PC에서 제한 시간 안에 끝나는가.

## 단계

- [x] 1. 빌드: OS별 파일 분리로 `GOOS=windows`·`darwin`·`linux` 모두 `go build`·`go vet`가 통과한다(동작 변화 없음)
- [x] 2. 안전장치·삭제·제외 설정·`Glob`·시각(설계 1~9번) + Windows 테스트: junction 안 따라감, 읽기 전용·잠긴 파일, 긴 경로, 제외 설정, 대소문자
- [x] 3. `windows.yaml`(26개)·`Env`·접두 확장 + 기본 규칙 테스트
- [x] 4. 사용 중 판정(열린 파일 + 프로세스 명령줄 + 실행 파일)
- [x] 5. cli 연결(미지원 명령 안내·stale 무음·콘솔 ANSI), `build.sh`에 windows amd64, README·`AGENTS.md`·`design-windows.md`·`design-wsl.md`·`design-clean.md`·변경 로그
- [ ] 6. 이 PC에서 확인: 실제 프로필 `diskman clean --dry-run`(12초, 후보 16개)과 가짜 프로필에서 실제 `--yes --only` 삭제는 끝냈다. **사람이 일반 터미널에서 실제 삭제 1회와 `Get-PSDrive`로 여유 공간 변화**를 보는 것은 남았다 — 에이전트 모드에서는 삭제가 막혀 있어 AI는 할 수 없다

macOS·WSL의 `go test ./...`는 이 세션이 돌릴 수 없다. 사람이 맥·WSL에서 돌려 확인한다(교차 빌드 `go vet`는 여기서 한다).

## 문서

`AGENTS.md`·`docs/design-wsl.md`·`docs/design-clean.md`·`README.md`를 고쳤고 `docs/design-windows.md`를 새로 썼다. 코드가 바뀌어 `CHANGELOG.md`·`changelog/20261229.md`도 썼다.

## 결정 (사람 승인 2026-12-29)

- 설정·상태 위치는 Windows에서도 `~\.config\diskman`(권장안). 읽기·수정 허락은 `internal/cli`·`internal/memusage`·`internal/progress`·`internal/output`·`cmd`·`build.sh`까지 넓혔다.

## 계획과 달라진 것

- `TmpDir`: 「`%LOCALAPPDATA%\Temp`일 때만」이 아니라 **늘 `%LOCALAPPDATA%\Temp`로 고정**했다 — `%TEMP%`를 아예 보지 않으니 더 단순하고 안전하다.
- stale: 「등록 거부」를 `cleanup.ErrStaleUnsupported`로 나눠, 기본 설정에서는 조용히 빠지고 `--stale-path`로 직접 주면 오류가 난다(전에는 매 실행 경고가 뜰 뻔했다).
- 폴더 스캔 거부는 플래그 검사 **뒤**에 한다(잘못된 플래그는 어느 OS에서나 그 오류로 알린다).
- 사용 중 판정에 실행 파일 경로를 더했다(유닉스의 `lsof`가 실행 중인 바이너리도 보이는 것과 맞춤).
- 계획에 없던 것: Docker 항목의 「macOS 여유 공간」 문구를 OS별로 나눔, 수동 명령 구역 제목의 「sudo」를 Windows에서 「관리자 권한 영역」으로, 콘솔 ANSI 켜기, `~\Documents` 같은 역슬래시 홈 표기,
  `cleanup` 반복문 4곳의 무한 루프(`isTopPath`), 테스트의 홈 격리(`setHome`).
- AGENTS.md 「크기는 `Blocks*512`」의 **예외를 명시**했다(Windows는 논리 크기).
- 독립 검토에서 나온 것을 고쳤다(자세한 내용은 `changelog/20261229.md`): 멈추는 핸들이 조회 전체를 막던 것(→ 핸들별 시간 제한), 조회 실패 시 Windows는 경로 항목 전부 건너뜀,
  8.3 철자가 다르면 junction 검사가 꺼지던 것, 유닉스에서 `$TEMP` 등이 풀리던 것, 맞을 수 없는 `clean.exclude` 패턴 거부, Playwright 규칙을 브라우저 빌드로 좁힘.
  고치다 내 시험이 찾은 것: diskman은 한 실행에서 사용 중 조회를 두 번(목록·삭제 직전) 하는데, 멈춘 핸들의 복제본을 열어 둔 채로 두면 두 번째 조회가 그것을 또 만나 멈춰 조회마다 1, 2, 3 …개씩 쌓였다
  → 프로세스 전역 `naming` 목록으로 건너뛰고, 복제본은 일꾼 하나만 지우고 닫는다(멈췄던 호출이 돌아오면 그때). 같은 파일 객체를 건너뛰는 처리는 최신 Windows가 일반 사용자에게 핸들 표의 커널 주소를 0으로 가려(이 PC 전부 0) 거기서는 효과가 없다.
- 2차 검토에서 나온 작은 것도 고쳤다: 앞뒤 공백이 든 제외 패턴을 Windows만 거부하던 것, `.`·`..` 구간 거부, 복제본 닫는 주체를 하나로, `longPath`를 철자가 다를 때만, Windows에서 stale 설정을 읽지 않음.
- 사용 중 판정(위 「사용 중 판정」)은 이 문서를 쓴 뒤 바뀌었다 — 현행은 [design-windows.md](../design-windows.md).

## 남은 일

- 사람: 일반 터미널(Windows Terminal·PowerShell)에서 `diskman clean`으로 실제 삭제 1회 — 체크리스트 키 입력과 `Get-PSDrive` 여유 공간 변화 확인(6단계).
- 사람: 맥에서 `go test ./...`(이 변경은 Windows에서 만들었고 darwin은 교차 `vet`·빌드만 통과했다). Linux는 WSL2에서 전체 테스트가 통과했다.
- 사람 결정: 릴리스 워크플로(`.github/workflows/release.yml`)에 Windows 바이너리를 넣을지 — 공개 산출물이 바뀌는 일이라 손대지 않았다.
- 후속: 폴더 스캔·`-i`·`mem`·stale(휴지통 이동은 `SHFileOperation`/`IFileOperation`)의 Windows 지원, 할당 크기·하드링크 몫, Windows용 `--discover` 패턴, arm64·Windows 10 실행 확인(arm64·386은 컴파일만 통과).
