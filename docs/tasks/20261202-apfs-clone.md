# 조사: APFS 복제(clone) 파일 과대 계상 줄이기

설계는 조사 결과를 받은 뒤 계획자가 [design.md](../design.md)에 쓴다. 이 문서는 조사 질문·후보·완료 기준만 담는다.
원문: 사람 결정 답 2026-12-02 「1 제안 허용 — APFS 복제(clone) 파일 과대 계상을 줄이는 방법을 조사하는 할일을 올린다」.

## 지금 (코드, 7ffd52c)

- 파일 크기는 `Blocks*512`(`internal/diskusage/measure.go`). 복제본은 블록을 함께 써도 각자 전체 크기를 낸다.
- 하드링크 공유는 `links.go`가 inode로 1회만 센다 — 복제는 inode가 달라 여기에 안 걸린다.
- 숨은 공간은 `hidden_darwin.go`가 `getattrlist(ATTR_VOL_SPACEUSED)`(purego)로 볼륨 사용량을 읽는다. 스캔 합계가 그보다 크면
  「볼륨 사용량 X보다 스캔 합계가 큼」 안내만 낸다.
- 실측(2026-12-02): `/System/Volumes/Data` 스캔 합계 1.5TB > 볼륨 사용량 340GB. 주범은 `/private/var/folders/…/X`(앱 코드 서명 복제본).
  pnpm store↔node_modules도 복제로 이어져 있다.

## 조사 질문

1. 파일 하나가 복제와 함께 쓰는 블록 양(또는 자기만 가진 양)을 **파일 단위로, 스캔을 느리게 하지 않고** 얻을 수 있는가.
2. 얻은 값으로 「스캔 전체에서 공유 블록을 1회만 센 합계」를 만들 수 있는가 — 하드링크 공유처럼 `공유 X` 표시까지 이어지는가.
3. 부분 복제(복제 뒤 한쪽을 고쳐 일부 블록만 공유)에서도 맞는가.

## 후보 (확인 전 — 아래 이름·도입 버전은 추정이다, 헤더·실측으로 확인한다)

- `getattrlist`/`getattrlistbulk` 확장 공통 속성(`FSOPT_ATTR_CMN_EXTENDED`):
  `ATTR_CMNEXT_PRIVATESIZE`(복제·스냅샷과 공유하지 않는 바이트), `ATTR_CMNEXT_CLONEID`, `ATTR_CMNEXT_CLONE_REFCNT`. SDK 헤더 `sys/attr.h`에서 값·도입 버전 확인.
- `getattrlistbulk`로 디렉토리 단위 일괄 조회 — `lstat`보다 빠르면 스캔 속도도 잃지 않는다.
- 위가 안 되면 지금처럼 안내만 둔다(이 경우도 결론이다).

## 결정 (계획자, 사람이 뒤집으면 바꾼다)

- **이 할일은 조사다 — 제품 코드를 바꾸지 않는다.** 시험 프로그램은 스크래치패드에 두고 커밋하지 않는다. 결과로 계획자가 설계·구현 할일을 쓴다.
- 「각 파일 1회 방문」·Linux 빌드 유지는 구현 때 지킬 조건이라, 후보마다 이 조건과 맞는지 적는다.

## 완료 기준

- `t.TempDir()`(APFS)에서 `cp -c`로 만든 복제 쌍·부분 복제 쌍에 대해 후보 속성의 실측값과 `Blocks*512`를 대조한 표.
- 실제 경로 하나(`/private/var/folders` 아래 또는 pnpm store + 프로젝트)에서 「Σ`Blocks*512`」·「후보로 고친 합계」·`ATTR_VOL_SPACEUSED`(그 경로가 볼륨 전체가 아니면 생략) 비교. 수 분 넘는 스캔은 하지 않는다.
- 같은 디렉토리 순회를 `lstat` 경로와 후보 경로로 재서 걸린 시간 비교.
- 추천 하나(채택할 방법과 화면·JSON 모양 초안, 또는 「불가 — 이유」)와 위 조건(1회 방문·Linux)과의 관계.
- 끝: 위 내용을 할일 done 메모에 적는다. 커밋 없음(조사).

## 범위 밖

제품 코드 변경, 설계 문서 현행화(계획자), 스냅샷이 쥔 공간 계산.

## 구현 (`#ae4993d8`, 조사 뒤)

원문은 백로그 `#ae4993d8` 본문(사람 결정 U·V1, 주제 `#f1cf9a68`). 설계는 [design.md](../design.md) 「APFS 복제(clone)」 — 조사 결과로 정했다.

조사 결과(`#ed9d733f`, 2026-12-02, 맥 실측): **채택**. `getattrlistbulk`로 PRIVATESIZE·CLONEID를 받고 묶음마다 shared를 1회.
X 폴더 1.42TB → 2.37GB, Library/Caches 25.24GB → 24.93GB. bulk 순회는 lstat와 비슷하거나 빠름(편차 큼). 부분 복제는 CLONEID가 갈려
상한으로 남는다. 시험 프로그램: `/private/tmp/claude-501/-Volumes-Develop-workspace-devtools-go-diskman/fa6ab604-b0b7-43f9-a138-bcd88c8a9358/scratchpad/clonetest/`(지워질 수 있음).

- 원문 3의 「하한·상한」은 하나로 정했다: 숨은 공간은 묶음 1회 합계(상한)로 계산하고 부분 복제 한계는 문서에 둔다 — 상·하한 두 숫자는 내지 않는다.
- 작업자 초안의 별도 「복제 공유 X(그룹 N)」 표시는 쓰지 않는다 — 사람 결정 U(공유 한 숫자). JSON `cloneGroups`도 내지 않는다.
- 속도: 같은 경로를 바꾸기 전·후 같은 조건으로 3회씩 재서 메모에 적는다. 눈에 띄게 느려지면 수치와 이유.
- 마운트 경계(firmlink·`mountPoints()`)·권한 거부 수·진행 표시는 bulk 경로에서도 그대로 동작해야 한다.

- 4번(📊 볼륨 자체 사용량)은 조사와 무관해 `#7cb50646`([20261202-volume-own-used.md](20261202-volume-own-used.md))으로 뗐다 — `#ae4993d8`은 1·2·3·5만.
- 선행: `#ed9d733f`(조사)·`#7cb50646`(같은 `human.go`·`root.go`·`hidden_darwin.go`를 고친다).
- 조사가 「불가」면 1·3은 하지 않고 2의 JSON 필드(`sharedHardlink`)와 5(한계 문서)만 — 작업자가 메모에 이유를 적는다.
- 소유 파일: `internal/diskusage/`(measure·readdir·tree·links·hidden_*·새 `clone_*.go`)·`*_test.go`, `internal/output/human.go`·`output.go`·`*_test.go`,
  `internal/cli/root.go`. README·design.md 현행화는 완료 뒤 계획자(원문 5번은 계획자가 한다).

## 진행 상태

- [x] 조사 — 할일 `#ed9d733f` · 채택(커밋 없음)
- [x] 구현 — 할일 `#ae4993d8` · `2d85ee7`
- [x] README·design.md 현행화 — 계획자
