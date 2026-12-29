# AGENTS.md

diskman은 지정한 경로들의 디스크 사용량을 크기순 트리로 보여주는 Go CLI다. 단일 바이너리,
설치 불필요.

## 시작 전에 읽을 것

- `README.md` — 사용법, 빠른 시작
- `docs/design.md` — 스캔·트리 확장 알고리즘, 설계 원칙 (구조 변경 작업 전 필수)
- `docs/design-clean.md` — `diskman clean` 규칙 형식·안전장치 (`internal/cleanup` 작업 전 필수)
- `docs/design-agent.md` — `--agent` 규약·삭제 차단 (`internal/cli`, `internal/config` 작업 전 필수)
- `docs/design-mem.md` — `diskman mem` (`internal/memusage` 작업 전 필수)
- `docs/design-wsl.md` — WSL(Linux) 판별·vhdx 안내·Linux 규칙·`/proc` 메모리 (`internal/platform`, `*_linux.go`, `rules/linux.yaml` 작업 전 필수)
- `docs/design-windows.md` — Windows 네이티브 `clean`: 범위·안전장치·사용 중 판정·규칙 (`*_windows.go`, `rules/windows.yaml` 작업 전 필수)

## 저장소 성격

- 단일 Go 모듈, `cmd/` + `internal/<도메인>/` 구조. 멀티 모듈 모노레포 아님.
- 모듈 경로: `github.com/syakuis/go-diskman`
- CLI 프레임워크: `spf13/cobra`.
- macOS·WSL2(Linux)·Windows 네이티브 로컬 실행 전용. Windows 네이티브는 `diskman clean`만 지원한다 — 폴더 스캔·`-i`·`mem`·
  stale은 아직 없고 안내만 하고 끝난다(사람 결정 2026-12-29가 2026-11-08의 「Windows 네이티브는 하지 않는다」를 `clean`에 한해 뒤집었다,
  [docs/design-windows.md](docs/design-windows.md)). 서버 배포 없음.

## 패키지 구조

```
cmd/main.go          진입점
internal/diskusage/   디렉토리 크기 계산, 볼륨(df) 조회, 임계치 기반 트리 확장 (도메인)
internal/cleanup/     clean 규칙 로드·후보 수집·안전장치·삭제·기록 (도메인), rules/default.yaml(darwin)·linux.yaml·windows.yaml 기본 규칙
internal/memusage/    시스템·프로세스 메모리 조회, 앱 묶음, 프로세스 종료·기록 (도메인, macOS는 purego)
internal/output/      human(트리)/json 렌더러, clean·mem 렌더러
internal/tui/         clean 체크리스트 화면·-i 대화형 탐색 화면 (bubbletea)
internal/progress/    처리 중 stderr 한 줄 표시(스캔 스피너·삭제 진행 바)
internal/cli/         Cobra 커맨드 트리, cliutil/ 에이전트 응답 봉투·종료 코드
internal/config/      config.yaml 설정(agent 절) 로드
internal/platform/    실행 환경 판별(WSL·WSL2·배포판 이름) — cli만 부른다
```

의존 방향: `cli → diskusage, cleanup, memusage, output, tui, progress, config, platform, cliutil` / `tui → cleanup, diskusage, output` / `progress → output` / `output → diskusage, cleanup, memusage` /
`cleanup → diskusage`. 역방향 의존 금지. `cleanup`은 화면을 모른다.

## 지켜야 할 규칙

- **파일 크기는 반드시 실제 디스크 사용량(`syscall.Stat_t.Blocks * 512`)으로 계산한다.**
  `info.Size()`(논리 크기)를 쓰지 않는다 — Docker Desktop의 VM 디스크 이미지 같은 sparse
  file은 논리 크기가 실제 사용량의 10배 이상 부풀려질 수 있다. 근거는
  `docs/design.md`의 "sparse file과 디스크 사용량" 절 참고.
  **예외: Windows는 논리 크기를 쓴다**(`diskusage/scan_windows.go`) — `os.FileInfo`에 할당 크기가 없다. 희소·NTFS 압축 파일은
  실제보다 크게 보인다. 유닉스 코드(`scan_unix.go`)는 그대로다. 한계와 근거는 `docs/design-windows.md`.
