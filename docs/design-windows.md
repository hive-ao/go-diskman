# Windows 네이티브 `clean`

diskman을 Windows(amd64)에서 `diskman clean`으로 쓴다 — 목록·`--dry-run`·체크리스트·`--yes --only`·`--format json`.
사람 결정(2026-12-29): 「AI가 아니라 go-diskman으로 Windows를 정리할 수 있어야 한다」, 범위는 `clean`부터. 2026-11-08의
「Windows 네이티브는 하지 않는다」([design-wsl.md](design-wsl.md))를 `clean`에 한해 뒤집었다. 계획·경위는
[20261229-windows-clean.md](tasks/20261229-windows-clean.md).

규칙 형식·안전 모델은 [design-clean.md](design-clean.md)가 소유한다. 이 문서는 **Windows에서 달라지는 것**만 적는다.
`safe`는 전부 지워도 되는 것(처음부터 선택됨), `review`는 사람이 고르는 것이라는 뜻도 그대로다.

## 범위

| | Windows |
|---|---|
| `diskman clean` (목록·`--dry-run`·체크리스트·`--yes --only`·`--format json`) | 지원 |
| 폴더 스캔 `diskman [경로]`·`-i` | 안내만 하고 끝 — `cli.scanSupported`가 막는다(플래그 검사 뒤) |
| `diskman mem` | 안내만 — `memusage.NewSystem`이 「macOS와 Linux에서만」을 돌려준다 |
| stale(오래되고 큰 항목) | 없음 — `cleanup.StaleSupported()`가 거짓이라 `config.yaml`의 stale 절을 읽지도 않고 목록에서 조용히 빠진다(설정이 틀려도 매번 경고하지 않는다). `--stale-path`로 직접 주면 `StaleRoots`가 `ErrStaleUnsupported`를 돌려 오류 |
| 휴지통 이동 | 없음 — `defaultTrasher`가 늘 거부한다(삭제도 하지 않는다) |
| 관리자 권한이 필요한 삭제 | 하지 않음 — `action: manual`로 크기와 PowerShell 명령만 보인다 |

macOS·Linux 동작은 바꾸지 않는다. 유닉스 코드는 `*_unix.go`(`!windows`)로 글자 그대로 옮겼고, 공유 코드의 변경은 유닉스에서
결과가 같은 형태(항등 함수·빈 `VolumeName`·같은 `==`)로만 했다.

## 안전장치 (Windows에서 달라지는 것)

1. **reparse point는 링크다**(`isLink`). junction·심볼릭 링크·그 밖의 reparse point(OneDrive 자리표시 등)를 따라가지도, 지우는 대상으로 삼지도 않는다.
   `Lstat` 모드 비트(`ModeSymlink`·`ModeIrregular`)와 파일 속성 `FILE_ATTRIBUTE_REPARSE_POINT`를 함께 본다. 이 PC(Go 1.26.2, Windows 11)에서
   junction은 `ModeIrregular`이고 `IsDir()`는 거짓이다 — 모드 비트가 `ModeSymlink`만 본다면 대상 검사를 통과한다.
   삭제 순회(`removeTree`)는 링크를 만나면 링크 자체만 지우고(`os.Remove`는 junction을 안 따라간다) 안으로 들어가지 않는다.
2. **대상 위쪽의 junction도 거부한다**(`checkAncestors`). 대상부터 `Home`(`Home` 밖의 `TmpDir`이면 그것)까지 모든 상위 폴더가 링크가 아니어야 한다 — `Temp` 아래 경로도 `Home`까지 올라가 `AppData\Local`의 junction을 본다.
   적힌 그대로 `Home`·`TmpDir` 아래로 보이면 그대로 걷고, 아래로 안 보일 때만 양쪽의 8.3 단축 이름을 긴 이름으로 맞춰(`longPath`) 다시 비교한다 — 같은 홈을 한 환경 변수는 `C:\Users\LONGUS~1`,
   다른 변수는 긴 이름으로 적은 PC에서 검사가 꺼지지 않게 한다(쓸 때마다 부르면 항목마다 약 1ms가 더 든다).
   이 PC에서 `EvalSymlinks(junction)`은 junction을 풀지 않고 그 경로를 그대로 돌려주며, junction을 통과하는 경로(`link\f`)는 오류라서 `realPath`가 `Clean`으로 되돌아간다 —
   경로는 `Home` 아래로 보이는데 실제 위치는 다른 드라이브일 수 있다. `os.Stat`은 junction을 따라가 폴더로 보고하므로(`Lstat`만 `ModeIrregular`) 삭제 경로에는 `Lstat`만 쓴다.
