# -i 스캔 저장본 구현 계획

원문: 할일 `#820d6647`(DaisyDisk 축 C, 사람 결정 12-04 11:09~11:15). 설계는 [design.md](../design.md) 「대화형 탐색 (`-i`)」 › 「스캔 저장본」.
이 문서는 Task·완료 기준·소유 파일만 담는다. 테스트 시나리오는 작업자가 정한다.

**Goal:** 두 번째 `diskman -i <같은 경로>`가 스캔 없이 수 초 안에 첫 화면을 열고, `r`·`R`·`--rescan`으로 다시 스캔한다.

## Global Constraints

- 정적 `diskman`·`--format json`·`--agent`는 저장본을 읽지도 쓰지도 않는다 — 그 경로의 코드·출력은 바뀌지 않아야 한다.
- 스캔은 지금 `BuildTree`·`Resolve`·`MeasureHidden` 그대로 쓴다(각 파일 1회 방문 유지). `r`도 그 폴더 하나만 1회 순회.
- 휴지통 옮기기 안전장치(`gateDelete`·`refuseRoot`·`checkBrowse`·제외)는 그대로 — 저장본으로 열었어도 줄이지 않는다.
- 의존 방향 그대로: 저장본 읽기·쓰기는 `internal/diskusage`, 키·폴더 결정과 화면 연결은 `internal/cli`, 화면은 `internal/tui`(스캔·저장은
  `BrowseOptions`의 함수로 받는다 — `tui`가 캐시 폴더를 모르게).
- 테스트는 `t.TempDir()`, 저장 폴더는 인자로 받아 임시 폴더로 바꾼다 — 실제 `~/Library/Caches`·`~/.cache` 금지.

## Task 1: 저장본 읽기·쓰기 (`internal/diskusage/snapshot.go`)

- 설계 「형식」·「쓰기」·「경로 묶음 키」대로: `Snapshot`(헤더 필드 + `Trees`), 저장, 읽기(헤더 먼저 → 키·버전 대조 → 트리, `Path` 재구성),
  키 파일 이름 함수. 읽기 실패는 오류값으로 돌려주고 호출자가 새 스캔으로 넘어간다.
- 저장 전 `Path` 재구성 등식(루트 `Name`=`Path`, 자식 `Join(부모, Name)`)이 browse 트리에서 성립하는지 테스트로 지킨다.

## Task 2: CLI 연결 (`internal/cli/root.go`·`browse.go`)

- `--rescan` 플래그(`-i` 없이면 usage 오류). `-i`이면: 키 계산 → 저장본 읽기 시도 → 실패·`--rescan`이면 지금처럼 스캔 → 저장(화면 전) → 화면.
- 지금 `run()`의 스캔 묶음(경로마다 `BuildTree` → `Resolve` → `MeasureHidden`)을 함수로 빼서 첫 스캔과 `R`이 같이 쓴다.
- 화면을 닫은 뒤 트리가 바뀌었으면(`tui.Browse`가 알려 준다) 저장본을 다시 쓴다. 저장 실패는 stderr 한 줄, 종료 코드는 안 바꾼다.

## Task 3: 화면 (`internal/tui/browse.go`)

- 맨 위 `전체 N분 전 스캔`·`이 폴더 N분 전 다시 스캔`·`공유 몫은 R(전체 재스캔) 때 정확`(설계 「화면 맨 위」·「공유 몫」).
- `r`·`R`: 설계 「`r`」·「`R`」·「재스캔 중과 그 뒤의 화면 상태」대로 — 조상 크기·순서, 스택·커서·담은 것의 경로 재매핑, 재스캔 중 입력 제한.
- 확인 화면 크기에 `(저장본 기준, N분 전)`(저장본으로 열었고 `R` 전일 때).
- 하단 키 안내에 `r 다시 스캔 · R 전체`를 더한다.

## 완료 기준

- 테스트(통과): 저장→읽기 왕복(크기·공유·숨은 공간·Path 일치), 버전·키 불일치 → 새 스캔, 깨진 파일 → 새 스캔, 저장본 파일 없음 → 오류 없이 새 스캔,
  경로 묶음·`--top`이 다르면 다른 파일, `--rescan`이 저장본을 건너뜀, `--rescan` 단독 usage 오류, `r` 뒤 조상 크기·`SharedPartial`, `R` 뒤 초기화,
  휴지통 옮긴 뒤 닫으면 저장본에 반영, 정적·json·`--agent` 실행이 저장 폴더에 아무것도 안 만듦. bubbletea 모델은 키 시퀀스로 `r`·`R`.
- `go build/vet/test ./...`, `GOOS=linux go build ./...` 통과.
- 실행기에서 잴 수 있는 것만 done 메모에: 같은 경로 두 번째 `-i` 첫 화면까지 시간·최대 메모리, 저장본 파일 크기, 첫 실행 시간 증가분
  (WSL2면 `/usr/bin/time -v`). **맥 실측(`/usr/bin/time -l`, `diskman -i ~`)은 이 할일 밖** — 논의 세션이 병합 뒤 잰다.
- changelog 한 줄(`changelog/YYYYMMDD.md`). README·design 현행화는 계획자가 완료 뒤 한다.
- 커밋 `feat: diskman -i 스캔 저장본 — r·R·--rescan`. origin push 안 함, 버전 태그 없음.

## 소유 파일

`internal/diskusage/snapshot.go`(+테스트), `internal/cli/root.go`, `internal/cli/browse.go`(+테스트), `internal/tui/browse.go`(+테스트), `changelog/`.

## 범위 밖

FSEvents 바뀐 폴더 재스캔, 뒤에서 자동 재스캔·만료, `-i` 메모리 줄이기(넘치면 별도 할일), 맥 실측(논의 세션).

## 진행 상태

- [x] `#820d6647` 구현 — `4189922`, main 병합. WSL2 실측은 할일 done 메모
- [x] 맥 실측(논의 세션) — design.md 「스캔 저장본」 › 실측
- [x] README·design.md 현행화(계획자)
