# clean: 목록 단계 디렉토리 열기 시간 제한 (macOS 보호 폴더 `open()` 멈춤)

설계는 [design-clean.md](../design-clean.md) 「크기 계산」의 「목록 단계의 디렉토리 열기도 시간 제한을 둔다」가 소유한다. 이 문서는 근거·순서·완료 기준만 담는다.

## 배경

하이브 모니터(2026-11-07): 하이브 데몬이 부르는 MCP `clean_list`(= `diskman clean --agent`)가 15분 한도를 넘겨 11-07 05:23~11:22에
10번 실패했다(11-06까지 0건). 하이브 용량 화면의 정리 목록이 비고, / 여유 3.1GiB로 다른 할일이 「디스크 부족」으로 멈춰 있다.
`docker system df` 시간 제한(7ed4a6b, 설치본 `~/.local/bin/diskman` vcs.revision=7ed4a6b)으로는 막히지 않았다.

## 잰 것 (계획자, 2026-11-07)

- 설치본으로 `diskman clean --agent --dry-run` 재현 → CPU 0%, 한 스레드가 `__open`에서 멈춤.
- 심볼 있는 빌드에 SIGQUIT으로 고루틴 덤프: `cleanup.Collect` → `expand`(`collect.go:61`) → `filepath.Glob("~/Library/Application Support/*/Cache")`
  → `os.Open("~/Library/Application Support/AddressBook")`에서 멈춤. Glob은 와일드카드 뒤 고정 이름도 디렉토리를 열어 찾는다.
- 디렉토리마다 `opendir`을 2초 제한으로 연 결과 멈춘 곳: `~/Library/Application Support` 아래 9곳(AddressBook·CallHistoryDB·
  CallHistoryTransactions·DifferentialPrivacy·FaceTime·FileProvider·Knowledge·Microsoft Edge·com.apple.sharedfilelist),
  `~/Library` 바로 아래 25곳(Accounts·Biome·Cookies·Mail·Messages·Photos·Safari·Suggestions 등). AddressBook은 100초 넘게 안 열린다.
- 같은 경로의 `lstat`은 즉시 돌아온다(멈추는 것은 열기·읽기뿐).
- 규칙 펼치기를 넘겨도 `DiscoverLogsTemp`(`walkForLogsAndTemp`)가 `$HOME`을 NumCPU 고루틴으로 걸어 내려가며 같은 폴더를 연다 —
  막힌 폴더가 슬롯을 하나씩 영구히 쥐므로 34곳이면 다 막힌다.
- 11-07부터 시작된 이유(TCC 권한 상태 변화로 보임)는 확정하지 않았다 — 권한이 어떻든 끝나야 하므로 diskman이 막는다.

## 정한 것 (계획자)

1. `internal/diskusage`에 시간 제한 디렉토리 읽기를 둔다 — 고루틴에서 `os.ReadDir`, 2초 고정(설정 없음 — 정상 로컬 읽기는 ms 단위).
   넘기면 그 경로를 프로세스 전역 "막힘" 집합에 넣고 오류(`ErrBlocked` 류)를 돌려준다. 막힌 경로와 그 아래는 다음부터 열지 않고 즉시 같은 오류.
   막힌 목록을 꺼내는 함수도 둔다.
2. 같은 곳에 `filepath.WalkDir` 대신 쓸 걷기(디렉토리 읽기를 1번으로)를 둔다 — 막힌 디렉토리는 콜백에 오류로 넘기고 건너뛴다.
   파일당 1회 방문·심볼릭 링크 안 따라감·`SkipDir` 의미는 그대로.
3. clean 목록 단계의 디렉토리 열기를 전부 1·2로 바꾼다 — `cleanup/collect.go`의 `expand`(Glob 대체: 고정 이름 구간은 `Lstat`,
   와일드카드 구간만 읽기 + `filepath.Match`, 결과는 Glob처럼 정렬), `collectOlder`, `walkForLogsAndTemp`·`measureDirs`의 걷기,
   `cleanup/files.go` 걷기, `cleanup/provider.go`(JetBrains) `ReadDir`, 크기 재기의 `diskusage/measure.go` 걷기.
4. `internal/cli/clean.go`는 목록을 다 모은 뒤 막힌 경로마다 경고 한 줄 — `건너뜀: <경로> — 2초 안에 열리지 않음(macOS 개인정보 보호 폴더일 수 있음)`.
   `--agent`면 봉투의 warnings로 간다(기존 `st.warn`).
5. 하지 않는 것: 삭제 단계(`delete.go`), 기본 트리 스캔(`diskusage/tree.go`), 보호 폴더 이름 목록 하드코딩(시간 제한이 일반적으로 덮는다).

## 완료 기준

- 테스트로 "열기가 멈추는 디렉토리"가 있어도 펼치기·걷기가 끝나고 그 경로가 막힘 목록에 오른다(참고: FIFO는 `open(O_RDONLY)`에서 멈춘다 —
  재현 수단은 작업자가 정한다).
- 이 맥에서 새 빌드로 `diskman clean --agent --dry-run`이 끝나고(1분 안쪽), warnings에 AddressBook 등이 보인다.
- `./build.sh`로 `~/.local/bin/diskman`을 바꾼 뒤 같은 명령이 끝난다 — 하이브 데몬 MCP `clean_list`가 쓰는 바이너리다.
- `go build ./... && go vet ./... && go test ./...` 통과.

## 진행 상태

- [x] 구현·검증·설치 — 할일 `#dd4b3d97`, 커밋 6d978f4·b80c439(걷기 64개 동시 읽기). 설치본 `clean --agent --dry-run` 32초, ok, 막힌 폴더 482곳
- [ ] 막힌 폴더 경고를 한 줄 요약 + `blocked_dirs` 데이터로 — 아래 「후속: 경고 요약」

## 후속: 경고 요약

- 지금: `internal/cli/clean.go`가 막힌 경로마다 `st.warn` 한 줄 → 이 맥에서 warnings 482줄. MCP `clean_list`·에이전트가 그 전부를 읽는다.
- 정한 것: 설계 「크기 계산」 그대로 — 경고는 요약 한 줄(N곳 + 앞 3곳), 전체 목록은 `--agent` 봉투 data와 `--format json`에 `blocked_dirs`
  (홈은 `~`, 정렬). 사람 화면(TUI·human dry-run)은 요약 한 줄만. 막힌 곳이 0이면 경고·필드 없음(필드는 `omitempty`).
- 완료 기준: 설치본 `diskman clean --agent --dry-run`의 warnings에 막힘 관련 줄이 1줄, `data.blocked_dirs` 길이 = 막힌 곳 수; 테스트 통과.