- **트리 확장 로직은 각 파일을 정확히 1번만 방문해야 한다.** depth를 확장할 때마다 하위
  트리를 처음부터 다시 스캔하는 방식으로 되돌리지 않는다 — 최초 구현이 이래서 `/` 같은
  큰 트리에서 치명적으로 느렸다. 근거는 `docs/design.md`의 "핵심 알고리즘" 절 참고.
- **마운트 경계 감지를 `st_dev` 비교만으로 충분하다고 단순화하지 않는다.** macOS APFS는
  System 볼륨과 Data 볼륨이 firmlink로 연결되어 있고 **같은 device ID를 반환**한다 —
  `device()` 비교만 쓰면 `/System`을 스캔할 때 `/System/Volumes/Data`(수백 GB) 전체로
  흘러들어간다. `mounts_darwin.go`의 실제 마운트 테이블 조회(`unix.Getfsstat`)가 반드시
  함께 있어야 한다. 근거는 `docs/design.md`의 "마운트 경계" 절 참고.
- **`internal/diskusage`의 실제 파일시스템 스캔 로직은 `t.TempDir()`로 테스트한다.** 테스트에서
  파일 크기의 정확한 바이트 수를 기대값으로 쓰지 않는다 — 실제 디스크 사용량은 파일시스템
  블록 크기(예: 4096B)로 반올림되므로, `diskUsage()`로 실측한 값을 기대값으로 삼는다.
- **`clean`의 삭제 대상은 규칙 목록에만 근거한다.** 처음 보는 디렉토리를 추측으로 safe/review에 넣지
  않는다. 규칙을 추가할 때는 무엇이 만든 것인지, 지우면 재생성되는지, 사용자 데이터가 섞이는지 조사하고
  `reason`·`regen`에 적는다. 근거가 약하면 review로 넣거나 넣지 않는다.
- **삭제 안전장치를 우회하지 않는다.** 모든 삭제는 `checkPath`(허용 루트 `$HOME`·`/private/tmp`, 금지 경로,
  심볼릭 링크 거부)를 삭제 직전에 다시 통과해야 하고, 삭제 순회는 링크를 따라가지 않으며 마운트 경계를
  넘지 않는다. Docker 볼륨·Ollama 모델·앱 설정/로그인 데이터는 어떤 규칙에도 넣지 않는다.
  Windows에서는 junction·reparse point도 링크다(`isLink` — Go는 junction을 `ModeSymlink`가 아니라 `ModeIrregular`로 보고하고
  `EvalSymlinks`는 풀지 않는다). 그래서 대상 위쪽에 junction이 끼어 있어도 거부한다(`checkAncestors`).
  Windows는 사용 중 조회가 실패하면 앱이 안 붙은 항목까지 건너뛴다(`holdAllWhenLookupFails` — `FILE_SHARE_DELETE`로 연 파일은 지워지기 때문). 유닉스는 앱이 붙은 항목만 그렇게 한다.
- **OS 분기는 파일 단위로 한다.** 유닉스 코드는 `*_unix.go`(`!windows`)나 `_darwin`·`_linux`에, Windows는 `*_windows.go`에 둔다. 공유 파일에
  `runtime.GOOS` 분기를 흩뿌리지 않는다. 한 OS의 코드를 옮길 때는 글자 그대로 옮기고 다른 OS의 동작이 달라지지 않게 한다 —
  Windows 이식이 macOS·Linux를 깨면 안 된다는 사용자 요구(2026-12-29). 공유 코드를 건드리면 유닉스에서 결과가 같은지(항등 함수, `VolumeName`이 빈 문자열 등)
  먼저 따진다.
