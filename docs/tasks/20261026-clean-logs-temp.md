# clean: 로그·임시 파일 찾기 작업 계획

설계는 [design-clean.md](../design-clean.md) 「로그·임시 파일」이 소유한다. 이 문서는 순서와 착수 방법만 담는다.
구현 전 `design-clean.md`의 「안전장치」와 `AGENTS.md`의 삭제 규칙을 읽는다. 단계마다 `go build ./... && go vet ./... && go test ./...`.

## 순서

### 1. `action: files` 규칙

- [x] `Rule`에 `name_glob`·`action: files` 추가, 로더 검증(엄격: `name_glob` 비면 오류, `older_than` 없으면 오류, `files`에 `command`·`marker` 금지).
  - **어떻게**: `internal/cleanup/rule.go`·`load.go`의 `Action` 검증 지점에서 시작. 로더 테스트(`load_test.go`)에 잘못된 조합을 추가한다.
  - **막는 것**: 없음.
- [x] `Collect`: 매칭된 디렉토리마다 재귀 1회 순회로 파일을 고르고 규칙 단위 `Item`으로 합산(`Paths`는 파일 목록, 크기는 합).
  - **어떻게**: `collectOlder`를 참고하되 1단계가 아니라 재귀다. `diskusage`의 경계 판정을 재사용(심볼릭 링크 무시, 마운트 경계, `Blocks*512`).
  - **막는 것**: `Item.Paths`가 수천 개가 될 수 있음 — 화면·JSON에는 개수와 합계만 보이고 목록은 줄인다(표시 방식은 빌더 몫).
- [x] `Delete`: 파일마다 `checkPath` + 재판정(일반 파일·mtime·기준) 후 삭제. 사용 중(`lsof`) 파일은 그 파일만 건너뜀.
  - **막는 것**: `inuse.go`의 사용 중 판정이 항목 단위라 파일 단위 모드가 필요하다.
- [x] 테스트(`cleanup.Env` 주입, `t.TempDir()`): 오래된 로그만 지워짐 · 새 로그·다른 이름 보존 · 심볼릭 링크 대상 보존 · 열린 파일 건너뜀 · 금지 경로 거부.

### 2. 기본 규칙 추가

- [x] `gradle-daemon-logs`, `jetbrains-logs-old`를 `rules/default.yaml`에 추가하고 `default_rules_test.go`(규칙 목록 검증)에 반영.
  - **어떻게**: 설계 문서의 표 그대로. 추가 전 이 맥에서 `diskman clean --dry-run`으로 후보 크기를 확인(예상: gradle 로그 합 수백 MB~GB).
  - **막는 것**: 단계 1.

### 3. discover 확장

- [x] `Discover`가 `kind`(`cache`·`log`·`temp`·`dir`)와 `mtime`을 가진 후보를 반환. 홈·`/private/tmp`·`/private/var/tmp` 1회 순회, 제외 목록 적용.
  - **어떻게**: 기존 `Discover`의 `covered` 제외 로직을 유지하고 파일 패턴 순회를 추가. 종류별 상위 20개로 제한.
  - **막는 것**: 홈 전체 순회가 느릴 수 있음 — 측정 후 깊이 제한(3단계)·병렬화를 정한다.
- [x] `output.WriteDiscovered`(human: 종류별 묶음, 제어 문자 제거)·agent JSON에 `kind`·`mtime`.
- [x] 테스트: 패턴 매칭, 50MB 미만 제외, `node_modules`·`.git` 제외, 규칙이 덮은 경로 제외.

### 4. 문서

- [x] README `clean` 절, `skills/diskman/SKILL.md`(discover 결과 해석), `CHANGELOG.md`·`changelog/`.

### 5. 제외 설정 (사용자 요청)

- [x] `config.yaml`의 `clean.exclude`(폴더·파일 glob, `**` 지원)를 읽어 후보·크기·삭제·discover 전부에 적용. 설정 오류면 삭제 중단. `command` 규칙과 겹치면 사용 불가.

## 열린 것

없음. 임계값(50MB·20개·7일)은 내 결정이며 쓰면서 조정한다.
