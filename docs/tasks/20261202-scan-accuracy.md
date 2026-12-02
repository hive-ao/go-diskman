# 스캔 정확도 — 하드링크 공유 몫·권한 거부 수·숨은 공간

설계는 [design.md](../design.md) 「하드링크」·「권한 거부와 숨은 공간」이 소유한다. 이 문서는 지금 코드·결정·완료 기준만 담는다.
원문: 할일 `#4e56e193`(논의 `#f1cf9a68`, DaisyDisk 벤치마킹 B축, 사람 승인 2026-12-02).

## 지금 (코드, 956d504)

- `internal/diskusage/tree.go` `BuildTree` — 경로 하나를 직계 자식별 고루틴으로 나눠 `buildSubtree`(WalkDir 1회)로 돈다.
  `applyLimits`가 TopN·Threshold로 자식을 접는다(값은 유지). `MaxDepth`보다 깊은 파일은 가장 가까운 노드에 더해진다.
- 권한 거부는 `buildSubtree` 콜백의 `os.IsPermission`(두 곳)에서 조용히 `return nil`. `BuildTree`의 `os.ReadDir(root)` 실패는 오류.
- `internal/cli/root.go` `run` — 경로마다 `Volume()`·`BuildTree`를 따로 부르고 `output.Result{Volumes, Trees}`를 만든다.
  `--agent`는 `cliutil.WriteOK`로 같은 구조체를 감싼다.
- `internal/output/human.go` `WriteHuman` — 볼륨 줄, 경로마다 `<경로>  <크기>` 다음 트리.
- `mounts_darwin.go` `mountPoints()`는 마운트 테이블, `mounts_other.go`(Linux)는 nil.
- JSON 필드 이름은 camelCase(`isDir`·`truncatedCount`).

## 결정 (계획자, 사람이 뒤집으면 바꾼다)

- **JSON 필드는 기존 camelCase를 따른다** — 원문의 `permission_denied`는 `permissionDenied`로. 노드 `shared`, 경로 루트에
  `permissionDenied`, 마운트 루트일 때 `hidden`(바이트)과 원인(`hiddenCauses` 등 — 이름은 작업자). 0·없음은 `omitempty`. 기존 필드는 그대로.
- **공유 집계는 스캔 전체(모든 경로) 단위다** — `BuildTree`를 경로마다 부르는 지금 구조에서 경로 사이 공유를 보려면, 기록 자료구조를
  `TreeOptions`로 넘겨 여러 `BuildTree`가 함께 쓰고, 모든 경로가 끝난 뒤 한 번 집계하는 함수를 cli가 부르는 모양이 맞다(세부 API는 작업자).
  `applyLimits`로 접힌 노드도 있으므로 소속 판정은 노드 포인터가 아니라 **파일 경로 기준**으로 하는 편이 안전하다.
- 권한 거부 수는 `os.IsPermission`으로 건너뛴 항목만 센다(`IsNotExist`는 세지 않는다).
- Linux 마운트 루트 판정: 경로와 부모의 `st_dev`가 다르거나 `/`. `/proc/self/mountinfo` 파싱은 하지 않는다.
- 사람 화면: 노드 줄 크기 옆 `공유 X`(0이면 생략), 경로 머리 아래 `권한 때문에 못 읽음 N개`, 마운트 루트면 `숨은 공간 X` + 원인 줄.
- 여러 경로를 주면 마지막에 inode 1회 기준 합계 한 줄(경로 사이 공유가 있을 때만 — 없으면 경로 크기 합과 같으니 생략해도 된다, 작업자 판단).

## 소유 파일

`internal/diskusage/tree.go`·`scan.go`·`volume.go`·`mounts_*.go`(+ 새 파일 가능), `internal/diskusage/*_test.go`,
`internal/output/human.go`·`output.go`·`*_test.go`, `internal/cli/root.go`. 공용: `changelog/20261202.md`·`CHANGELOG.md`는 덧붙이기만.
README·design.md 현행화는 완료 뒤 계획자가 한다.

## 완료 기준

- `go build ./... && go vet ./... && go test ./...`, `GOOS=linux go build ./... && GOOS=linux go vet ./...` 통과.
- 테스트(`t.TempDir`): 같은 파일을 두 폴더에 하드링크 → 각 폴더 크기는 그대로, 각 노드 `shared` = 그 파일의 실측 사용량(`diskUsage()`),
  전체 합계는 1회분. 같은 폴더 안 두 링크는 `shared` 0. 두 경로를 따로 줘도(경로 사이 공유) 합계 1회분.
- 테스트: 권한 없는 하위 폴더(chmod 000, root면 skip) → 권한 거부 1.
- 집계가 순회 횟수를 늘리지 않는다(재순회 없음) — 같은 입력에서 결과가 실행마다 같다.
- 실측(맥) — done 메모에 출력 붙이기:
  - `diskman ~/Library/pnpm/store <pnpm 쓰는 프로젝트 하나>` — node_modules에 `공유` 표시.
  - `diskman /System/Volumes/Data --depth 1` — 숨은 공간 줄. `Volume().Used`가 APFS 볼륨 자체인지 컨테이너 전체인지
    `df`·`diskutil apfs list`와 대조한 결과도 적는다.
  - purgeable 공간을 얻는 방법(얻었으면 방법, 못 얻었으면 이유).
- 끝: 커밋 `feat: 스캔에 하드링크 공유 몫·권한 거부 수·마운트 루트 숨은 공간 표시`.

## 범위 밖

대화형 탐색 TUI·스캔 캐시·휴지통 삭제(논의 다른 후보), 버전 태그·릴리스.

## 진행 상태

- [x] 구현 — 할일 `#4e56e193` · 커밋 b15a17c (origin push 사람 결정 대기)
- [x] 현행화 — README·design.md (APFS used=컨테이너 전체, clone 과대 계상 한계)
