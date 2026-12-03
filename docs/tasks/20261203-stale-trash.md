# clean stale 그룹 + 휴지통 이동 구현 계획

원문: 백로그 `#2ecc5425`(주제 `#f1cf9a68` D축, 사람 결정 12-02 16:44~16:47·12-03 08:35). 설계는 [design-clean.md](../design-clean.md)
「오래되고 큰 항목 (stale)」·「휴지통 이동」, Linux는 [design-wsl.md](../design-wsl.md) 「정리 규칙」, 에이전트 차단은 [design-agent.md](../design-agent.md).
이 문서는 Task·완료 기준·소유 파일만 담는다. 테스트 시나리오는 작업자가 정한다(아래 테스트 이름은 최소한의 이름표).

**Goal:** 등록 경로에서 오래되고 큰 항목을 세 번째 그룹으로 보여 주고, 고른 것은 휴지통으로 옮긴다(영구 삭제 경로 없음).

## Global Constraints

- 🔴 **stale 영구 삭제 경로를 한 번도 만들지 않는다** — 중간 커밋 포함. 할일 ①은 stale을 **보여 주기만**(dry-run·json·TUI 없음) 하고
  삭제 경로는 ②가 휴지통으로만 만든다. 휴지통 실패 시 영구 삭제 대체 없음.
- 순회는 등록 경로마다 1회(`AGENTS.md`), 크기는 `Blocks*512`, 링크 안 따라감, 마운트 경계 안 넘음 — 기존 `diskusage.Measure`/경계 판정 재사용.
- `clean.exclude`·safe/review 매칭 경로는 stale 순회·크기·후보·삭제 직전 재확인에서 모두 뺀다.
- 의존 방향 그대로(`cli → cleanup, config, tui, output` / `cleanup → diskusage`). `cleanup`은 화면을 모른다.
- macOS purego(cgo 없음) — `internal/diskusage/hidden_darwin.go`·`internal/memusage/system_darwin.go`의 objc 호출 방식을 따른다.
- 테스트: `cleanup.Env`로 홈·tmp를 `t.TempDir()` 아래로. 실제 홈·실제 휴지통 금지. Linux 휴지통은 `XDG_DATA_HOME`을 임시 폴더로.
  macOS 휴지통 API는 인터페이스(예: `Trasher`)로 갈아끼워 검증하고 실호출은 맥 수동 실측 1회.
- `--agent` 모드: 휴지통 이동도 `gateDelete`를 통과해야 한다(삭제 코드 앞에서 거부).

## 할일 ① — 설정·후보 수집·재판정·플래그 (보여 주기만)

### Task 1: `config.yaml` `stale:` 절
- `internal/config`에 `Stale`(enabled·paths·older_than·min_size·exclude)과 `LoadStale(dir)`. 모르는 키·잘못된 기간/크기 → 오류(그룹만 잠금).
  기본값은 설계 「설정」. `paths`는 통째 교체, `~` 확장.
- 테스트: `TestLoadStaleDefaults`, `TestLoadStaleRejectsUnknownKey`, `TestLoadStaleBadDuration`.

### Task 2: 등록 불가 경로·겹침 정리 (`internal/cleanup`)
- 실제 경로(EvalSymlinks) 기준으로 설계의 macOS 목록 + `design-wsl.md`의 Linux 목록(`runtime.GOOS`로 고름). 상하위 겹치면 상위만.
  `/Volumes/<볼륨>` 루트·`/mnt/<드라이브>` 루트 판정은 마운트 테이블/`st_dev`로.
- 테스트: `TestStalePathForbidden`(`/`·`$HOME`·`~/Library/x`·볼륨 루트 거부, 볼륨 안 폴더 허용), `TestStalePathsDedupeNested`.

### Task 3: 후보 수집
- 설계 「찾는 방식」 1~6. 등록 경로마다 1회 순회로 크기·newest를 모으고 위에서 아래로 고른다. safe/review 매칭 경로·`clean.exclude`·stale `exclude` 제외.
  항목 `Group: "stale"`, `ID: "stale"`, `Newest`. 권한 없는 등록 경로는 경고 한 줄 후 건너뜀.
- iCloud 경고: **감지 방법은 작업자가 조사해 정한다**(후보: 경로가 `~/Library/Mobile Documents` 아래인지, `~/Desktop`·`~/Documents`의
  iCloud 「데스크탑 및 문서」 동기화 여부를 알려 주는 표지). 판정할 수 없으면 **경고를 띄우는 쪽**으로 실패. 고른 방법·근거를 done 메모와
  `design-clean.md` 반영용으로 적는다. Linux는 없음.
- 사용 중 판정: 기존 inuse(macOS lsof·Linux /proc). 판정 불가면 stale은 모두 사용 중.
- 테스트: `TestCollectStaleStopsAtOldItem`, `TestCollectStaleSkipsRuleMatchedPath`(예: `go/pkg/mod`), `TestCollectStaleRespectsExclude`,
  `TestCollectStaleInUseWhenProbeFails`.

### Task 4: 플래그·출력
- `--stale-path`(반복)·`--stale-days`·`--stale-min`·`--no-stale`. 등록 불가 경로를 플래그로 주면 스캔 전 오류 종료.
- `--dry-run`·`--format json`에 stale 항목(`group`·`id` `"stale"`·`newest` RFC3339). 대화형 TUI에는 ①에서 **넣지 않는다**(삭제 경로가 없으므로).
- `--yes --only stale` 등은 거부(stale은 비대화형으로 지울 수 없음).
- 테스트: `TestCleanStaleFlagsOverride`, `TestCleanStaleForbiddenFlagFails`, `TestCleanDryRunJSONHasStale`.

