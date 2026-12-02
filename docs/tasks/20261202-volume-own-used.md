# 📊 볼륨 줄에 볼륨 자체 사용량 표시 (V1안)

원문: 백로그 `#ae4993d8` 4번(사람 결정 V1 — 📊는 컨테이너 전체와 볼륨 자체를 둘 다 표시, 주제 `#f1cf9a68`). 조사 `#ed9d733f`와
무관해 먼저 뗐다. 설계 현행화(design.md 「볼륨 요약」)는 완료 뒤 계획자가 한다.

## 지금 (코드, 99017bb)

- `internal/diskusage/volume.go` `Volume(path)` — statfs로 Total·Used(`blocks−bfree`)·Avail. **APFS에서는 Used가 컨테이너 전체 값**이라
  같은 컨테이너의 `/`·Data·개발 볼륨이 모두 같은 「사용」을 낸다(실측 418.8GB, 2026-12-02).
- `internal/diskusage/hidden_darwin.go` `volumeUsed(mount)` — `getattrlist(ATTR_VOL_SPACEUSED)`(purego)로 볼륨 자체 사용량. `/`는 System+Data 합.
  `hidden_other.go`(Linux)는 statfs used.
- `internal/cli/root.go:119` — 경로마다 `Volume(path)`를 부르고 **`Total` 값으로 중복 제거**한다. APFS는 같은 컨테이너면 Total도 같아서
  서로 다른 볼륨(예: `/`와 `/Volumes/Develop`)이 📊 한 줄로 합쳐진다.
- `internal/output/human.go` 📊 줄: `총 X · 사용 Y (N%) · 가용 Z`.

## 결정 (계획자, 사람이 뒤집으면 바꾼다)

- JSON `volumes[]`의 `total`·`used`·`avail` 뜻은 그대로 둔다. 볼륨 자체 사용량 필드 하나를 더한다(`volumeUsed`, 바이트, 못 얻으면 omitempty).
- 볼륨 자체 사용량은 `volumeUsed`와 같은 값을 쓴다(숨은 공간 계산과 같은 숫자여야 사람이 대조할 수 있다). `getattrlist`에 마운트가 아닌
  하위 경로를 넘겨도 되는지는 작업자가 확인하고, 안 되면 경로가 속한 마운트를 찾아 넘긴다.
- 사람 화면(macOS, 값이 다를 때만): `총 X · 이 볼륨 A · 컨테이너 전체 사용 Y (N%) · 가용 Z` 꼴 — 낱말·순서는 작업자. 같거나 Linux면 지금 줄 그대로.
  ⚠️ 공간 부족 판정은 지금처럼 컨테이너 기준(가용이 컨테이너 공유라서).
- 중복 제거 키를 `Total`에서 **볼륨(마운트 지점)**으로 바꾼다 — 볼륨 자체 값이 생기면 합쳐진 줄이 틀린 숫자가 된다.

## 소유 파일

`internal/diskusage/volume.go`·`hidden_darwin.go`·`hidden_other.go`(+ 새 파일 가능)·`*_test.go`, `internal/output/human.go`·`output.go`·`*_test.go`,
`internal/cli/root.go`. 공용 `changelog/`·`CHANGELOG.md`는 덧붙이기만.

## 완료 기준

- `go build ./... && go vet ./... && go test ./...`, `GOOS=linux go build ./... && GOOS=linux go vet ./...` 통과.
- 맥 실측을 done 메모에: `diskman / /System/Volumes/Data /Volumes/Develop`(있는 볼륨만) 출력의 📊 줄이 볼륨마다 따로 나오고,
  볼륨 자체 값이 `diskutil apfs list`의 볼륨별 「Capacity Consumed」와 맞는다. `--format json`의 `volumes[]`에 새 필드.
- 끝: 커밋 `feat: 볼륨 요약에 APFS 볼륨 자체 사용량 표시`.

## 범위 밖

복제(clone) 공유·숨은 공간 합계(`#ae4993d8` 1·3, 조사 `#ed9d733f` 뒤), Linux 표시 변경, 버전 태그·릴리스.

## 진행 상태

- [ ] 구현 — 할일 `#7cb50646`