3. **경로 비교는 `/`와 `\`를 같게, 대소문자를 무시한다**(`foldPath` → `samePath`·`hasPathPrefix`·`within`). `clean.exclude`는
   `canonPath`로 같은 형태(소문자·`/`·드라이브 문자를 첫 구성요소로)로 맞춰 비교한다. 이걸 빼먹으면 제외 설정이 조용히 무시되어
   제외한 것이 지워진다 — 이번 이식에서 가장 위험했던 곳이고, 기존 `TestExcluderMatch`가 Windows에서 그대로 잡았다. `~\Documents`도 홈 표기로 읽는다.
   **절대 맞을 수 없는 패턴은 오류로 막는다**(`checkPattern`, Windows만): YAML 큰따옴표 안의 `"~\temp\new"`(탭·줄바꿈이 된다)처럼 제어 문자가 든 것, `\\?\` 접두, 드라이브 문자 없는 `\Users\x`·Git Bash식 `/c/Users/x`,
   이름 끝의 점·공백(`Keep.` — Windows는 `Keep`으로 본다), `.`·`..` 구간(걸어서 나온 경로에는 없어 어떤 경로와도 안 맞는다). 앞뒤 공백은 `NewExcluder`가 다듬은 뒤의 모양으로 판단한다(YAML `|` 블록은 끝에 줄바꿈이 붙고
   유닉스는 그것을 받아들인다). 오류면 삭제하지 않고 목록만 보인다. 경로는 작은따옴표로 쓴다. 유닉스는 이 검사가 없다(받아들이던 것을 그대로 받아들인다).
4. **허용 루트는 `Home`이고 `TmpDir`은 늘 `%LOCALAPPDATA%\Temp`다**(`env_windows.go`). `%TEMP%`는 보지 않는다 — `TEMP`가 `C:\`처럼 넓게 잡힌 PC에서
   `tmp-old`가 드라이브를 훑지 않게 한다. `%LOCALAPPDATA%`·`%SystemRoot%`는 `Env`가 들고, 규칙 경로의 `$LOCALAPPDATA`·`$TEMP`·`$SYSTEMROOT`로 쓴다.
5. **금지 경로**(`forbiddenRel`): `Home` 자체, `AppData`와 그 아래 `Local`·`LocalLow`·`Roaming`, `Documents`, `Desktop`, `Downloads`, `OneDrive`,
   `Pictures`, `Videos`, `Music`. 그 아래로 내려가는 규칙(`AppData\Local\go-build`)은 된다.
6. **소유자 확인**(`ownedByMe`): 파일 소유자 SID가 내 SID와 같은지 본다. 관리자 권한으로 만든 파일(소유자 Administrators)은 건너뛴다.
7. **삭제**: 읽기 전용 파일도 지워진다(`os.Remove`가 속성을 풀어 준다 — Go 모듈 캐시). 다른 프로세스가 연 파일(공유·잠금 위반)과 접근 거부는 오류가 아니라
   **남김**이다 — 그 폴더와 부모는 남고 나머지는 계속 지운다(`removeFailed`). 260자 넘는 경로도 지워진다.
8. **시각**(`timeOf`·`diskusage.TimeOf`): `older_than`·`Newest`와 `action: files`의 나이 판정은 수정 시각과 **생성 시각 중 늦은 쪽**이다. 압축을 풀면 수정 시각이 옛날로 남아, 방금 푼 폴더가 오래된 것으로 보이기 때문이다.
9. **경로를 거슬러 오르는 반복문은 `isTopPath`로 끝낸다.** `"/"`만 검사하면 `C:\`의 부모가 `C:\`라서 끝나지 않는다 — 이식 중 `cleanup` 테스트가 10분 멈춘 원인이었다.
10. **크기는 논리 크기다**(`scan_windows.go`). `os.FileInfo`에 할당 크기가 없다. 희소·NTFS 압축 파일은 실제보다 크게 보이고, 하드링크가 함께 쓰는 몫은 세지 않는다.
    AGENTS.md의 「실제 디스크 사용량」 규칙에 예외로 명시했다.

## 사용 중 판정

macOS는 `lsof`, Linux는 `/proc/<pid>/fd`로 열린 파일을 본다. Windows는 `OpenFiles`(`inuse_windows.go`)가 세 가지를 합친다.

1. **열린 파일·폴더**: 시스템 핸들 표(`NtQuerySystemInformation`, 클래스 64)에서 파일 객체만 골라(자기 프로세스가 연 파일의 객체 형식 번호로 구분)
   `DuplicateHandle`·`GetFinalPathNameByHandle`로 경로를 얻는다. 프로세스가 현재 폴더로 쥔 폴더도 폴더 핸들이라 함께 잡힌다.
2. **명령줄에 적힌 경로**: 실행 중인 프로세스의 명령줄(`NtQueryInformationProcess`)에서 드라이브 경로와 네트워크 경로를 뽑는다(한 인자에 `;`로 이은 클래스패스면 전부). `npx`로 띄운 MCP 서버나 Gradle 데몬은 캐시 파일을
   계속 열어 두지 않아서 1만으로는 못 잡는다. 8.3 단축 이름·상대 경로로 적힌 것은 못 잡는다(1이 일부 메운다).
3. **실행 파일**: 프로세스의 이미지 경로.

- 열 수 없는 프로세스(다른 사용자·관리자 권한으로 뜬 것)는 건너뛴다 — 그 프로세스가 연 파일은 이 방법으로 안 보인다. `FILE_SHARE_DELETE` 없이 연 파일은 삭제가 실패해 `남김`이 되지만,
  `FILE_SHARE_DELETE`로 연 파일(node·java·브라우저)은 지워질 수 있으니 「잠긴 파일은 어차피 못 지운다」에 기대지 않는다.
- **핸들 하나가 멈춰도 조회는 계속된다.** 동기 `ReadDirectoryChangesW`가 기다리는 폴더(파일 감시기)나 동기 읽기가 걸린 파이프의 핸들은 복제본의 경로를 묻는 호출이 안 돌아온다(이 PC에서 재현).
  경로 읽기는 일꾼 고루틴(`namer`)에 시키고 핸들마다 250ms만 기다린다. 못 읽은 핸들은 일꾼째 남겨 두고 새 일꾼으로 다음 핸들을 읽는다 — 이 핸들 하나의 경로만 모르게 된다.
  멈추는 건 거의 파이프·감시 폴더라 캐시 파일이 아니므로 한도는 넉넉히 64개이고, 넘으면 실패로 본다(시간은 10초 마감이 막는다).
  **복제본은 일꾼 하나만 닫는다.** 복제본을 만들면 일꾼에게 넘기고(`namer.name`이 소유), 일꾼이 경로를 읽은 뒤 프로세스 전역 목록(`naming`)에서 지우고 닫는다. 멈춘 호출은 복제본을 열린 채, 목록에 적힌 채 쥐고 있다가
  나중에 돌아오면 같은 순서로 지우고 닫는다 — 닫는 주체가 하나라 이중 닫기도, 닫힌 핸들 값이 목록에 남아 다른 핸들로 오인되는 일도 구조상 없다(목록에서 먼저 지우고 닫는다).
  diskman은 한 번 실행에서 두 번(목록 만들 때, 삭제 직전) 조회하는데, 복제본이 열려 있으면 두 번째 조회가 그것을 핸들 표에서 다시 만나 또 멈추고 하나를 더 남긴다(조회마다 1, 2, 3 …개씩 쌓여 한도를 넘기던 결함 —
  시험 `TestRepeatedLookupsDoNotPileUpBlockedHandles`). 목록에 있는 자기 프로세스의 핸들은 건너뛴다. 원본 핸들(다른 프로세스 것)은 조회마다 한 번씩 다시 시도한다(조회마다 일꾼·스레드 하나).
  같은 파일 객체를 가리키는 다른 핸들을 건너뛰는 처리(`blocked`, 상속된 파이프 대비)도 있으나, 최신 Windows는 일반 사용자에게 핸들 표의 커널 주소(`Object`)를 0으로 가려(이 PC 빌드 26300에서 전부 0)
  거기서는 효과가 없다 — 0이면 쓰지 않는다(관리자 권한으로 뜬 diskman에서는 효과가 있을 수 있으나 이 PC에서 확인하지 못했다).
- 조회 전체에 시간 제한(`Env.CommandTimeout`, 기본 10초)을 둔다(파일 핸들마다 마감을 확인한다 — 핸들 수백만 개 가운데 파일은 수천 개뿐이다). 시스템 호출은 취소할 수 없어 별도 고루틴에서 돌리고 제한에서 버린다.
- **조회가 실패하면 Windows는 경로 항목을 전부 사용 중으로 둔다**(`holdAllWhenLookupFails`). 유닉스는 앱이 붙은 항목만 그렇게 하는 기존 동작 그대로다. 명령(`go clean` 등)·제공자(Docker) 항목은
  각자의 도구가 동시 사용을 다루므로 그대로다.
- 이 PC에서 프로세스 수천 개의 경로 2천여 개를 0.7~1.7초에 읽었다. 실제 프로필 `--dry-run`에서 실행 중인 Chrome·Edge 캐시와 MCP 서버가 쓰는 `npx` 캐시가 `in-use`로 잡혔다.

## 규칙 (`rules/windows.yaml`)

같은 id는 macOS·Linux와 같은 그룹이다(`TestWindowsRulesKeepTheGroupOfTheSameIDElsewhere`) — `go-mod-cache`·`tmp-old`·`gradle-wrapper-old`는 review, `npm-cache`·`npx-cache`는 safe.
경로는 각 도구의 Windows 기본값이다.

- **safe**: `go-build-cache`·`go-build-cache-stale`, `docker-build-cache`, `npm-cache`·`npx-cache`, `gradle-caches`·`gradle-daemon-old`·`gradle-daemon-logs`·`gradle-worker-classpath`,
  `pip-cache`, `uv-cache`, `pnpm-store`, `pnpm-metadata-cache`(새), `chrome-cache`·`edge-cache`(`User Data\*`의 `Cache`·`Code Cache`·`GPUCache`만 — 쿠키·로컬 저장소는 안 건드린다).
- **review**: `go-mod-cache`, `gradle-wrapper-old`, `tmp-old`(`%LOCALAPPDATA%\Temp`, 7일), `playwright-browsers`·`puppeteer-browsers`·`maven-repo`·`cargo-registry`, `docker-unused-images`.
  `playwright-browsers`는 `ms-playwright` 안의 브라우저 빌드 폴더(`chromium-*`·`firefox-*`·`webkit-*`·`ffmpeg-*` …)만 지운다 — 같은 폴더에 Playwright MCP의 브라우저 프로필(로그인 세션)이 있을 수 있어서다.
- **manual**(지우지 않고 크기와 명령만): `windows-temp`, `windows-update-download`(둘 다 관리자 PowerShell), `wsl-swap`(`%TEMP%\<GUID>\swap.vhdx` — `.wslconfig`의 `swap`을 줄이고 `wsl --shutdown`).

## 코드 구조

| 위치 | 하는 일 |
|---|---|
| `diskusage/scan_unix.go`·`scan_windows.go` | 크기(`diskUsage`)·장치·파일 식별·시각(`timeOf`) |
| `diskusage/volume_*.go`·`hidden_*.go`·`mounts_*.go` | 볼륨 용량(`GetDiskFreeSpaceEx`)·마운트 루트 |
| `diskusage/readdir.go` `Glob` | 드라이브 문자(`C:`)를 루트로 취급(유닉스는 `VolumeName`이 빈 문자열) |
| `cleanup/guard_*.go` | 링크 판정·상위 junction 거부·경로 비교·소유자·금지 경로·잠금 처리 |
| `cleanup/exclude_*.go` | `clean.exclude`의 경로 형태 맞춤 |
| `cleanup/env_*.go`·`rule.go` | `Env`(`LocalAppData`·`SystemRoot`)·`$LOCALAPPDATA` 등 접두 확장 |
| `cleanup/inuse_windows.go` | 사용 중 판정 |
| `cleanup/timeout_*.go`·`fsdev_*.go`·`trash_windows.go` | 외부 명령 시간 제한·장치 ID(Windows는 없음)·휴지통(거부) |
| `cli/support_*.go` | 스캔·`-i` 거부, 콘솔 ANSI 처리 켜기 |
| `memusage/proc_signal_*.go`·`progress/termwidth_*.go` | `syscall.Kill`·터미널 너비 |

## 현재 한계

- 크기는 논리 크기, 하드링크 몫 없음(위 10).
- `--discover`의 「규칙에 없는 큰 캐시」 패턴은 macOS·Linux 경로(`~/Library/Caches/*`·`~/.cache/*`)라 Windows에서는 찾는 게 적다. 「규칙에 없는 로그·임시 파일」은 홈 전체를 훑어 Windows에서도 나온다.
- 캐시 폴더를 junction·심볼릭 링크로 다른 드라이브에 옮겨 둔 PC에서는 그 규칙이 「심볼릭 링크는 대상이 아님」으로 거부되고, 옮긴 곳(허용 루트 `Home` 밖)은 사용자 규칙으로도 열리지 않는다 —
  diskman은 그 캐시를 지우지 않는다(안전한 쪽으로 실패). 도구의 자체 명령(`go clean -cache` 등)이나 사람이 직접 지운다.
- `TmpDir`은 늘 `%LOCALAPPDATA%\Temp`라서 `%TEMP%`를 다른 곳으로 돌려 둔 PC는 그 폴더를 지우지 않는다(안전한 쪽으로 실패).
- 관리자 권한으로 뜬 프로세스가 연 파일은 일반 권한 diskman이 사용 중으로 보지 못한다. `FILE_SHARE_DELETE` 없이 연 파일이면 삭제가 실패해 남지만, 그렇게 연 게 아니면 지워질 수 있다.
  관리자 권한 셸에서 실행해도 diskman은 거부하지 않는다(유닉스의 root 거부와 달리 Windows는 홈이 그대로다) — 관리자 권한으로 만든 파일은 소유자가 Administrators라 `tmp-old`가 건너뛴다.
- 삭제 직전 재확인과 실제 삭제 사이에 폴더를 junction으로 바꿔치는 경쟁(TOCTOU)은 유닉스의 심볼릭 링크와 같은 부류의 한계이고, 사용 중 여부는 목록을 만들 때와 삭제 직전에 본다.
- Git Bash(mintty)는 콘솔이 아니라서 `isatty`가 거짓일 수 있다 — 그러면 체크리스트 대신 목록만 나온다.
- 릴리스 워크플로(`.github/workflows/release.yml`)와 `build.sh`는 `diskman-windows-amd64.exe`를 만든다. 릴리스 러너는 리눅스라 Windows 테스트는 돌지 않는다.

## 검증

- Windows에서 `go test ./...`. Windows 전용 테스트는 junction 따라가지 않음(`guard_windows_test.go`), 잠긴 파일·읽기 전용·긴 경로, 사용 중 판정(`inuse_windows_test.go`: 다른 프로세스의
  현재 폴더·명령줄 경로까지), `clean.exclude`, 규칙 카탈로그를 실제 폴더 구조에 대고 찾고 지우기(`windows_rules_test.go` — 이 테스트는 어느 OS에서나 돈다)를 본다.
- 다른 OS는 교차 컴파일로 테스트 파일까지 확인하고(`GOOS=darwin go vet ./...` 등) 실제 테스트는 그 OS에서 돌린다.
- 실제 삭제 흐름은 `USERPROFILE`·`LOCALAPPDATA`를 가짜 프로필로 돌려 실행 파일로 확인한다(에이전트 모드에서는 삭제가 막히므로 그 변수를 비운 셸에서).