## 할일 ② — 휴지통 이동·TUI 세 번째 그룹·결과·기록

### Task 5: 휴지통 이동 (`internal/cleanup`)
- `trash_darwin.go`: purego로 `NSFileManager defaultManager` → `trashItemAtURL:resultingItemURL:error:`. NSError 문구를 이유로.
- `trash_linux.go`: freedesktop — `files/` rename + `info/<이름>.trashinfo`(Path URL 인코딩·DeletionDate `YYYY-MM-DDThh:mm:ss`), 이름 겹침 번호,
  홈과 `st_dev`가 다르면 「휴지통으로 옮길 수 없음(다른 장치)」.
- 삭제 실행에서 stale 항목만 이 경로로: 직전에 허용 루트(등록 경로 아래만)·재판정(newest 같고 여전히 오래됨)·금지 경로·마운트 지점·exclude·`gateDelete`.
  outcome `"trashed"` + `Trashed` 크기, `Freed` 0. 실패는 skipped/error + 이유, 영구 삭제 없음.
- 테스트: `TestTrashLinuxWritesInfo`, `TestTrashLinuxNameCollision`, `TestTrashLinuxOtherDeviceSkipped`(가능한 환경에서, 아니면 판정 함수 단위),
  `TestDeleteStaleUsesTrasher`(가짜 Trasher), `TestDeleteStaleRejudgesNewest`, `TestDeleteStaleOutsideRegisteredRootRejected`,
  `TestDeleteStaleTrashFailureNoFallback`, `TestAgentModeBlocksStaleTrash`.

### Task 6: TUI 세 번째 그룹
- safe·review 아래 「오래되고 큰 항목 — 규칙 없음, 직접 판단 (N일 이상 · X 이상)」. 초기 해제, `a` 비활성, 크기순, 마지막 수정일,
  커서 항목에 경과 일수·안내문(「오래 안 바뀐 것」), iCloud 경고 머리. 확인 문구 「휴지통으로 옮김」.
- 테스트: `TestChecklistStaleStartsUnselected`, `TestChecklistStaleSelectAllDisabled`.

### Task 7: 결과·기록
- 결과 화면: 「회수」와 따로 「휴지통으로 N 옮김」, 끝 요약 OS별 비우기 안내. JSON 결과 `outcome: "trashed"`·`trashed`.
- `clean-history.jsonl`: id `"stale"`, outcome `trashed`. 「지난 정리 이후 +N」에서 제외.
- 테스트: `TestRenderResultTrashedSeparate`, `TestHistoryStaleExcludedFromSince`.

## 완료 기준

- 각 할일: `go build ./...`·`go vet ./...`·`go test ./...`, `GOOS=linux go build ./...`·`GOOS=linux go vet ./...` 통과. safe·review 기존 테스트 통과(영구 삭제 그대로).
- ① 실측: 스크래치 폴더에 오래된 큰 파일을 만들고(`touch -t`) `diskman clean --dry-run --stale-path <폴더> --stale-days 0 --stale-min 1KB`와
  `--format json`의 stale 항목, 등록 불가 경로(`--stale-path /`) 오류를 done 메모에.
- ② 맥 실측: 대화형 `diskman clean --stale-path <스크래치> --stale-days 0 --stale-min <작게>`에서 하나 골라 실행 → `~/.Trash`에 있고 Finder
  「되돌려 놓기」가 되는지, 끝 요약 문구, JSON 결과 outcome `trashed`를 done 메모에.
- 커밋 제목 예: ① `feat: clean stale 후보 수집·설정·플래그(보기 전용)` ② `feat: clean stale 그룹 — 오래되고 큰 항목을 휴지통으로`. push·버전 태그 없음.

## 소유 파일

- ①: `internal/config/config.go`·`config_test.go`, `internal/cleanup/`(새 `stale*.go`·`collect.go`·`guard.go`·`*_test.go`), `internal/cli/clean.go`·`clean_test.go`,
  `internal/output/clean.go`·`*_test.go`.
- ②: `internal/cleanup/`(새 `trash_*.go`·`delete.go`·`guard.go`·`history.go`·`*_test.go`), `internal/tui/checklist.go`·`checklist_test.go`,
  `internal/output/clean.go`·`*_test.go`, `internal/cli/clean.go`.
- 문서(README·design 현행화, `20261023-clean.md` 남은 일 체크)는 완료 뒤 계획자.

## 진행 상태

- [x] ① 설정·수집·플래그 — 할일 `#ef97a339` · `808e39c` (맥 실기기 iCloud·볼륨 루트 판정은 ② 맥 실측 때 함께)
- [x] ② 휴지통·TUI·결과 — 할일 `#321a87f7` · `dbeda4a`·`f50d05e` (Linux pty 실측 통과, 맥 볼륨 루트 거부·iCloud 없음 판정 확인)
- [x] 문서 현행화 — 계획자 (README·design-clean 「휴지통 이동」)
- [x] 맥 대화형 휴지통 이동 실측(사람, 2026-12-03 「했다」) — `~/diskman-stale-check/proj` 이동, `clean-history.jsonl`에 outcome `trashed`·204800B 기록. `trash_darwin.go` 실호출 확인