- **경로를 `filepath.Dir`로 거슬러 오르는 반복문은 `isTopPath`로 끝낸다.** `"/"`만 검사하면 Windows에서는 끝나지 않는다 — 드라이브 루트 `C:\`의 부모는
  자기 자신이다(테스트가 10분 걸려 멈춘 실제 사례).
- **`clean.exclude`·경로 비교는 구분자·대소문자를 따진다.** Windows 경로는 `\`와 `/`가 섞이고 대소문자를 가리지 않는다 — `samePath`·`hasPathPrefix`·
  `canonPath`를 거친다. 안 거치면 제외 설정이 조용히 무시되어 제외한 것이 지워진다.
- **`--agent` 모드에서는 삭제 경로가 없다.** 삭제 실행은 `gateDelete`를 통과해야 하고, 에이전트 모드·`agent.delete_requires_tty`
  위반은 삭제 코드에 닿기 전에 거부한다. 에이전트가 삭제하게 만드는 플래그·분기를 추가하지 않는다. 근거는 `docs/design-agent.md`.
- **`mem` 테스트는 테스트가 직접 띄운 `sleep` 자식만 종료 대상으로 한다.** 실제 프로세스 목록의 다른 프로세스를 종료하는 테스트를
  쓰지 않는다. `mem kill`의 종료 **대상**에 허용·보호 목록을 두지 않는다는 것이 사용자 결정이므로(PID ≤ 1·자기 자신·root 실행 거부는 입력 검증),
  앱 이름 기반 보호 목록을 추가하지 않는다.
- **`clean.exclude`는 후보 수집·크기 계산·삭제 직전 재확인·`--discover` 모두에서 지킨다.** 삭제하는 새 경로를 만들면 `Env.Exclude`를
  확인한다. 설정을 읽지 못하면 삭제하지 않는다. 근거는 `docs/design-clean.md` 「제외」.
- **`clean` 테스트는 `cleanup.Env`로 홈·tmp를 `t.TempDir()` 아래로 바꿔서 한다.** 실제 홈 경로를 테스트에서
  건드리지 않는다. 환경 변수로 홈을 바꿀 때는 `HOME`만 바꾸지 않는다 — Windows는 `USERPROFILE`(홈)·`LOCALAPPDATA`(캐시)를 읽는다(`cli`의 `setHome`).
  시각을 옛날로 만드는 테스트는 `chtimes`(Windows는 생성 시각까지 맞춤)를 쓴다 — Windows의 `older_than`은 수정·생성 시각 중 늦은 쪽이다.
- **Windows 미지원 기능의 테스트는 `skipOnWindows`로 이유를 적어 건너뛴다**(폴더 스캔·`mem`·stale·셸 스크립트 가짜 실행 파일·`chmod 000`).
  기능을 지원하게 되면 건너뜀부터 지운다. 조용히 통과하는 테스트를 만들지 않는다.

## Git

- 🔴 **이 저장소의 커밋은 작성자·커미터 `syakuis <syaku@naver.com>`로 한다.** 회사 메일(`@frefins.com`)로 커밋하지 않는다. 커밋 전에 `git config user.email`이 `syaku@naver.com`이 아니면 `git config --local user.name syakuis`·`git config --local user.email syaku@naver.com`으로 맞춘다(전역 설정은 건드리지 않는다 — 이 기계 전역은 회사 계정이다).

## 실행·검증

```bash
go build ./...
go vet ./...
go test ./...
./build.sh   # dist/ 빌드 + ~/.local/bin 설치
```

OS를 건드린 변경은 다른 OS로 교차 검증한다(테스트 파일까지 컴파일된다). 실제 테스트는 그 OS에서 돌린다 — macOS는 맥, Linux는 WSL2 같은 곳:

```bash
GOOS=darwin GOARCH=arm64 go vet ./...    # darwin/amd64, linux/amd64, linux/arm64, windows/amd64도 같게
GOOS=windows go build -o /dev/null ./cmd
```

## 팀 공유 지침

다른 AI 도구(Cursor, Copilot 등)도 이 파일을 읽는다. Claude Code 전용 설정은 `CLAUDE.md`
(`@AGENTS.md` 임포트)에 둔다.
